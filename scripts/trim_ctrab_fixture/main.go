// Command trim_ctrab_fixture turns a captured Crédito do Trabalhador page into a
// small, public-safe test fixture: it drops <script>/<style> blocks, keeps only
// the table rows that match the filter (header rows always stay), masks every
// e-mail local part (length-preserving) and fails if an unmasked one survives.
//
// Usage:
//
//	go run ./scripts/trim_ctrab_fixture -in page.html -out x.html -keep "54.647.259/0001-58,BANCO MASTER"
//	go run ./scripts/trim_ctrab_fixture -in raw.gz -out x.html.gz -gzip -keep ...
//
// -keep is a comma-separated list of substrings; a row is kept when its text
// contains any of them (case-insensitive). The input may be gzip-compressed.
package main

import (
	"bytes"
	"compress/gzip"
	"flag"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
)

var (
	scriptRe = regexp.MustCompile(`(?is)<(script|style|noscript)\b.*?</(script|style|noscript)>`)
	tableRe  = regexp.MustCompile(`(?is)<table\b.*?</table>`)
	rowRe    = regexp.MustCompile(`(?is)<tr\b.*?</tr>`)
	tagRe    = regexp.MustCompile(`(?s)<[^>]+>`)
	emailRe  = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)+`)
)

func main() {
	in := flag.String("in", "", "captured page (plain or gzip)")
	out := flag.String("out", "", "fixture to write")
	keep := flag.String("keep", "", "comma-separated substrings selecting rows")
	gz := flag.Bool("gzip", false, "write the fixture gzip-compressed")
	flag.Parse()
	if err := run(*in, *out, *keep, *gz); err != nil {
		fmt.Fprintln(os.Stderr, "trim_ctrab_fixture:", err)
		os.Exit(1)
	}
}

func run(in, out, keep string, gz bool) error {
	raw, err := os.ReadFile(in)
	if err != nil {
		return err
	}
	if bytes.HasPrefix(raw, []byte{0x1f, 0x8b}) {
		r, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			return err
		}
		if raw, err = io.ReadAll(r); err != nil {
			return err
		}
	}
	var needles []string
	for _, k := range strings.Split(keep, ",") {
		if k = strings.TrimSpace(k); k != "" {
			needles = append(needles, strings.ToUpper(k))
		}
	}
	page := scriptRe.ReplaceAllString(string(raw), "")
	loc := tableRe.FindStringIndex(page)
	if loc == nil {
		return fmt.Errorf("%s: no table", in)
	}
	kept := 0
	table := rowRe.ReplaceAllStringFunc(page[loc[0]:loc[1]], func(tr string) string {
		if strings.Contains(strings.ToLower(tr), "<th") {
			return tr
		}
		text := strings.ToUpper(tagRe.ReplaceAllString(tr, " "))
		for _, n := range needles {
			if strings.Contains(text, n) {
				kept++
				return tr
			}
		}
		return ""
	})
	page = page[:loc[0]] + table + page[loc[1]:]
	page = emailRe.ReplaceAllStringFunc(page, func(e string) string {
		at := strings.IndexByte(e, '@')
		return strings.Repeat("x", at) + e[at:]
	})
	for _, e := range emailRe.FindAllString(page, -1) {
		if strings.Trim(e[:strings.IndexByte(e, '@')], "x") != "" {
			return fmt.Errorf("unmasked e-mail survived: %s", e)
		}
	}
	if kept == 0 {
		return fmt.Errorf("%s: no row matched", in)
	}
	var buf bytes.Buffer
	if gz {
		w := gzip.NewWriter(&buf)
		if _, err := w.Write([]byte(page)); err != nil {
			return err
		}
		if err := w.Close(); err != nil {
			return err
		}
	} else {
		buf.WriteString(page)
	}
	fmt.Printf("%s: %d rows, %d bytes\n", out, kept, buf.Len())
	return os.WriteFile(out, buf.Bytes(), 0o644)
}
