package domain

import (
	"regexp"
	"strings"
)

var (
	// cnpjFmt is a printed CNPJ raiz or full CNPJ ("34.337.707", "34.337.707/0001-00").
	cnpjFmt = regexp.MustCompile(`(^|[^\d.,])(\d{2}\.\d{3}\.\d{3})(/\d{4}-\d{2})?`)
	// cnpjBare is 14 or 8 bare digits shortly after the word "CNPJ".
	cnpjBare = regexp.MustCompile(`(?i)CNPJ[^\d]{0,12}(\d{14}|\d{8})\b`)
)

// NormalizeRaiz accepts a CNPJ raiz or full CNPJ with any punctuation and
// returns its 8-digit raiz.
func NormalizeRaiz(s string) (string, bool) {
	d := Digits(s)
	if len(d) != len(strings.Map(keepCNPJRune, s)) {
		return "", false
	}
	switch len(d) {
	case 8:
		return d, true
	case 14:
		if !ValidCNPJ(d) {
			return "", false
		}
		return d[:8], true
	}
	return "", false
}

// QueryRaiz is NormalizeRaiz for what people type in a search box: a full
// CNPJ with wrong check digits still names its raiz.
func QueryRaiz(s string) (string, bool) {
	if r, ok := NormalizeRaiz(s); ok {
		return r, true
	}
	d := Digits(s)
	if len(d) == 14 && len(d) == len(strings.Map(keepCNPJRune, s)) {
		return d[:8], true
	}
	return "", false
}

func keepCNPJRune(r rune) rune {
	switch {
	case r >= '0' && r <= '9':
		return r
	case r == '.' || r == '/' || r == '-' || r == ' ':
		return -1
	}
	return 'x' // any other rune makes the lengths differ
}

// ValidCNPJ checks the two check digits of a 14-digit CNPJ.
func ValidCNPJ(d string) bool {
	if len(d) != 14 || strings.Count(d, d[:1]) == 14 {
		return false
	}
	dv := func(n int) byte {
		w := 2
		sum := 0
		for i := n - 1; i >= 0; i-- {
			sum += int(d[i]-'0') * w
			w++
			if w > 9 {
				w = 2
			}
		}
		r := sum % 11
		if r < 2 {
			return '0'
		}
		return byte('0' + 11 - r)
	}
	return dv(12) == d[12] && dv(13) == d[13]
}

// FindCNPJRoots returns the distinct CNPJ raízes printed in a text, in order of
// first appearance. Full CNPJs need valid check digits; a printed raiz followed
// by ",dd" (an amount such as "12.345.678,00") or preceded by "R$" is not one.
func FindCNPJRoots(text string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(r string) {
		if !seen[r] {
			seen[r] = true
			out = append(out, r)
		}
	}
	for _, m := range cnpjFmt.FindAllStringSubmatchIndex(text, -1) {
		raiz := Digits(text[m[4]:m[5]])
		end := m[5]
		if m[6] >= 0 {
			if !ValidCNPJ(raiz + Digits(text[m[6]:m[7]])) {
				continue
			}
			end = m[7]
		} else if strings.HasPrefix(text[end:], ",") && len(text) > end+1 && isDigit(text[end+1]) {
			continue
		}
		if before := strings.TrimRight(text[:m[4]], "  "); strings.HasSuffix(before, "R$") {
			continue
		}
		add(raiz)
	}
	for _, m := range cnpjBare.FindAllStringSubmatch(text, -1) {
		d := m[1]
		if len(d) == 14 {
			if !ValidCNPJ(d) {
				continue
			}
			d = d[:8]
		}
		add(d)
	}
	return out
}

func isDigit(b byte) bool { return b >= '0' && b <= '9' }

// FormatRaiz prints a raiz as "34.337.707".
func FormatRaiz(r string) string {
	if len(r) != 8 {
		return r
	}
	return r[:2] + "." + r[2:5] + "." + r[5:]
}
