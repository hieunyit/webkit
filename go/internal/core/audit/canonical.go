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

// PostgreSQL numeric limits (PostgreSQL 16): at most 131072 digits before the decimal point, a display scale of at
// most 16383, and an exponent of at most INT_MAX/2 in a literal. A number beyond them is refused by jsonb, so it is
// refused here before it is hashed.
const (
	pgNumericMaxIntDigits = 131072
	pgNumericMaxScale     = 16383
	pgNumericMaxExponent  = 1<<30 - 1
)

// A short literal with a large exponent expands to a long text (json.Number("1e131071") to 128 KiB). The expansion
// is bounded per number (every float64 and every integer type fits well inside) and per document; past either bound
// the changes are refused (errNumberRange). Text PostgreSQL gives back has no exponent, so stored rows never expand.
const (
	maxNumberExpansion   = 1024
	maxDocumentExpansion = 1 << 20
)

var errNumberRange = errors.New("audit: number in changes is out of range")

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
	budget := maxDocumentExpansion
	if norm, err = pgNumbers(norm, &budget); err != nil {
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

// mapNumbers replaces every json.Number of a decoded value by f(number), in place.
func mapNumbers(v any, f func(json.Number) (json.Number, error)) (any, error) {
	switch t := v.(type) {
	case json.Number:
		return f(t)
	case map[string]any:
		for k, x := range t {
			n, err := mapNumbers(x, f)
			if err != nil {
				return nil, err
			}
			t[k] = n
		}
	case []any:
		for i, x := range t {
			n, err := mapNumbers(x, f)
			if err != nil {
				return nil, err
			}
			t[i] = n
		}
	}
	return v, nil
}

// pgNumbers rewrites every json.Number of a decoded value in PostgreSQL numeric text form, spending at most *budget
// bytes of expansion over the document.
func pgNumbers(v any, budget *int) (any, error) {
	return mapNumbers(v, func(n json.Number) (json.Number, error) {
		s, err := pgNumericText(string(n))
		if err != nil {
			return "", err
		}
		if *budget -= max(0, len(s)-len(n)); *budget < 0 {
			return "", errNumberRange
		}
		return json.Number(s), nil
	})
}

// pgNumericText is the text PostgreSQL gives back for the JSON number literal lit stored in jsonb (numeric_in then
// numeric_out): the exponent is applied, the display scale is the literal's fraction digits minus the exponent (at
// least 0), leading zeros go and zero has no sign. A zero takes any exponent PostgreSQL accepts (0e200000 is 0).
func pgNumericText(lit string) (string, error) {
	s := lit
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	exp := 0
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		e, err := strconv.Atoi(strings.TrimPrefix(s[i+1:], "+"))
		if err != nil || e > pgNumericMaxExponent || e < -pgNumericMaxExponent {
			return "", errNumberRange
		}
		exp, s = e, s[:i]
	}
	intPart, frac, _ := strings.Cut(s, ".")
	if intPart == "" || strings.Trim(intPart+frac, "0123456789") != "" {
		return "", errors.New("audit: invalid number " + strconv.Quote(lit))
	}
	digits := intPart + frac
	scale := max(0, len(frac)-exp)
	if scale > pgNumericMaxScale {
		return "", errNumberRange
	}
	lead := len(digits) - len(strings.TrimLeft(digits, "0"))
	zero := lead == len(digits)
	point := len(intPart) + exp // position of the decimal point in digits
	intDigits := 1
	if !zero {
		intDigits = max(1, point-lead)
	}
	if intDigits > pgNumericMaxIntDigits {
		return "", errNumberRange
	}
	// Checked before the text is built: the integer digits, the point and the fraction, against the literal.
	if outLen := intDigits + len("-.") + scale; outLen-len(lit) > maxNumberExpansion {
		return "", errNumberRange
	}
	if zero { // no sign, no integer digit but "0", whatever the exponent
		return withScale("0", "", scale), nil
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
	out := withScale(ip, fp, scale)
	if neg {
		out = "-" + out
	}
	return out, nil
}

// withScale is ip with the fraction fp, padded with zeros to scale digits (fp is either empty or scale digits long).
func withScale(ip, fp string, scale int) string {
	if scale == 0 {
		return ip
	}
	if fp == "" {
		fp = strings.Repeat("0", scale)
	}
	return ip + "." + fp
}

// canonicalChanges is the canonical form of stored changes (jsonb text), the form every hash and entry MAC written
// since the canonical number form covers; ok is false when they cannot be decoded (a mismatch).
func canonicalChanges(stored []byte) (canon []byte, ok bool) {
	if len(stored) == 0 {
		c, _ := CanonicalJSON(nil)
		return c, true
	}
	canon, err := CanonicalJSON(json.RawMessage(stored))
	return canon, err == nil
}

// legacyChanges is the form a row written before the canonical number form may have been hashed over, for the
// callers to try only when the canonical form fails. Such a row was hashed over the writer's own text: Go writes a
// float64 1e21 as 1e+21 where PostgreSQL gives back 1000000000000000000000. Each stored number is spelled as Go writes
// the float64 it decodes to, only when that spelling is exact: its PostgreSQL text is the stored text. Otherwise
// (2^53+1, 1.10, 1000000000000000000000.0) the number keeps its stored text. So the legacy form names exactly the
// stored numbers, and no stored number can be changed to another one with the same legacy form. ok is false when there
// is nothing different from canon to try.
func legacyChanges(stored, canon []byte) (legacy []byte, ok bool) {
	if len(stored) == 0 {
		return nil, false
	}
	v, err := decodeNumbers(json.RawMessage(stored))
	if err != nil {
		return nil, false
	}
	v, err = mapNumbers(v, func(n json.Number) (json.Number, error) {
		cn, err := pgNumericText(string(n))
		if err != nil {
			return "", err
		}
		if f, ferr := strconv.ParseFloat(string(n), 64); ferr == nil { // out of float64 range: keep the stored text
			if g, gerr := json.Marshal(f); gerr == nil {
				if pg, perr := pgNumericText(string(g)); perr == nil && pg == cn {
					return json.Number(g), nil
				}
			}
		}
		return json.Number(cn), nil
	})
	if err != nil {
		return nil, false
	}
	if legacy, err = json.Marshal(v); err != nil || bytes.Equal(legacy, canon) {
		return nil, false
	}
	return legacy, true
}
