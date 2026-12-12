// Package reqvalidate checks API requests against the merged OpenAPI document at runtime (PLT-01 "kiểm schema",
// PLT-07 OpenAPI-first). It is the production counterpart of go/testkit/contract, built on the same kin-openapi
// validator, and runs per route after the permission guard and before the handler.
//
// What is checked: the JSON request body (application/json and *+json) and the query and path parameters of every
// route whose METHOD + path template is documented. Not checked: header and cookie parameters (If-Match, Idempotency-Key
// keep their own 428/400 semantics), multipart and other non-JSON bodies (only their parameters), SCIM (its own schema)
// and streaming routes. Requests the handler must answer itself are passed through untouched: wrong Content-Type
// (415), malformed JSON (400), oversize body (413), missing body.
//
// A failure is the standard 422 validation_failed problem with one entry per violation: a JSON pointer for body
// fields, the parameter name for parameters.
package reqvalidate

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"mime"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/go-chi/chi/v5"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/metrics"
)

// Mode is the api.validate_requests setting.
type Mode string

const (
	Off     Mode = "off"     // no validation
	Log     Mode = "log"     // validate, log + count violations, let the request through
	Enforce Mode = "enforce" // validate, answer 422 validation_failed on a violation
)

// ParseMode parses api.validate_requests; "" yields def.
func ParseMode(s string, def Mode) (Mode, error) {
	switch m := Mode(strings.ToLower(strings.TrimSpace(s))); m {
	case "":
		return def, nil
	case Off, Log, Enforce:
		return m, nil
	default:
		return "", fmt.Errorf("api.validate_requests must be off, log or enforce (got %q)", s)
	}
}

// maxBody bounds the JSON body the validator reads (same as the shared chain's JSON limit). Larger bodies are left to
// the handler, which answers 413.
const maxBody = 1 << 20

var paramRe = regexp.MustCompile(`\{([^}/:]*)(:[^}/]*)?\}`)

// Validator validates requests of the documented routes of one OpenAPI document.
type Validator struct {
	doc   *openapi3.T
	cache *openapi3.JSONSchema2020Cache
	ops   map[string]*operation // "GET /api/v1/users/{}" -> operation
	mode  Mode
	log   *slog.Logger
}

type operation struct {
	route      *routers.Route
	specParams []string // path parameter names in template order (spec names)
	key        string   // "METHOD /spec/path" for logs and metrics
}

// loaded is a parsed document with the cache of its compiled JSON Schema 2020-12 validators (3.1 documents): without
// it kin-openapi compiles the body schema on every request.
type loaded struct {
	doc   *openapi3.T
	cache *openapi3.JSONSchema2020Cache
}

var (
	docMu    sync.Mutex
	docCache = map[[32]byte]loaded{} // read-only during validation; shared across apps (tests build many)
)

// New loads spec (the merged OpenAPI JSON or YAML, paths relative to servers[0].url) for the given mode.
// log may be nil (slog.Default()).
func New(spec []byte, mode Mode, log *slog.Logger) (*Validator, error) {
	if log == nil {
		log = slog.Default()
	}
	v := &Validator{mode: mode, log: log, ops: map[string]*operation{}}
	if mode == Off {
		return v, nil
	}
	ld, err := load(spec)
	if err != nil {
		return nil, err
	}
	doc := ld.doc
	v.doc, v.cache = doc, ld.cache
	base := "/api/v1"
	if len(doc.Servers) > 0 && doc.Servers[0] != nil {
		if u := strings.TrimRight(doc.Servers[0].URL, "/"); strings.HasPrefix(u, "/") {
			base = u
		}
	}
	for p, item := range doc.Paths.Map() {
		for method, op := range item.Operations() {
			if op == nil {
				continue
			}
			var names []string
			for _, m := range paramRe.FindAllStringSubmatch(p, -1) {
				names = append(names, m[1])
			}
			full := base + p
			// Authentication already ran (and kin-openapi's security check would read the whole body): a copy of the
			// operation without security requirements. The copy is shallow; the document stays shared and read-only.
			noSec := *op
			noSec.Security = &openapi3.SecurityRequirements{}
			v.ops[Key(method, full)] = &operation{
				route:      &routers.Route{Spec: doc, Path: p, PathItem: item, Method: method, Operation: &noSec},
				specParams: names,
				key:        method + " " + p,
			}
		}
	}
	return v, nil
}

