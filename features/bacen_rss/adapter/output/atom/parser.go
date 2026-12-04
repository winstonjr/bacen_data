// Package atom parses BCB's Atom feeds and implements output.FeedFetcher.
package atom

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"

	"golang.org/x/text/encoding/charmap"

	"bacen/features/bacen_rss/port/output"
)

const atomNS = "http://www.w3.org/2005/Atom"

var (
	bom       = []byte{0xEF, 0xBB, 0xBF}
	encAttrRe = regexp.MustCompile(`(?i)(<\?xml[^>]*encoding=["'])([^"']+)(["'])`)
	// ErrNotAtom is returned when the body is not an Atom <feed> document.
	ErrNotAtom = errors.New("not an Atom feed")
)

type xmlEntry struct {
	ID      string `xml:"id"`
	Title   string `xml:"title"`
	Updated string `xml:"updated"`
	Links   []struct {
		Rel  string `xml:"rel,attr"`
		Href string `xml:"href,attr"`
	} `xml:"link"`
	Content string `xml:"content"`
}

// Parse decodes an Atom document into entries, keeping each <entry> element
// verbatim in RawXML (S24, S28).
func Parse(body []byte) ([]output.AtomEntry, error) {
	doc, err := toUTF8(body)
	if err != nil {
		return nil, err
	}

	dec := xml.NewDecoder(bytes.NewReader(doc))
	// After toUTF8 every declared label is treated as UTF-8 (e.g. "pt-br").
	dec.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }

	var (
		entries []output.AtomEntry
		depth   int
		sawFeed bool
	)
	for {
		off := dec.InputOffset()
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("atom: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			if depth == 1 {
				if t.Name.Local != "feed" || (t.Name.Space != "" && t.Name.Space != atomNS) {
					return nil, fmt.Errorf("%w: root element <%s>", ErrNotAtom, t.Name.Local)
				}
				sawFeed = true
				continue
			}
			if depth == 2 && t.Name.Local == "entry" {
				var e xmlEntry
				if err := dec.DecodeElement(&e, &t); err != nil {
					return nil, fmt.Errorf("atom: entry: %w", err)
				}
				depth--
				entries = append(entries, toEntry(e, string(doc[off:dec.InputOffset()])))
			}
		case xml.EndElement:
			depth--
		}
	}
	if !sawFeed {
		return nil, ErrNotAtom
	}
	return entries, nil
}

func toEntry(e xmlEntry, raw string) output.AtomEntry {
	out := output.AtomEntry{
		ID:          strings.TrimSpace(e.ID),
		Title:       strings.TrimSpace(e.Title),
		UpdatedRaw:  strings.TrimSpace(e.Updated),
		ContentHTML: e.Content,
		RawXML:      strings.TrimSpace(raw),
	}
	if t, err := time.Parse(time.RFC3339, out.UpdatedRaw); err == nil {
		out.Updated = t
	}
	for _, l := range e.Links {
		if l.Rel == "" || l.Rel == "alternate" {
			out.Link = l.Href
			break
		}
	}
	return out
}

// toUTF8 strips a BOM and transcodes Latin-1/Windows-1252 bodies, rewriting
// their declaration, so byte offsets index a UTF-8 document.
func toUTF8(body []byte) ([]byte, error) {
	body = bytes.TrimPrefix(body, bom)
	m := encAttrRe.FindSubmatchIndex(body)
	if m == nil {
		return body, nil
	}
	label := strings.ToLower(string(body[m[4]:m[5]]))
	var cm *charmap.Charmap
	switch label {
	case "iso-8859-1", "latin1", "latin-1", "iso8859-1":
		cm = charmap.ISO8859_1
	case "windows-1252", "cp1252":
		cm = charmap.Windows1252
	default:
		return body, nil
	}
	decoded, err := cm.NewDecoder().Bytes(body)
	if err != nil {
		return nil, fmt.Errorf("atom: transcode %s: %w", label, err)
	}
	return encAttrRe.ReplaceAll(decoded, []byte("${1}utf-8${3}")), nil
}
