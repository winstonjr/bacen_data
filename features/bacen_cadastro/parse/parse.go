package parse

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"bacen/features/bacen_cadastro/domain"
)

// Version is the parser version stored with every parsed file. Bump it when a
// change would parse stored files differently, so parse_error files are
// re-parsed from the kept ZIP (K16). It seeds the parser_version setting.
const Version = 1

// ErrNoHeader means no sheet had a header row of the expected layout.
var ErrNoHeader = errors.New("no header row found")

// Meta is what a parse learns about the file besides its rows.
type Meta struct {
	Entry        string // spreadsheet name inside the ZIP
	Posicao      string // YYYY-MM-DD from "Posição: dd.mm.yyyy"; "" when absent
	ExtraEntries int    // ignored ZIP entries (warning zip_extra_entries)
	CNPJInvalid  int    // rows flagged cnpj_invalid (warning cnpj_invalid)
	NoCNPJ       int    // rows flagged no_cnpj (expected for foreign participants; no warning)
}

// Sedes parses a sedes ZIP (bancos, sociedades, cooperativas, consórcios).
func Sedes(zipBytes []byte) ([]domain.Sede, Meta, error) {
	var out []domain.Sede
	meta, err := parseZip(zipBytes, domain.LayoutSedes, func(sheet, posicao string, rowNo int, v values) {
		s := domain.Sede{
			Sheet: sheet, Posicao: posicao, RowNo: rowNo,
			Nome: v.get(domain.ColNome), Segmento: v.get(domain.ColSegmento),
			Endereco: v.get(domain.ColEndereco), Complemento: v.get(domain.ColComplemento),
			Bairro: v.get(domain.ColBairro), CEP: cep(v.get(domain.ColCEP)),
			Municipio: v.get(domain.ColMunicipio), UF: v.get(domain.ColUF),
			DDD: v.get(domain.ColDDD), Telefone: v.get(domain.ColTelefone),
			Email: v.get(domain.ColEmail), Site: v.get(domain.ColSite),
			MunicipioIBGE:     v.get(domain.ColMunicipioIBGE),
			CarteiraComercial: v.get(domain.ColCarteiraComercial),
			CodCompensacao:    v.get(domain.ColCodCompensacao),
			TipoCooperativa:   v.get(domain.ColTipoCooperativa),
			Classe:            v.get(domain.ColClasse), CriterioAssociacao: v.get(domain.ColCriterioAssociacao),
			CategoriaCoop: v.get(domain.ColCategoriaCoop), Filiacao: v.get(domain.ColFiliacao),
			Extra: v.extra,
		}
		s.CNPJRaiz, s.Flags = v.raiz, v.flags
		out = append(out, s)
	})
	return out, meta, err
}

// Conglomerados parses a conglomerados ZIP. The listing period decides
// tipo_conglomerado: financeiro before 202301, prudencial from then on (K13).
func Conglomerados(zipBytes []byte, period string) ([]domain.Conglomerado, Meta, error) {
	tipo := domain.ConglomeradoType(period)
	var out []domain.Conglomerado
	meta, err := parseZip(zipBytes, domain.LayoutConglomerados, func(sheet, posicao string, rowNo int, v values) {
		c := domain.Conglomerado{
			Sheet: sheet, Posicao: posicao, RowNo: rowNo, TipoConglomerado: tipo,
			Conglomerado: v.get(domain.ColConglomerado), Classe: v.get(domain.ColClasse),
			Participante: v.get(domain.ColParticipante), TipoParticipacao: v.get(domain.ColTipoParticipacao),
			UF: v.get(domain.ColUF), Extra: v.extra,
		}
		c.CNPJRaiz, c.Flags = v.raiz, v.flags
		if raw := v.get(domain.ColDataInicio); raw != "" {
			d, ok := ParseDate(raw)
			if !ok {
				c.Flags = append(c.Flags, domain.FlagDateInvalid)
			}
			c.DataInicio = d
		}
		out = append(out, c)
	})
	return out, meta, err
}

// values is one data row mapped through the header.
type values struct {
	cols  map[string]string
	extra map[string]string
	raiz  string
	flags []string
}

func (v values) get(col string) string { return v.cols[col] }

// nameCol is the column that, with CNPJ, tells a data row from a footer.
var nameCol = map[domain.Layout]string{
	domain.LayoutSedes:         domain.ColNome,
	domain.LayoutConglomerados: domain.ColParticipante,
}

func parseZip(zipBytes []byte, layout domain.Layout, emit func(sheet, posicao string, rowNo int, v values)) (Meta, error) {
	wb, err := ReadZip(zipBytes)
	if err != nil {
		return Meta{}, err
	}
	meta := Meta{Entry: wb.Entry, ExtraEntries: wb.ExtraEntries}
	// Posição is a file property; sheets without one (the stray SCM sheet) share it.
	for _, s := range wb.Sheets {
		if meta.Posicao = findPosicao(s.Rows); meta.Posicao != "" {
			break
		}
	}
	headers := 0
	for _, s := range wb.Sheets {
		hdr, cols, err := sheetHeader(s.Rows, layout)
		if err != nil {
			return meta, fmt.Errorf("sheet %s: %w", s.Name, err)
		}
		if hdr < 0 {
			continue
		}
		headers++
		for i := hdr + 1; i < len(s.Rows); i++ {
			v, ok := mapRow(s.Rows[i], cols, nameCol[layout])
			if !ok {
				continue
			}
			for _, f := range v.flags {
				switch f {
				case domain.FlagCNPJInvalid:
					meta.CNPJInvalid++
				case domain.FlagNoCNPJ:
					meta.NoCNPJ++
				}
			}
			emit(s.Name, meta.Posicao, i+1, v)
		}
	}
	if headers == 0 {
		return meta, fmt.Errorf("%w (%s layout) in %s", ErrNoHeader, layout, wb.Entry)
	}
	return meta, nil
}