func load(spec []byte) (loaded, error) {
	sum := sha256.Sum256(spec)
	docMu.Lock()
	defer docMu.Unlock()
	if d, ok := docCache[sum]; ok {
		return d, nil
	}
	l := openapi3.NewLoader()
	d, err := l.LoadFromData(spec)
	if err != nil {
		return loaded{}, fmt.Errorf("reqvalidate: load spec: %w", err)
	}
	ld := loaded{doc: d, cache: &openapi3.JSONSchema2020Cache{}}
	docCache[sum] = ld
	return ld, nil
}

// Key normalizes a route (chi or OpenAPI template) to "METHOD /path/{}" so both sides match regardless of
// parameter names.
func Key(method, path string) string {
	return strings.ToUpper(method) + " " + paramRe.ReplaceAllString(path, "{}")
}

// Mode reports the configured mode.
func (v *Validator) Mode() Mode { return v.mode }

// Documented reports whether METHOD path (full chi template, e.g. /api/v1/users/{id}) has an operation in the spec.
func (v *Validator) Documented(method, path string) bool {
	_, ok := v.ops[Key(method, path)]
	return ok
}

// RouteOptions are per-route exceptions.
type RouteOptions struct {
	Skip     bool // leave the route alone (streaming)
	SkipBody bool // check parameters only (Batch routes: go/platform/batch owns the envelope and its 428/422 codes)
}

// Wrap returns h guarded by the validator for the route METHOD path (full chi template). It returns h unchanged when
// the mode is off, the route is undocumented, SCIM (/api/v1/scim/: RFC 7643 schemas, own errors) or o.Skip is set.
func (v *Validator) Wrap(method, path string, o RouteOptions, h http.Handler) http.Handler {
	if v == nil || v.mode == Off || o.Skip || strings.HasPrefix(path, "/api/v1/scim/") {
		return h
	}
	op, ok := v.ops[Key(method, path)]
	if !ok {
		return h
	}
	chiNames := make([]string, 0, len(op.specParams))
	for _, m := range paramRe.FindAllStringSubmatch(path, -1) {
		chiNames = append(chiNames, m[1])
	}
	if len(chiNames) != len(op.specParams) {
		return h
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fields, err := v.check(r, op, chiNames, o.SkipBody)
		if err != nil { // body could not be read: the handler would fail the same way
			apierr.Write(w, r, err)
			return
		}
		if len(fields) > 0 {
			metrics.RequestValidationFailures.WithLabelValues(op.key, string(v.mode)).Inc()
			if v.mode == Enforce {
				apierr.Write(w, r, apierr.Validation(fields...))
				return
			}
			v.log.WarnContext(r.Context(), "request violates the OpenAPI spec (api.validate_requests=log)",
				"route", op.key, "violations", summarize(fields))
		}
		h.ServeHTTP(w, r)
	})
}

