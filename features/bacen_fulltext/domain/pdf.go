package domain

import (
	"bytes"
	"regexp"
	"strconv"
	"strings"
)

// PDFFile is one entry of the Documentos field (spec F6).
type PDFFile struct {
	Name    string // e.g. C_Circ_2038_v2_L.pdf
	Version int    // N of _vN_, 0 when the name has no version
	Variant string // O (original), L (consolidated), P (marked-up); "" when absent
}

var pdfNameRe = regexp.MustCompile(`(?i)_v(\d+)_([A-Z])\.pdf$`)

// ParseDocumentos splits "C_Circ_2038_v1_O.pdf;173#;C_Circ_2038_v2_L.pdf;174#;"
// into its PDF files, in listed order. Non-PDF entries and the "<id>#" tokens
// are skipped; duplicates are kept once.
func ParseDocumentos(s string) []PDFFile {
	var out []PDFFile
	seen := map[string]bool{}
	for _, tok := range strings.Split(s, ";") {
		tok = strings.TrimSpace(tok)
		if !strings.HasSuffix(strings.ToLower(tok), ".pdf") || seen[tok] {
			continue
		}
		seen[tok] = true
		f := PDFFile{Name: tok}
		if m := pdfNameRe.FindStringSubmatch(tok); m != nil {
			f.Version, _ = strconv.Atoi(m[1])
			f.Variant = strings.ToUpper(m[2])
		}
		out = append(out, f)
	}
	return out
}

// variantRank orders variants within one version: consolidated clean text
// first, then the original, then the marked-up copy (spec §4.4).
func variantRank(v string) int {
	switch v {
	case "L":
		return 0
	case "O":
		return 1
	case "P":
		return 2
	default:
		return 3
	}
}

// SelectPDF picks the file to store: the highest version, and within it
// L > O > P (S18). ok is false when there is no PDF.
func SelectPDF(files []PDFFile) (best PDFFile, ok bool) {
	for _, f := range files {
		if !ok || f.Version > best.Version ||
			(f.Version == best.Version && variantRank(f.Variant) < variantRank(best.Variant)) {
			best, ok = f, true
		}
	}
	return best, ok
}

// IsPDF reports whether b looks like a PDF (S20: an HTML error page with
// status 200 is rejected).
func IsPDF(b []byte) bool {
	return bytes.HasPrefix(b, []byte("%PDF-"))
}
