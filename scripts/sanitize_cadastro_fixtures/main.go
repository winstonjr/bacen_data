// Command sanitize_cadastro_fixtures masks e-mail local parts inside the
// Unicad fixture ZIPs (xls and xlsx), in place and length-preserving, then
// re-reads every spreadsheet and fails if an unmasked e-mail survives.
//
// The repository is public and these institutional e-mails often carry staff
// names ("4260.GUILHERME@BANK.COM.BR"). Domains, addresses and switchboard
// phones are institutional data and are kept.
//
// Usage: go run ./scripts/sanitize_cadastro_fixtures <dir with *.zip>
package main

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	xlsreader "github.com/sergrom/xls-reader"
)

// localChar reports whether b can be part of an e-mail local part.
func localChar(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || strings.IndexByte("._%+-", b) >= 0
}

// localParts returns, for every '@' in s, the run of local-part characters before it.
func localParts(s string) []string {
	var out []string
	for i := 0; i < len(s); i++ {
		if s[i] != '@' {
			continue
		}
		j := i
		for j > 0 && localChar(s[j-1]) {
			j--
		}
		if j < i {
			out = append(out, s[j:i])
		}
	}
	return out
}

// maskText masks the local parts of a plain-text buffer (xlsx XML) in place.
func maskText(b []byte) []byte {
	out := append([]byte(nil), b...)
	for i := range out {
		if out[i] != '@' {
			continue
		}
		for j := i - 1; j >= 0 && localChar(out[j]); j-- {
			out[j] = 'x'
		}
	}
	return out
}

// maskBIFF overwrites every occurrence of local that is followed by '@' in a
// BIFF8 stream with 'x'.
// Characters may be 8-bit or UTF-16LE (followed by NUL), and a CONTINUE record
// boundary (3C 00 len len, then a 1-byte option flag) may sit between any two
// characters. Only the character bytes are changed, so the structure is intact.
func maskBIFF(b []byte, local string) int {
	n := 0
	for start := 0; start < len(b); start++ {
		if b[start] != local[0] {
			continue
		}
		pos := make([]int, 0, len(local))
		p := start
		ok := true
		for k := 0; k < len(local); k++ {
			if k > 0 && p+5 <= len(b) && b[p] == 0x3C && b[p+1] == 0x00 && b[p+4] <= 1 && b[p] != local[k] {
				p += 5 // CONTINUE header + option flag
			}
			if p >= len(b) || b[p] != local[k] {
				ok = false
				break
			}
			pos = append(pos, p)
			p++
			if p < len(b) && b[p] == 0 && k+1 < len(local) && (p+1 < len(b) && (b[p+1] == local[k+1] || b[p+1] == 0x3C)) {
				p++ // UTF-16LE high byte
			}
		}
		if !ok || !atSign(b, p) {
			continue
		}
		for _, i := range pos {
			b[i] = 'x'
		}
		n++
	}
	return n
}

// atSign reports whether a real '@' starts at p: after an optional UTF-16 high
// byte and CONTINUE boundary, '@' must be followed by a domain character. This
// rejects the length byte 0x40 of the next shared string, which reads as '@'.
func atSign(b []byte, p int) bool {
	wide := false
	if p+1 < len(b) && b[p] == 0 && (b[p+1] == '@' || b[p+1] == 0x3C) {
		p++
		wide = true
	}
	if p+5 <= len(b) && b[p] == 0x3C && b[p+1] == 0x00 && b[p+4] <= 1 {
		p += 5
	}
	if p >= len(b) || b[p] != '@' {
		return false
	}
	next := p + 1
	if wide {
		if next >= len(b) || b[next] != 0 {
			return false
		}
		next++
	}
	return next < len(b) && domainChar(b[next])
}

func domainChar(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9'
}