// check validates r and returns the violations; r.Body is restored for the handler.
func (v *Validator) check(r *http.Request, op *operation, chiNames []string, skipBody bool) ([]apierr.FieldError, error) {
	params := make(map[string]string, len(chiNames))
	for i, n := range chiNames {
		params[op.specParams[i]] = chi.URLParam(r, n)
	}
	opts := &openapi3filter.Options{
		MultiError:              true,
		SkipSettingDefaults:     true,
		AuthenticationFunc:      func(context.Context, *openapi3filter.AuthenticationInput) error { return nil },
		SchemaValidationOptions: []openapi3.SchemaValidationOption{openapi3.WithJSONSchema2020Cache(v.cache)},
	}
	vr := r.Clone(r.Context())
	var vbody []byte
	if !skipBody && hasBody(r) && isJSON(r.Header.Get("Content-Type")) {
		raw, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
		if err != nil {
			var mbe *http.MaxBytesError
			if errors.As(err, &mbe) {
				return nil, apierr.PayloadTooLarge()
			}
			return nil, apierr.InvalidRequest("Không thể đọc dữ liệu yêu cầu").WithCause(err)
		}
		if len(raw) > maxBody { // leave it to the handler (413); hand it the whole stream back
			r.Body = readCloser{io.MultiReader(bytes.NewReader(raw), r.Body), r.Body}
			opts.ExcludeRequestBody = true
		} else {
			_ = r.Body.Close()
			r.Body = io.NopCloser(bytes.NewReader(raw))
			vr.Body = io.NopCloser(bytes.NewReader(raw))
			vbody = raw
		}
	} else {
		opts.ExcludeRequestBody = true
	}
	if opts.ExcludeRequestBody {
		vr.Body = http.NoBody // the handler's stream (multipart, CSV...) is never touched
	}
	in := &openapi3filter.RequestValidationInput{Request: vr, PathParams: params, Route: op.route, Options: opts}
	verr := openapi3filter.ValidateRequest(r.Context(), in)
	if verr == nil {
		return nil, nil
	}
	return fieldErrors(verr, vbody), nil
}

type readCloser struct {
	io.Reader
	io.Closer
}

func hasBody(r *http.Request) bool {
	return r.Body != nil && r.Body != http.NoBody && r.ContentLength != 0
}

func isJSON(ct string) bool {
	mt, _, err := mime.ParseMediaType(ct)
	if err != nil {
		return false
	}
	return mt == "application/json" || strings.HasSuffix(mt, "+json")
}

// fieldErrors maps kin-openapi errors to problem field errors. Errors the handler owns (content type, syntax, missing
// body, header/cookie parameters, security) are dropped so the request reaches the handler.
func fieldErrors(err error, body []byte) []apierr.FieldError {
	var out []apierr.FieldError
	var walk func(e error)
	walk = func(e error) {
		if me, ok := e.(openapi3.MultiError); ok { //nolint:errorlint // the top-level list itself, not a wrapped one
			for _, x := range me {
				walk(x)
			}
			return
		}
		var re *openapi3filter.RequestError
		if !errors.As(e, &re) {
			return
		}
		switch {
		case re.Parameter != nil:
			p := re.Parameter
			if p.In != openapi3.ParameterInQuery && p.In != openapi3.ParameterInPath {
				return
			}
			code := apierr.FieldInvalidFormat
			if errors.Is(re.Err, openapi3filter.ErrInvalidRequired) {
				code = apierr.FieldRequired
			}
			msg := ""
			if se := firstSchemaError(re.Err); se != nil && code != apierr.FieldRequired {
				code = schemaCode(se)
				msg = detailed(se, code, "")
			}
			if msg == "" {
				msg = message(code)
			}
			out = append(out, apierr.Param(p.Name, code, msg))
		case re.RequestBody != nil:
			for _, se := range schemaErrors(re.Err) {
				out = append(out, bodyFields(se, body)...)
			}
		}
	}
	walk(err)
	return dedupe(out)
}

// schemaErrors flattens to the violations worth reporting. kin-openapi reports two shapes: the built-in validator
// gives flat SchemaErrors; the JSON Schema 2020-12 validator (3.1 documents, used for schemas with 3.1 keywords) gives
// a tree whose wrapper nodes (no keyword) and repeated keyword nodes carry the real errors in Origin. Alternatives
// (oneOf, anyOf, not) and propertyNames are reported at their own node: their branches are not the client's mistake.
func schemaErrors(err error) []*openapi3.SchemaError {
	var out []*openapi3.SchemaError
	var walk func(e error)
	walk = func(e error) {
		if e == nil {
			return
		}
		switch t := e.(type) { //nolint:errorlint // errors.As would skip a oneOf/wrapper node to its branches' list
		case openapi3.MultiError:
			for _, x := range t {
				walk(x)
			}
		case *openapi3.SchemaError:
			var kids openapi3.MultiError
			switch t.SchemaField {
			case "oneOf", "anyOf", "not", "propertyNames":
			default:
				if t.Origin != nil && errors.As(t.Origin, &kids) && len(kids) > 0 {
					walk(kids)
					return
				}
			}
			out = append(out, t)
		default:
			var se *openapi3.SchemaError
			if errors.As(e, &se) {
				walk(se)
			}
		}
	}
	walk(err)
	return out
}

