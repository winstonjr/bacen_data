package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"html"
	"regexp"
	"strings"
	"time"

	"golang.org/x/text/unicode/norm"
)

// ContentHash is the hex sha256 of an item's normalised fields.
type ContentHash string

var (
	tagRe   = regexp.MustCompile(`(?s)<[^>]*>`)
	spaceRe = regexp.MustCompile(`\s+`)
)

// NormalizeText turns HTML or text into a canonical plain-text form:
// tags removed, entities decoded, Unicode NFC, whitespace collapsed.
// Decoding runs twice because some BCB payloads are double-escaped.
func NormalizeText(s string) string {
	s = html.UnescapeString(s)
	s = tagRe.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	s = strings.ReplaceAll(s, " ", " ")
	s = norm.NFC.String(s)
	s = spaceRe.ReplaceAllString(s, " ")
	return strings.TrimSpace(s)
}

// HashOf hashes (title, published UTC, body) after normalisation, so the
// same item read as Atom XML or as JSON yields the same hash.
func HashOf(title string, published time.Time, body string) ContentHash {
	ts := ""
	if !published.IsZero() {
		ts = published.UTC().Format(time.RFC3339)
	}
	h := sha256.New()
	h.Write([]byte(NormalizeText(title)))
	h.Write([]byte{0x1f})
	h.Write([]byte(ts))
	h.Write([]byte{0x1f})
	h.Write([]byte(NormalizeText(body)))
	return ContentHash(hex.EncodeToString(h.Sum(nil)))
}
