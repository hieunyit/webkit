// Package httpx provides strict JSON request/response helpers, SEC-08/SEC-20 validators, and problem+json handlers.
package httpx

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/go-chi/chi/v5"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
)

const (
	MaxBody      = 1 << 20 // 1 MB (SEC-20)
	MaxJSONDepth = 20      // SEC-20
	MaxArrayLen  = 200     // SEC-20
	MaxURLLen    = 2048    // SEC-08
)

var labelKeyRe = regexp.MustCompile(`^[a-z0-9_.-]{1,63}$`)

// JSON writes v with the given status (v nil => no body).
func JSON(w http.ResponseWriter, status int, v any) {
	if v == nil {
		w.WriteHeader(status)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func Created(w http.ResponseWriter, location string, v any) {
	w.Header().Set("Location", location)
	JSON(w, http.StatusCreated, v)
}

func NoContent(w http.ResponseWriter) { w.WriteHeader(http.StatusNoContent) }

// Decode reads a strict JSON body into v: 415 on wrong Content-Type, 413 on >1MB,
// 400 on bad syntax/unknown fields/excessive depth or array length (SEC-20).
func Decode(r *http.Request, v any) error {
	return decodeWithMediaTypes(r, v, "application/json")
}

// DecodeMergePatch decodes PATCH bodies accepting application/merge-patch+json or application/json (spec 3.2).
func DecodeMergePatch(r *http.Request, v any) error {
	return decodeWithMediaTypes(r, v, "application/merge-patch+json", "application/json")
}

func decodeWithMediaTypes(r *http.Request, v any, allowed ...string) error {
	ct := r.Header.Get("Content-Type")
	mediaType, _, err := mime.ParseMediaType(ct)
	if err != nil {
		return apierr.UnsupportedMediaType()
	}
	ok := false
	for _, a := range allowed {
		if strings.EqualFold(mediaType, a) {
			ok = true
			break
		}
	}
	if !ok {
		return apierr.UnsupportedMediaType()
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, MaxBody+1))
	if err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			return apierr.PayloadTooLarge()
		}
		return apierr.InvalidRequest("Không thể đọc dữ liệu yêu cầu").WithCause(err)
	}
	if len(raw) > MaxBody {
		return apierr.PayloadTooLarge()
	}
	if err := checkJSONLimits(raw, MaxJSONDepth, MaxArrayLen); err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return MapJSONError(err)
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return apierr.InvalidRequest("JSON chứa dữ liệu thừa")
	}
	return nil
}

// MapJSONError maps an encoding/json decode error to an API error: unknown field -> 422 validation_failed
// with errors[].code=unknown_field and a JSON pointer (spec 1.3); anything else -> 400 invalid_request.
func MapJSONError(err error) error {
	if err == nil {
		return nil
	}
	const prefix = "json: unknown field "
	if msg := err.Error(); strings.HasPrefix(msg, prefix) {
		name := strings.Trim(strings.TrimPrefix(msg, prefix), `"`)
		ptr := "/" + strings.NewReplacer("~", "~0", "/", "~1").Replace(name)
		return apierr.Validation(apierr.Field(ptr, apierr.FieldUnknownField, "Trường không được hỗ trợ")).WithCause(err)
	}
	return apierr.InvalidRequest("JSON không hợp lệ").WithCause(err)
}

// DecodeOptional is like Decode but accepts an empty body (custom methods whose body is optional).
// An empty body leaves v untouched.
func DecodeOptional(r *http.Request, v any) error {
	if r.Body == nil || r.Body == http.NoBody || r.ContentLength == 0 {
		return nil
	}
	return Decode(r, v)
}

// checkJSONLimits enforces SEC-20: max JSON nesting depth (20) and max array items (200).
func checkJSONLimits(raw []byte, maxDepth, maxArray int) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	type frame struct {
		isArray bool
		count   int
	}
	var stack []frame
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return apierr.InvalidRequest("JSON không hợp lệ").WithCause(err)
		}
		if d, ok := tok.(json.Delim); ok {
			switch d {
			case '{', '[':
				if len(stack) > 0 && stack[len(stack)-1].isArray {
					stack[len(stack)-1].count++
					if stack[len(stack)-1].count > maxArray {
						return apierr.InvalidRequest("Mảng vượt quá giới hạn 200 phần tử")
					}
				}
				stack = append(stack, frame{isArray: d == '['})
				if len(stack) > maxDepth {
					return apierr.InvalidRequest("Độ sâu JSON vượt quá giới hạn 20")
				}
			case '}', ']':
				if len(stack) > 0 {
					stack = stack[:len(stack)-1]
				}
			}
			continue
		}
		if len(stack) > 0 && stack[len(stack)-1].isArray {
			stack[len(stack)-1].count++
			if stack[len(stack)-1].count > maxArray {
				return apierr.InvalidRequest("Mảng vượt quá giới hạn 200 phần tử")
			}
		}
	}
}

// ValidateURL checks SEC-08: http/https only, max 2048 chars, rejects javascript:/data:.
func ValidateURL(raw string) error {
	if len(raw) == 0 || len(raw) > MaxURLLen {
		return apierr.Validation(apierr.Field("", apierr.FieldTooLong, "URL không hợp lệ hoặc vượt quá 2048 ký tự"))
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return apierr.Validation(apierr.Field("", apierr.FieldInvalidFormat, "URL chỉ chấp nhận http hoặc https"))
	}
	return nil
}

// ValidateLabels validates label map keys ([a-z0-9_.-]{1,63}) and values (<=255 chars) per spec section 2.
func ValidateLabels(labels map[string]string) error {
	var fields []apierr.FieldError
	for k, v := range labels {
		if !labelKeyRe.MatchString(k) {
			fields = append(fields, apierr.Field("/labels/"+k, apierr.FieldInvalidFormat, "Khoá nhãn không hợp lệ"))
		}
		if len(v) > 255 {
			fields = append(fields, apierr.Field("/labels/"+k, apierr.FieldTooLong, "Giá trị nhãn tối đa 255 ký tự"))
		}
	}
	if len(fields) > 0 {
		return apierr.Validation(fields...)
	}
	return nil
}

// Fail renders err as problem+json.
func Fail(w http.ResponseWriter, r *http.Request, err error) { apierr.Write(w, r, err) }

// NotFoundHandler renders 404 problem+json.
func NotFoundHandler(w http.ResponseWriter, r *http.Request) {
	apierr.Write(w, r, apierr.NotFound())
}

// MethodNotAllowedHandler renders 405 problem+json with Allow header.
func MethodNotAllowedHandler(allow ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		apierr.Write(w, r, apierr.MethodNotAllowed(allow...))
	}
}

// SetRouterFallbacks installs problem+json 404 and 405 handlers on mux (spec 6.1). The 405 response carries an
// Allow header listing the methods registered for the requested path.
func SetRouterFallbacks(mux *chi.Mux) {
	mux.NotFound(NotFoundHandler)
	mux.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
		var allow []string
		for _, m := range []string{http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
			if m == r.Method {
				continue
			}
			rctx := chi.NewRouteContext()
			if mux.Match(rctx, m, r.URL.Path) {
				allow = append(allow, m)
			}
		}
		apierr.Write(w, r, apierr.MethodNotAllowed(allow...))
	})
}