func firstSchemaError(err error) *openapi3.SchemaError {
	if s := schemaErrors(err); len(s) > 0 {
		return s[0]
	}
	return nil
}

var (
	// built-in validator: unknown property (keyword "properties"), missing property (path already ends with it)
	unsupportedProp = regexp.MustCompile(`property "([^"]*)" is unsupported`)
	// JSON Schema 2020-12 validator: the property names are in the message, the path is the object
	additionalProps = regexp.MustCompile(`additional propert(?:y|ies) ((?:'[^']*'(?:, )?)+) not allowed`)
	missingProps    = regexp.MustCompile(`missing propert(?:y|ies) ((?:'[^']*'(?:, )?)+)`)
	invalidPropName = regexp.MustCompile(`invalid propertyName '([^']*)'`)
	quoted          = regexp.MustCompile(`'([^']*)'`)
)

// bodyFields is one problem entry per violation of se, with the RFC 6901 pointer of the violating value; for an
// unknown, missing or badly named property, of that property.
func bodyFields(se *openapi3.SchemaError, body []byte) []apierr.FieldError {
	base := se.JSONPointer()
	code := schemaCode(se)
	one := func(code string, extra ...string) apierr.FieldError {
		msg := message(code)
		if len(extra) == 0 {
			msg = detailed(se, code, msg)
		}
		return apierr.Field(pointer(append(append([]string(nil), base...), extra...)), code, msg)
	}
	names := func(re *regexp.Regexp) []string {
		m := re.FindStringSubmatch(se.Reason)
		if m == nil {
			return nil
		}
		var out []string
		for _, q := range quoted.FindAllStringSubmatch(m[1], -1) {
			out = append(out, q[1])
		}
		return out
	}
	var out []apierr.FieldError
	switch {
	case unsupportedProp.MatchString(se.Reason):
		out = append(out, one(apierr.FieldUnknownField, unsupportedProp.FindStringSubmatch(se.Reason)[1]))
	case se.SchemaField == "additionalProperties":
		for _, n := range names(additionalProps) {
			out = append(out, one(apierr.FieldUnknownField, n))
		}
	case se.SchemaField == "required" && missingProps.MatchString(se.Reason):
		for _, n := range names(missingProps) {
			out = append(out, one(apierr.FieldRequired, n))
		}
	case se.SchemaField == "propertyNames":
		if m := invalidPropName.FindStringSubmatch(se.Reason); m != nil {
			// The 2020-12 validator (santhosh-tekuri/jsonschema v6.0.3) reports a propertyNames failure at a wrong
			// location that depends on key order; locate the object holding the bad key in the body instead.
			at := base
			if p, ok := findKey(body, m[1]); ok {
				at = p
			}
			return []apierr.FieldError{apierr.Field(pointer(append(append([]string(nil), at...), m[1])), apierr.FieldInvalidFormat, "Tên khoá không hợp lệ")}
		}
	}
	if len(out) == 0 {
		out = append(out, one(code))
	}
	return out
}

// findKey is the path of the first object (depth-first, keys sorted) in the JSON body that has the key name.
func findKey(body []byte, name string) ([]string, bool) {
	var v any
	if json.Unmarshal(body, &v) != nil {
		return nil, false
	}
	var walk func(v any, path []string) ([]string, bool)
	walk = func(v any, path []string) ([]string, bool) {
		switch t := v.(type) {
		case map[string]any:
			if _, ok := t[name]; ok {
				return path, true
			}
			for _, k := range slices.Sorted(maps.Keys(t)) {
				if p, ok := walk(t[k], append(slices.Clone(path), k)); ok {
					return p, true
				}
			}
		case []any:
			for i, x := range t {
				if p, ok := walk(x, append(slices.Clone(path), strconv.Itoa(i))); ok {
					return p, true
				}
			}
		}
		return nil, false
	}
	return walk(v, nil)
}