func xlsCells(b []byte) ([]string, error) {
	wb, err := xlsreader.Parse(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	var cells []string
	for _, s := range wb.Sheets {
		for _, r := range s.Rows() {
			cells = append(cells, r...)
			cells = append(cells, "\x00row")
		}
		cells = append(cells, "\x00sheet")
	}
	return cells, nil
}

func sanitizeXLS(b []byte) ([]byte, error) {
	cells, err := xlsCells(b)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var locals []string
	for _, c := range cells {
		for _, l := range localParts(c) {
			if !seen[l] && strings.Trim(l, "xX") != "" {
				seen[l] = true
				locals = append(locals, l)
			}
		}
	}
	// Longest first: a short local part is often the tail of a longer one.
	sort.Slice(locals, func(i, j int) bool { return len(locals[i]) > len(locals[j]) })
	out := append([]byte(nil), b...)
	for _, l := range locals {
		if maskBIFF(out, l) == 0 {
			return nil, fmt.Errorf("could not locate local part %q in the BIFF stream", l)
		}
	}
	return out, nil
}

// rewriteZip applies f to every entry of a zip archive and returns the new archive.
func rewriteZip(in []byte, f func(name string, b []byte) ([]byte, error)) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(in), int64(len(in)))
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	for _, e := range zr.File {
		rc, err := e.Open()
		if err != nil {
			return nil, err
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			return nil, err
		}
		if b, err = f(e.Name, b); err != nil {
			return nil, fmt.Errorf("%s: %w", e.Name, err)
		}
		h := e.FileHeader
		w, err := zw.CreateHeader(&h)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(b); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func sanitizeEntry(name string, b []byte) ([]byte, error) {
	switch {
	case strings.HasSuffix(strings.ToLower(name), ".xlsx"):
		return rewriteZip(b, func(_ string, x []byte) ([]byte, error) { return maskText(x), nil })
	case strings.HasSuffix(strings.ToLower(name), ".xls"):
		out, err := sanitizeXLS(b)
		if err != nil {
			return nil, err
		}
		return out, verifyXLS(b, out)
	}
	return b, nil
}

// verifyXLS re-reads both workbooks and requires every sanitised cell to equal
// the original cell with only its e-mail local parts masked.
func verifyXLS(orig, out []byte) error {
	a, err := xlsCells(orig)
	if err != nil {
		return err
	}
	b, err := xlsCells(out)
	if err != nil {
		return fmt.Errorf("sanitised file no longer parses: %w", err)
	}
	if len(a) != len(b) {
		return fmt.Errorf("cell count changed: %d -> %d", len(a), len(b))
	}
	for i := range a {
		if want := string(maskText([]byte(a[i]))); b[i] != want {
			return fmt.Errorf("cell %d: got %q, want %q", i, b[i], want)
		}
	}
	return nil
}

// verifyNoLocalParts re-reads a sanitised spreadsheet and fails if any e-mail
// local part is not all 'x'.
func verifyNoLocalParts(name string, b []byte) ([]byte, error) {
	var texts []string
	switch {
	case strings.HasSuffix(strings.ToLower(name), ".xls"):
		cells, err := xlsCells(b)
		if err != nil {
			return nil, err
		}
		texts = cells
	case strings.HasSuffix(strings.ToLower(name), ".xlsx"):
		if _, err := rewriteZip(b, func(_ string, x []byte) ([]byte, error) {
			texts = append(texts, string(x))
			return x, nil
		}); err != nil {
			return nil, err
		}
	}
	for _, t := range texts {
		for _, l := range localParts(t) {
			if strings.Trim(l, "xX") != "" {
				return nil, fmt.Errorf("unmasked e-mail survives: %q", l)
			}
		}
	}
	return b, nil
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: sanitize_cadastro_fixtures <dir>")
		os.Exit(2)
	}
	files, _ := filepath.Glob(filepath.Join(os.Args[1], "*.zip"))
	failed := false
	for _, f := range files {
		in, err := os.ReadFile(f)
		if err == nil {
			var out []byte
			if out, err = rewriteZip(in, sanitizeEntry); err == nil {
				if _, err = rewriteZip(out, verifyNoLocalParts); err == nil {
					err = os.WriteFile(f, out, 0o644)
				}
			}
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "FAIL %s: %v\n", f, err)
			failed = true
			continue
		}
		fmt.Println("ok  ", f)
	}
	if failed {
		os.Exit(1)
	}
}
