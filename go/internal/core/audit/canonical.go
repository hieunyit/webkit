package audit

import (
	"bytes"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
)

// The changes of an audit event are hashed (event hash, plugin entry MAC) as canonical JSON: compact, keys sorted,
// and every number written as PostgreSQL writes it back from jsonb (numeric::text: no exponent, the scale of the
// literal kept; 1e3 → 1000, 1e-7 → 0.0000001, 1.10 → 1.10, -0 → 0). The stored row is read back from jsonb, so the
// writer, the plugin drain and VerifyChain all hash the same text, whichever way the number was written (int64 above
// 2^53, float64, json.Number, json.RawMessage). See docs/DECISIONS.md (2026-12-25, audit numbers).

// PostgreSQL numeric limits (PostgreSQL 16: NUMERIC_MAX_DISPLAY_SCALE for input, NUMERIC_WEIGHT_MAX): a number beyond
// them is refused by jsonb, so it is refused here before it is hashed.
const (
	pgNumericMaxIntDigits = 131072
	pgNumericMaxScale     = 16383
)

var errNumberRange = errors.New("audit: number in changes is out of the PostgreSQL numeric range")

// CanonicalJSON produces deterministic compact JSON with sorted keys and numbers in PostgreSQL numeric text form, so
// hash verification matches across jsonb round-trips.
func CanonicalJSON(v any) ([]byte, error) {
	if v == nil {
		return []byte("{}"), nil
	}
	norm, err := decodeNumbers(v)
	if err != nil {
		return nil, err
	}
	if norm, err = pgNumbers(norm); err != nil {
		return nil, err
	}
	return json.Marshal(norm)
}

// decodeNumbers marshals v and decodes it back with json.Number, so every number keeps the literal it was written as.
func decodeNumbers(v any) (any, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var norm any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&norm); err != nil {
		return nil, err
	}
	return norm, nil
}

// pgNumbers rewrites every json.Number of a decoded value in PostgreSQL numeric text form.
func pgNumbers(v any) (any, error) {
	switch t := v.(type) {
	case json.Number:
		s, err := pgNumericText(string(t))
		return json.Number(s), err
	case map[string]any:
		for k, x := range t {
			n, err := pgNumbers(x)
			if err != nil {
				return nil, err
			}
			t[k] = n
		}
	case []any:
		for i, x := range t {
			n, err := pgNumbers(x)
			if err != nil {
				return nil, err
			}
			t[i] = n
		}
	}
	return v, nil
}

// pgNumericText is the text PostgreSQL gives back for the JSON number literal lit stored in jsonb (numeric_in then
// numeric_out): the exponent is applied, the display scale is the literal's fraction digits minus the exponent (at
// least 0), leading zeros go and zero has no sign.
func pgNumericText(lit string) (string, error) {
	s := lit
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	exp := 0
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		e, err := strconv.Atoi(strings.TrimPrefix(s[i+1:], "+"))
		if err != nil || e > pgNumericMaxIntDigits || e < -pgNumericMaxScale-len(s) {
			return "", errNumberRange
		}
		exp, s = e, s[:i]
	}
	intPart, frac, _ := strings.Cut(s, ".")
	if intPart == "" || strings.Trim(intPart+frac, "0123456789") != "" {
		return "", errors.New("audit: invalid number " + strconv.Quote(lit))
	}
	digits := intPart + frac
	point := len(intPart) + exp // position of the decimal point in digits
	scale := max(0, len(frac)-exp)
	if scale > pgNumericMaxScale {
		return "", errNumberRange
	}
	var ip, fp string
	switch {
	case point <= 0:
		ip, fp = "0", strings.Repeat("0", -point)+digits
	case point >= len(digits):
		ip = digits + strings.Repeat("0", point-len(digits))
	default:
		ip, fp = digits[:point], digits[point:]
	}
	// The fraction has exactly scale digits: scale = len(frac) - exp = len(digits) - point when the point is inside or
	// left of the digits, and 0 (no fraction) when the exponent moved it right of them.
	if ip = strings.TrimLeft(ip, "0"); ip == "" {
		ip = "0"
	}
	if len(ip) > pgNumericMaxIntDigits {
		return "", errNumberRange
	}
	out := ip
	if fp != "" {
		out += "." + fp
	}
	if neg && strings.Trim(ip+fp, "0") != "" {
		out = "-" + out
	}
	return out, nil
}

// changesHashInputs returns the canonical forms of stored changes (jsonb text) a recorded hash may cover: the
// canonical form, then the legacy one when it differs and is exact. Rows written before the canonical number form
// were hashed over the writer's own text, which VerifyChain used to rebuild by decoding every number as a float64 (Go
// writes a float64 1e21 as 1e+21, PostgreSQL gives back 1000000000000000000000). That legacy form is accepted only
// when it names exactly the stored numbers (its canonical form is the stored one's): a float64 decode that rounds or
// drops a digit (2^53+1, 1.10) never stands for the stored value, so no stored number can be changed to another one
// with the same legacy form. readable is false when the stored changes cannot be decoded (a mismatch).
func changesHashInputs(stored []byte) (inputs [][]byte, readable bool) {
	if len(stored) == 0 {
		c, _ := CanonicalJSON(nil)
		return [][]byte{c}, true
	}
	canon, err := CanonicalJSON(json.RawMessage(stored))
	if err != nil {
		return nil, false
	}
	inputs = [][]byte{canon}
	if legacy, ok := legacyCanonicalJSON(stored); ok && !bytes.Equal(legacy, canon) {
		if again, err := CanonicalJSON(json.RawMessage(legacy)); err == nil && bytes.Equal(again, canon) {
			inputs = append(inputs, legacy)
		}
	}
	return inputs, true
}

// legacyCanonicalJSON is the canonical form VerifyChain computed before the canonical number form: numbers decoded as
// float64 and written back by encoding/json.
func legacyCanonicalJSON(stored []byte) ([]byte, bool) {
	var v any
	if json.Unmarshal(stored, &v) != nil {
		return nil, false
	}
	norm, err := decodeNumbers(v)
	if err != nil {
		return nil, false
	}
	out, err := json.Marshal(norm)
	return out, err == nil
}