func pointer(parts []string) string {
	var b strings.Builder
	esc := strings.NewReplacer("~", "~0", "/", "~1")
	for _, p := range parts {
		b.WriteByte('/')
		b.WriteString(esc.Replace(p))
	}
	return b.String()
}

func schemaCode(se *openapi3.SchemaError) string {
	switch se.SchemaField {
	case "required":
		return apierr.FieldRequired
	case "additionalProperties":
		return apierr.FieldUnknownField
	case "readOnly":
		return apierr.FieldReadOnlyField
	case "minLength":
		return apierr.FieldTooShort
	case "maxLength":
		return apierr.FieldTooLong
	case "enum":
		return apierr.FieldNotInEnum
	case "minimum", "maximum", "exclusiveMinimum", "exclusiveMaximum", "multipleOf", "minItems", "maxItems",
		"minProperties", "maxProperties":
		return apierr.FieldOutOfRange
	case "uniqueItems":
		return apierr.FieldDuplicate
	default: // type, format, pattern, oneOf, anyOf, allOf, not, nullable
		return apierr.FieldInvalidFormat
	}
}

// detailed is the message naming the violated bound when the schema is known (e.g. "Tối đa 120 ký tự"), else def.
func detailed(se *openapi3.SchemaError, code, def string) string {
	sc := se.Schema
	if sc == nil {
		return def
	}
	switch {
	case code == apierr.FieldTooLong && sc.MaxLength != nil:
		return fmt.Sprintf("Tối đa %d ký tự", *sc.MaxLength)
	case code == apierr.FieldTooShort && sc.MinLength > 0:
		return fmt.Sprintf("Tối thiểu %d ký tự", sc.MinLength)
	case code == apierr.FieldNotInEnum && len(sc.Enum) > 0 && len(sc.Enum) <= 12:
		vals := make([]string, 0, len(sc.Enum))
		for _, e := range sc.Enum {
			vals = append(vals, fmt.Sprint(e))
		}
		return "Giá trị phải là một trong: " + strings.Join(vals, ", ")
	case se.SchemaField == "minItems" || se.SchemaField == "maxItems":
		if sc.MaxItems != nil {
			return fmt.Sprintf("Số phần tử phải từ %d đến %d", sc.MinItems, *sc.MaxItems)
		}
		return fmt.Sprintf("Cần ít nhất %d phần tử", sc.MinItems)
	case code == apierr.FieldOutOfRange && (sc.Min != nil || sc.Max != nil):
		switch {
		case sc.Min != nil && sc.Max != nil:
			return fmt.Sprintf("Giá trị phải từ %v đến %v", *sc.Min, *sc.Max)
		case sc.Min != nil:
			return fmt.Sprintf("Giá trị tối thiểu là %v", *sc.Min)
		default:
			return fmt.Sprintf("Giá trị tối đa là %v", *sc.Max)
		}
	}
	return def
}

func message(code string) string {
	switch code {
	case apierr.FieldRequired:
		return "Trường bắt buộc"
	case apierr.FieldUnknownField:
		return "Trường không được hỗ trợ"
	case apierr.FieldReadOnlyField:
		return "Trường chỉ đọc"
	case apierr.FieldTooShort:
		return "Giá trị quá ngắn"
	case apierr.FieldTooLong:
		return "Giá trị quá dài"
	case apierr.FieldNotInEnum:
		return "Giá trị không nằm trong danh sách cho phép"
	case apierr.FieldOutOfRange:
		return "Giá trị ngoài khoảng cho phép"
	case apierr.FieldDuplicate:
		return "Có phần tử trùng lặp"
	default:
		return "Sai định dạng"
	}
}

func dedupe(in []apierr.FieldError) []apierr.FieldError {
	seen := map[apierr.FieldError]bool{}
	out := in[:0]
	for _, f := range in {
		if !seen[f] {
			seen[f] = true
			out = append(out, f)
		}
	}
	return out
}

func summarize(fs []apierr.FieldError) string {
	parts := make([]string, 0, len(fs))
	for _, f := range fs {
		where := f.Pointer
		if f.Parameter != "" {
			where = "?" + f.Parameter
		}
		parts = append(parts, where+":"+f.Code)
	}
	return strings.Join(parts, ", ")
}
