package domain

import (
	"regexp"
	"strings"
)

var (
	cnpjFull = regexp.MustCompile(`(^|[^\d.,])(\d{2}\.\d{3}\.\d{3})[/ ]?(\d{4})-?\s?(\d{2})`)
	cnpjRaiz = regexp.MustCompile(`(?i)\b(?:CNPJ|CGC)(?:\s*(?:n[º°o.]*|:|-))*\s*(\d{2}\.?\d{3}\.?\d{3})(?:[/ ]?(\d{4})-?(\d{2}))?`)
	procRx   = regexp.MustCompile(`(?i)\b(?:Processo|PE|Pt)(?:\s*(?:n[º°o.]*|:))*\s+(\d{5,}(?:[./-]\d+)*)`)
)

// ValidCNPJ checks the two check digits of a 14-digit CNPJ (or CGC).
func ValidCNPJ(d string) bool {
	if len(d) != 14 || strings.Count(d, d[:1]) == 14 {
		return false
	}
	dv := func(n int) byte {
		w, sum := 2, 0
		for i := n - 1; i >= 0; i-- {
			sum += int(d[i]-'0') * w
			if w++; w > 9 {
				w = 2
			}
		}
		if r := sum % 11; r >= 2 {
			return byte('0' + 11 - r)
		}
		return '0'
	}
	return dv(12) == d[12] && dv(13) == d[13]
}

func digits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// FindRoots returns the distinct CNPJ raízes in a plain text, in order: full
// CNPJs/CGCs with valid check digits anywhere, and raízes printed right after
// "CNPJ" or "CGC" (§4.4).
func FindRoots(text string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(r string) {
		if len(r) == 8 && !seen[r] {
			seen[r] = true
			out = append(out, r)
		}
	}
	for _, m := range cnpjFull.FindAllStringSubmatch(text, -1) {
		d := digits(m[2] + m[3] + m[4])
		if ValidCNPJ(d) {
			add(d[:8])
		}
	}
	for _, m := range cnpjRaiz.FindAllStringSubmatch(text, -1) {
		r := digits(m[1])
		if m[2] != "" {
			if !ValidCNPJ(r + m[2] + m[3]) {
				continue
			}
		}
		add(r)
	}
	return out
}

// FindProcessos returns the distinct process numbers in a plain text.
func FindProcessos(text string) []string {
	seen := map[string]bool{}
	var out []string
	for _, m := range procRx.FindAllStringSubmatch(text, -1) {
		if p := m[1]; !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}
