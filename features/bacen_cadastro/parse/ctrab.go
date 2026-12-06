package parse

import (
	"bytes"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"bacen/features/bacen_cadastro/domain"
)

// CTrabVersion is the version of the Crédito do Trabalhador parser. Raise it
// when a change should re-parse stored pages.
const CTrabVersion = 1

// ctrabHeaders are the exact headers of the current layout (F2).
var ctrabHeaders = []string{"CNPJ", "Instituição solicitante", "Data da habilitação",
	"Canal de atendimento dos trabalhadores", "Site da instituição"}

var (
	updatedRe = regexp.MustCompile(`Última atualização:?\s*(\d{1,2})º?\s+de\s+(\p{L}+)\s+de\s+(\d{4})`)
	months    = map[string]int{"janeiro": 1, "fevereiro": 2, "março": 3, "marco": 3, "abril": 4, "maio": 5, "junho": 6,
		"julho": 7, "agosto": 8, "setembro": 9, "outubro": 10, "novembro": 11, "dezembro": 12}
)

// CTrab parses a Crédito do Trabalhador page (spec cadastro_credito_trabalhador
// §4.2). The current layout is found by its exact headers; the old one-column
// layout is accepted only from Wayback captures (T14). Any other page is an
// error and nothing is stored from it (T2).
func CTrab(page []byte, origin string) (domain.CTrabPage, error) {
	doc, err := html.Parse(bytes.NewReader(page))
	if err != nil {
		return domain.CTrabPage{}, fmt.Errorf("parse html: %w", err)
	}
	tables := findTables(doc)
	out := domain.CTrabPage{PageUpdated: pageUpdated(text(doc))}
	for _, t := range tables {
		if equalStrings(t.headers, ctrabHeaders) {
			out.Layout = domain.CTrabLayoutV2
			out.Rows, err = ctrabV2(t.rows)
			return out, err
		}
	}
	if origin == domain.OriginWayback {
		for _, t := range tables {
			if len(t.headers) == 0 && len(t.rows) > 0 && oneColumn(t.rows) {
				out.Layout = domain.CTrabLayoutV1
				for _, r := range t.rows {
					if r[0] != "" {
						out.Rows = append(out.Rows, domain.CTrabRow{Nome: r[0]})
					}
				}
				return out, nil
			}
		}
	}
	if len(tables) == 0 {
		return domain.CTrabPage{}, fmt.Errorf("unexpected header: no table")
	}
	return domain.CTrabPage{}, fmt.Errorf("unexpected header: %q", tables[0].headers)
}

func ctrabV2(rows [][]string) ([]domain.CTrabRow, error) {
	var out []domain.CTrabRow
	seen := map[string]bool{}
	for i, c := range rows {
		if strings.Join(c, "") == "" {
			continue // spacer row
		}
		if len(c) != len(ctrabHeaders) {
			return nil, fmt.Errorf("row %d: %d cells, want %d", i+1, len(c), len(ctrabHeaders))
		}
		r := domain.CTrabRow{Nome: c[1], Canal: c[3], Site: c[4]}
		digits := strings.Map(func(x rune) rune {
			if strings.ContainsRune("./- ", x) {
				return -1
			}
			return x
		}, c[0])
		switch {
		case domain.ValidCNPJ(digits):
			r.CNPJ, r.CNPJRaiz = digits, digits[:8]
		case digits == "":
			r.CNPJ = "sem_cnpj:" + domain.NormalizeName(c[1])
			r.Flags = append(r.Flags, domain.FlagCNPJInvalid)
		default:
			r.CNPJ = digits
			r.Flags = append(r.Flags, domain.FlagCNPJInvalid)
		}
		if seen[r.CNPJ] {
			return nil, fmt.Errorf("duplicate CNPJ %s", c[0])
		}
		seen[r.CNPJ] = true
		if d, err := time.Parse("02/01/2006", c[2]); err == nil {
			r.DataHabilitacao = d.Format("2006-01-02")
		} else {
			r.DataRaw = c[2]
			r.Flags = append(r.Flags, domain.FlagDateInvalid)
		}
		out = append(out, r)
	}
	return out, nil
}

// pageUpdated reads "Última atualização: 1 de dezembro de 2026" from the page
// text. The <time datetime> next to it is not used: on the 2026-11 capture it
// swaps day and month ("2026-12-11" for 12 de novembro).
func pageUpdated(s string) string {
	m := updatedRe.FindStringSubmatch(s)
	if m == nil {
		return ""
	}
	mon, ok := months[strings.ToLower(m[2])]
	day, _ := strconv.Atoi(m[1])
	if !ok || day < 1 || day > 31 {
		return ""
	}
	return fmt.Sprintf("%s-%02d-%02d", m[3], mon, day)
}

type table struct {
	headers []string
	rows    [][]string // <td> cells of rows that have any
}

func findTables(n *html.Node) []table {
	var out []table
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.DataAtom == atom.Table {
			out = append(out, readTable(n))
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return out
}

// readTable collects the header cells and the data rows of one table,
// ignoring nested tables.
func readTable(t *html.Node) table {
	var tb table
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != html.ElementNode || c.DataAtom == atom.Table {
				continue
			}
			if c.DataAtom != atom.Tr {
				walk(c)
				continue
			}
			var cells []string
			for td := c.FirstChild; td != nil; td = td.NextSibling {
				if td.Type != html.ElementNode {
					continue
				}
				switch td.DataAtom {
				case atom.Th:
					tb.headers = append(tb.headers, text(td))
				case atom.Td:
					cells = append(cells, text(td))
				}
			}
			if len(cells) > 0 {
				tb.rows = append(tb.rows, cells)
			}
		}
	}
	walk(t)
	return tb
}

// text is the visible text of a node, whitespace collapsed; <br> and block
// boundaries become spaces. Scripts and styles are skipped.
func text(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		switch {
		case n.Type == html.TextNode:
			b.WriteString(n.Data)
		case n.Type == html.ElementNode && (n.DataAtom == atom.Script || n.DataAtom == atom.Style):
			return
		case n.Type == html.ElementNode:
			b.WriteByte(' ')
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return strings.Join(strings.Fields(b.String()), " ")
}

func oneColumn(rows [][]string) bool {
	for _, r := range rows {
		if len(r) != 1 {
			return false
		}
	}
	return true
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
