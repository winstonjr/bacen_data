package domain

import "strings"

// NormalizeRaiz turns a CNPJ cell into the 8-digit CNPJ raiz. It accepts
// "00.066.670", " 24313102   ", numbers that lost leading zeros ("5717134",
// "5717134.0") and full 14-digit CNPJs (the root is kept). ok is false for an
// empty cell or a value that cannot be a CNPJ raiz; the digits found are then
// returned unpadded so the row can be stored and flagged (spec §4.3).
func NormalizeRaiz(cell string) (raiz string, ok bool) {
	s := strings.TrimSpace(cell)
	if i := strings.IndexByte(s, '.'); i > 0 && strings.Trim(s[i+1:], "0") == "" && isDigits(s[:i]) {
		s = s[:i] // spreadsheet number rendered as "5717134.0"
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '.' || r == '/' || r == '-' || r == ' ':
		default:
			return b.String(), false
		}
	}
	d := b.String()
	switch {
	case d == "":
		return "", false
	case len(d) <= 8:
		return strings.Repeat("0", 8-len(d)) + d, true
	case len(d) == 14:
		return d[:8], true
	default:
		return d, false
	}
}

func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}
