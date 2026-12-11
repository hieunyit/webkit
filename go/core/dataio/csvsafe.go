package dataio

import "strings"

func isFormulaPrefix(b byte) bool {
	return b == '=' || b == '+' || b == '-' || b == '@' || b == '\t' || b == '\r' || b == '\n'
}

// isPureNumber matches plain integer/decimal values (e.g. -42, +3.14, -0.5) so numeric columns stay unquoted (CSV-03).
func isPureNumber(s string) bool {
	if s == "" {
		return false
	}
	i := 0
	if s[0] == '+' || s[0] == '-' {
		i = 1
		if i == len(s) {
			return false
		}
	}
	digits := 0
	dots := 0
	for ; i < len(s); i++ {
		c := s[i]
		if c >= '0' && c <= '9' {
			digits++
			continue
		}
		if c == '.' && dots == 0 {
			dots++
			continue
		}
		return false
	}
	return digits > 0
}

// EscapeCell mitigates CSV formula injection per OWASP (CSV-03): prefixes ' on cells starting with =,+,-,@,\t,\r,\n
// while leaving pure numeric values intact.
func EscapeCell(s string) string {
	if s == "" || !isFormulaPrefix(s[0]) || isPureNumber(s) {
		return s
	}
	return "'" + s
}

// UnescapeCell reverses EscapeCell on re-import (CSV-03).
func UnescapeCell(s string) string {
	if len(s) >= 2 && s[0] == '\'' && isFormulaPrefix(s[1]) {
		return s[1:]
	}
	return s
}

func stripUTF8BOM(b []byte) []byte {
	if len(b) >= 3 && b[0] == 0xEF && b[1] == 0xBB && b[2] == 0xBF {
		return b[3:]
	}
	return b
}

func sanitizeFilename(s string) string {
	s = strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			return r
		}
		return '_'
	}, s)
	if s == "" {
		return "export"
	}
	return s
}