// sheetHeader returns the index of the first header row of the given layout
// and its columns, or -1 when the sheet has none (empty Plan2/Plan3 sheets).
func sheetHeader(rows [][]string, layout domain.Layout) (int, []domain.Column, error) {
	for i, r := range rows {
		got, ok := domain.DetectHeader(r)
		if !ok || got != layout {
			continue
		}
		cols, err := domain.MapHeader(layout, r)
		return i, cols, err
	}
	return -1, nil, nil
}

// mapRow maps a data row. It returns false for rows with neither a usable CNPJ
// nor a name: blank lines and the "FONTE: …" footer.
func mapRow(row []string, cols []domain.Column, name string) (values, bool) {
	v := values{cols: map[string]string{}}
	for _, c := range cols {
		if c.Index >= len(row) {
			continue
		}
		val := clean(row[c.Index])
		if val == "" {
			continue
		}
		if c.Name == "" {
			if v.extra == nil {
				v.extra = map[string]string{}
			}
			v.extra[c.Raw] = val
			continue
		}
		v.cols[c.Name] = val
	}
	cell := v.cols[domain.ColCNPJ]
	raiz, ok := domain.NormalizeRaiz(cell)
	switch {
	case !ok && v.cols[name] == "":
		return values{}, false
	case cell == "":
		v.flags = []string{domain.FlagNoCNPJ}
	case !ok:
		raiz = cell
		v.flags = []string{domain.FlagCNPJInvalid}
	}
	v.raiz = raiz
	return v, true
}

// clean trims a cell and collapses inner runs of whitespace (cells are padded
// to fixed widths, and some carry NBSP).
func clean(s string) string {
	s = strings.ReplaceAll(s, " ", " ")
	return strings.Join(strings.Fields(s), " ")
}

var posicaoRe = regexp.MustCompile(`(?i)posi[çc][ãa]o\s*:?\s*(\d{1,2})\s*[./,-]\s*(\d{1,2})\s*[./,-]\s*(\d{4})`)

// findPosicao reads "Posição: 30.10.2026" (also "03.9.2007" and, in
// 202603CONGLOMERADO, "31,03,2026") from the first rows of a sheet.
func findPosicao(rows [][]string) string {
	for i, r := range rows {
		if i >= 20 {
			break
		}
		for _, c := range r {
			if m := posicaoRe.FindStringSubmatch(c); m != nil {
				if d, ok := ymd(m[3], m[2], m[1]); ok {
					return d
				}
			}
		}
	}
	return ""
}

// excelEpoch is day 0 of the 1900 date system as Excel counts it (the fake
// 1900-02-29 is absorbed by starting on 1899-12-30).
var excelEpoch = time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)

var (
	dmyRe  = regexp.MustCompile(`^(\d{1,2})[./-](\d{1,2})[./-](\d{4})$`)
	dmy2Re = regexp.MustCompile(`^(\d{1,2})[./-](\d{1,2})[./-](\d{2})$`)
	isoRe  = regexp.MustCompile(`^(\d{4})-(\d{2})-(\d{2})(?:[T ].*)?$`)
)

// ParseDate turns an Excel serial ("32295"), "dd/mm/yyyy", "dd.mm.yyyy",
// "dd/mm/yy" or "yyyy-mm-dd" into YYYY-MM-DD. Two-digit years (eight
// conglomerados files of 2019–2020) are 20yy up to 30 and 19yy above. On
// failure it returns the input and false.
func ParseDate(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if n, err := strconv.ParseFloat(s, 64); err == nil {
		if n < 1 || n > 2958465 { // 9999-12-31
			return s, false
		}
		return excelEpoch.AddDate(0, 0, int(n)).Format("2006-01-02"), true
	}
	if m := dmyRe.FindStringSubmatch(s); m != nil {
		if d, ok := ymd(m[3], m[2], m[1]); ok {
			return d, true
		}
	}
	if m := dmy2Re.FindStringSubmatch(s); m != nil {
		century := "20"
		if m[3] > "30" {
			century = "19"
		}
		if d, ok := ymd(century+m[3], m[2], m[1]); ok {
			return d, true
		}
	}
	if m := isoRe.FindStringSubmatch(s); m != nil {
		if d, ok := ymd(m[1], m[2], m[3]); ok {
			return d, true
		}
	}
	return s, false
}

func ymd(y, m, d string) (string, bool) {
	t, err := time.Parse("2006-1-2", y+"-"+m+"-"+d)
	if err != nil {
		return "", false
	}
	return t.Format("2006-01-02"), true
}

// cep keeps a CEP's digits and restores the leading zero numeric cells lose
// ("6029900" → "06029900", "06029-900" → "06029900"). Anything else is kept.
func cep(s string) string {
	d := strings.NewReplacer("-", "", ".", "", " ", "").Replace(s)
	if len(d) < 7 || len(d) > 8 {
		return s
	}
	for _, r := range d {
		if r < '0' || r > '9' {
			return s
		}
	}
	return strings.Repeat("0", 8-len(d)) + d
}
