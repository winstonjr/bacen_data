// Package domain holds the pure logic of the /app frontend: text folding,
// CNPJ and name mentions, search queries, custom feed rules and feed items.
package domain

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Fold is the matching form of a text: upper case, no accents, letters and
// digits kept, everything else turned into single spaces.
func Fold(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	space := true
	for _, r := range norm.NFKD.String(s) {
		switch {
		case unicode.Is(unicode.Mn, r):
			continue
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(unicode.ToUpper(r))
			space = false
		default:
			if !space {
				b.WriteByte(' ')
				space = true
			}
		}
	}
	return strings.TrimRight(b.String(), " ")
}

// Tokens splits a text into folded tokens.
func Tokens(s string) []string { return strings.Fields(Fold(s)) }

// Digits keeps only the ASCII digits of s.
func Digits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// PlainText turns the HTML BCB publishes (ementas and full texts) into plain
// text: tags dropped, block tags as line breaks, entities decoded, blank runs
// collapsed.
func PlainText(h string) string {
	if !strings.ContainsAny(h, "<&") {
		return strings.TrimSpace(h)
	}
	var b strings.Builder
	b.Grow(len(h))
	for i := 0; i < len(h); {
		c := h[i]
		switch {
		case c == '<':
			j := strings.IndexByte(h[i:], '>')
			if j < 0 {
				b.WriteString(h[i:])
				i = len(h)
				continue
			}
			tag := strings.ToLower(strings.TrimLeft(h[i+1:i+j], "/"))
			if k := strings.IndexAny(tag, " \t\n/"); k >= 0 {
				tag = tag[:k]
			}
			if blockTags[tag] {
				b.WriteByte('\n')
			}
			if tag == "script" || tag == "style" {
				end := strings.Index(strings.ToLower(h[i+j:]), "</"+tag)
				if end >= 0 {
					i += j + end
					continue
				}
			}
			i += j + 1
		case c == '&':
			j := strings.IndexByte(h[i:min(len(h), i+12)], ';')
			if j > 0 {
				if r, ok := entity(h[i+1 : i+j]); ok {
					b.WriteString(r)
					i += j + 1
					continue
				}
			}
			b.WriteByte(c)
			i++
		default:
			b.WriteByte(c)
			i++
		}
	}
	lines := strings.Split(b.String(), "\n")
	out := lines[:0]
	for _, l := range lines {
		if l = strings.Join(strings.Fields(l), " "); l != "" {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

var blockTags = map[string]bool{"p": true, "br": true, "div": true, "li": true, "tr": true, "h1": true,
	"h2": true, "h3": true, "h4": true, "h5": true, "h6": true, "table": true, "ul": true, "ol": true, "blockquote": true}

func entity(name string) (string, bool) {
	switch name {
	case "amp":
		return "&", true
	case "lt":
		return "<", true
	case "gt":
		return ">", true
	case "quot":
		return `"`, true
	case "apos", "#39":
		return "'", true
	case "nbsp", "#160":
		return " ", true
	case "ordm":
		return "º", true
	case "ordf":
		return "ª", true
	case "sect":
		return "§", true
	case "ndash":
		return "–", true
	case "mdash":
		return "—", true
	}
	if strings.HasPrefix(name, "#") {
		n, base := name[1:], 10
		if strings.HasPrefix(n, "x") || strings.HasPrefix(n, "X") {
			n, base = n[1:], 16
		}
		v := 0
		for _, r := range n {
			d := strings.IndexRune("0123456789abcdef", unicode.ToLower(r))
			if d < 0 || d >= base {
				return "", false
			}
			v = v*base + d
		}
		if v > 0 && v < 0x110000 {
			return string(rune(v)), true
		}
	}
	return "", false
}
