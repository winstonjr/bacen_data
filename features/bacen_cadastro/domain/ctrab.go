package domain

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Crédito do Trabalhador page layouts and snapshot origins
// (spec cadastro_credito_trabalhador §4.2, §4.6).
const (
	CTrabLayoutV1 = "v1" // 2025 Wayback capture: one column of names, no CNPJ, no date
	CTrabLayoutV2 = "v2" // current table: CNPJ, name, date, channel, site

	OriginLive    = "live"
	OriginWayback = "wayback"

	FlagNameUnresolved = "name_unresolved" // v1 name matches no CNPJ raiz
	FlagNameAmbiguous  = "name_ambiguous"  // v1 name matches several CNPJ raízes

	// CTrabWaybackPrefix starts the cad_state period of a Wayback capture item.
	CTrabWaybackPrefix = "wb:"
)

// CTrabRow is one institution of the Crédito do Trabalhador page. Empty
// strings are omitted from the stored JSON.
type CTrabRow struct {
	CNPJ            string   `json:"cnpj,omitempty"`      // 14 digits (v2); digits as published when invalid
	CNPJRaiz        string   `json:"cnpj_raiz,omitempty"` // 8 digits; from the CNPJ (v2) or the name (v1)
	Nome            string   `json:"nome"`
	DataHabilitacao string   `json:"data_habilitacao,omitempty"` // yyyy-mm-dd
	DataRaw         string   `json:"data_raw,omitempty"`         // as published, kept when unparseable
	Canal           string   `json:"canal,omitempty"`
	Site            string   `json:"site,omitempty"`
	Flags           []string `json:"flags,omitempty"`
}

// CTrabPage is one parsed page (live or Wayback capture).
type CTrabPage struct {
	Layout      string
	PageUpdated string // "Última atualização", yyyy-mm-dd; empty when absent
	Rows        []CTrabRow
}

// Key is the row key in cad_snapshot_rows: the CNPJ for the current layout,
// "nome:<normalised name>" for the old one (T-D4).
func (r CTrabRow) Key(layout string) string {
	if layout == CTrabLayoutV1 {
		return "nome:" + NormalizeName(r.Nome)
	}
	return r.CNPJ
}

// HasFlag reports whether the row carries flag f.
func (r CTrabRow) HasFlag(f string) bool {
	for _, x := range r.Flags {
		if x == f {
			return true
		}
	}
	return false
}

// ctrabStored is the JSON kept in cad_snapshot_rows.raw_json: the row plus
// where it came from. Layout and origin stay out of the hash, so the same row
// read from a Wayback capture and from the live page is one version.
type ctrabStored struct {
	CTrabRow
	Layout string `json:"layout"`
	Origin string `json:"origin"`
}

// SnapshotRows converts a parsed page into cad_snapshot_rows rows. Two rows
// with the same key reject the page (spec §4.2).
func (p CTrabPage) SnapshotRows(origin string) ([]SnapshotRow, error) {
	out := make([]SnapshotRow, 0, len(p.Rows))
	seen := make(map[string]bool, len(p.Rows))
	for _, r := range p.Rows {
		key := r.Key(p.Layout)
		if key == "" || key == "nome:" {
			return nil, fmt.Errorf("crédito do trabalhador: row without key (%q)", r.Nome)
		}
		if seen[key] {
			return nil, fmt.Errorf("crédito do trabalhador: duplicate key %q", key)
		}
		seen[key] = true
		hashed, err := json.Marshal(r)
		if err != nil {
			return nil, err
		}
		h, err := CanonicalHash(hashed)
		if err != nil {
			return nil, err
		}
		raw, err := json.Marshal(ctrabStored{CTrabRow: r, Layout: p.Layout, Origin: origin})
		if err != nil {
			return nil, err
		}
		out = append(out, SnapshotRow{Key: key, CNPJRaiz: r.CNPJRaiz, Raw: raw, Hash: h})
	}
	return out, nil
}

// ValidCNPJ reports whether d is a 14-digit CNPJ with correct check digits.
func ValidCNPJ(d string) bool {
	if len(d) != 14 || !isDigits(d) || strings.Count(d, d[:1]) == 14 {
		return false
	}
	dv := func(n int) byte {
		weights := []int{6, 5, 4, 3, 2, 9, 8, 7, 6, 5, 4, 3, 2}[13-n:]
		sum := 0
		for i := 0; i < n; i++ {
			sum += int(d[i]-'0') * weights[i]
		}
		if r := sum % 11; r >= 2 {
			return byte('0' + 11 - r)
		}
		return '0'
	}
	return dv(12) == d[12] && dv(13) == d[13]
}

var (
	nameSuffixRe = regexp.MustCompile(`\b(S\.?\s?/?A\.?|SA|LTDA)\b`)
	nonAlnumRe   = regexp.MustCompile(`[^A-Z0-9]`)
)

// NormalizeName is the matching form of an institution name (F11): upper
// case, no accents, no "S.A."/"S/A"/"SA"/"LTDA", letters and digits only.
func NormalizeName(n string) string {
	var b strings.Builder
	for _, r := range norm.NFKD.String(strings.ToUpper(n)) {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		b.WriteRune(r)
	}
	s := nameSuffixRe.ReplaceAllString(b.String(), " ")
	return nonAlnumRe.ReplaceAllString(s, "")
}

// NameIndex maps a normalised name to the distinct CNPJ raízes listed under it.
type NameIndex map[string][]string

// BuildNameIndex indexes (cnpj_raiz, nome) pairs, e.g. from cad_nome_historico.
func BuildNameIndex(pairs [][2]string) NameIndex {
	idx := NameIndex{}
	for _, p := range pairs {
		k := NormalizeName(p[1])
		if k == "" || p[0] == "" {
			continue
		}
		dup := false
		for _, r := range idx[k] {
			if r == p[0] {
				dup = true
				break
			}
		}
		if !dup {
			idx[k] = append(idx[k], p[0])
		}
	}
	for k := range idx {
		sort.Strings(idx[k])
	}
	return idx
}

// ResolveNames fills CNPJRaiz of old-layout rows from the name index (§4.4):
// exactly one root → set; none or several → flagged and left empty. It
// returns how many rows stayed without a root.
func ResolveNames(rows []CTrabRow, idx NameIndex) (unresolved int) {
	for i := range rows {
		if rows[i].CNPJRaiz != "" {
			continue
		}
		switch m := idx[NormalizeName(rows[i].Nome)]; len(m) {
		case 1:
			rows[i].CNPJRaiz = m[0]
		case 0:
			rows[i].Flags = append(rows[i].Flags, FlagNameUnresolved)
			unresolved++
		default:
			rows[i].Flags = append(rows[i].Flags, FlagNameAmbiguous)
			unresolved++
		}
	}
	return unresolved
}
