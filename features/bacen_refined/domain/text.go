// Package domain holds the pure logic of bacen_refined: text normalisation,
// the rule lexicon, CNPJ / process / registry-name finders and the classifier.
package domain

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// PlainText turns the HTML BCB publishes into plain text: tags dropped, block
// tags as line breaks, common entities decoded, blank runs collapsed.
func PlainText(h string) string {
	if !strings.ContainsAny(h, "<&") {
		return collapse(h)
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
			switch tag {
			case "p", "br", "div", "li", "tr", "h1", "h2", "h3", "h4", "table":
				b.WriteByte('\n')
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
	return collapse(b.String())
}

func collapse(s string) string {
	lines := strings.Split(strings.ReplaceAll(s, "\r", "\n"), "\n")
	out := lines[:0]
	for _, l := range lines {
		if l = strings.Join(strings.Fields(l), " "); l != "" {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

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
	case "ndash":
		return "–", true
	case "mdash":
		return "—", true
	case "#58":
		return ":", true
	}
	if strings.HasPrefix(name, "#") {
		v := 0
		for _, r := range name[1:] {
			if r < '0' || r > '9' {
				return "", false
			}
			v = v*10 + int(r-'0')
		}
		if v > 0 && v < 0x110000 {
			return string(rune(v)), true
		}
	}
	return "", false
}

// Folded is a matching form of a plain text (lower case, no accents, letters
// and digits kept, everything else a single space, line-break hyphens
// removed) with the offset in the plain text of every folded byte, so a match
// on the folded text gives back the original words.
type Folded struct {
	Text  string
	plain string
	at    []int // at[i] = byte offset in plain of folded byte i
}

// Fold builds the folded form of a plain text (§4.1).
func Fold(plain string) Folded {
	var b []byte
	var at []int
	space := true
	for o := 0; o < len(plain); {
		r, size := utf8.DecodeRuneInString(plain[o:])
		wrote := false
		for _, d := range norm.NFKD.String(string(r)) {
			switch {
			case unicode.Is(unicode.Mn, d):
			case unicode.IsLetter(d) || unicode.IsDigit(d):
				for _, c := range []byte(string(unicode.ToLower(d))) {
					b = append(b, c)
					at = append(at, o)
				}
				space, wrote = false, true
			case d == '-' && !space:
				b = append(b, '-')
				at = append(at, o)
				wrote = true
				space = false
			}
		}
		if !wrote && !space {
			b = append(b, ' ')
			at = append(at, o)
			space = true
		}
		o += size
	}
	// De-hyphenate "acolhimen- to" → "acolhimento"; other hyphens become spaces.
	out, outAt := b[:0:0], at[:0:0]
	for i := 0; i < len(b); i++ {
		if b[i] == '-' {
			prevLetter := i > 0 && isLower(b[i-1])
			if prevLetter && i+2 < len(b) && b[i+1] == ' ' && isLower(b[i+2]) {
				i++ // drop "- "
				continue
			}
			if len(out) > 0 && out[len(out)-1] == ' ' {
				continue
			}
			out = append(out, ' ')
			outAt = append(outAt, at[i])
			continue
		}
		if b[i] == ' ' && len(out) > 0 && out[len(out)-1] == ' ' {
			continue
		}
		out = append(out, b[i])
		outAt = append(outAt, at[i])
	}
	for len(out) > 0 && out[len(out)-1] == ' ' {
		out, outAt = out[:len(out)-1], outAt[:len(outAt)-1]
	}
	return Folded{Text: string(out), plain: plain, at: outAt}
}

func isLower(c byte) bool { return c >= 'a' && c <= 'z' }

// Span returns the plain-text offsets and words of folded bytes [i, j).
func (f Folded) Span(i, j int) (int, int, string) {
	if i < 0 || j <= i || j > len(f.at) {
		return 0, 0, ""
	}
	start := f.at[i]
	end := f.at[j-1]
	_, size := utf8.DecodeRuneInString(f.plain[end:])
	end += size
	return start, end, f.plain[start:end]
}
