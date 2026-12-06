package domain

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
)

// Row flags.
const (
	FlagCNPJInvalid = "cnpj_invalid" // CNPJ cell is not an 8-digit raiz; row kept
	FlagNoCNPJ      = "no_cnpj"      // empty CNPJ: foreign conglomerado participants (funds, offshore entities)
	FlagDateInvalid = "date_invalid" // data_inicio could not be read; raw text kept
)

// Sede is one parsed row of a sedes spreadsheet (cad_unicad_sedes). Empty
// strings are stored as NULL.
type Sede struct {
	Sheet, Posicao                                      string
	RowNo                                               int
	CNPJRaiz, Nome, Segmento                            string
	Endereco, Complemento, Bairro, CEP, Municipio, UF   string
	DDD, Telefone, Email, Site, MunicipioIBGE           string
	CarteiraComercial, CodCompensacao, TipoCooperativa  string
	Classe, CriterioAssociacao, CategoriaCoop, Filiacao string
	Flags                                               []string
	Extra                                               map[string]string // unknown columns, by raw header
}

// Conglomerado is one parsed row of a conglomerados spreadsheet (cad_unicad_conglomerados).
type Conglomerado struct {
	Sheet, Posicao                           string
	RowNo                                    int
	TipoConglomerado, Conglomerado, Classe   string
	CNPJRaiz, Participante, TipoParticipacao string
	DataInicio, UF                           string
	Flags                                    []string
	Extra                                    map[string]string
}

// IFDataRow is one IfDataCadastro entry (C2). Raw keeps the entry as received.
type IFDataRow struct {
	CodInst                   string `json:"CodInst"`
	Data                      string `json:"Data"`
	NomeInstituicao           string `json:"NomeInstituicao"`
	DataInicioAtividade       *int   `json:"DataInicioAtividade"`
	Tcb                       string `json:"Tcb"`
	Td                        string `json:"Td"`
	Tc                        *int   `json:"Tc"`
	SegmentoTb                string `json:"SegmentoTb"`
	Atividade                 string `json:"Atividade"`
	Uf                        string `json:"Uf"`
	Municipio                 string `json:"Municipio"`
	Sr                        string `json:"Sr"`
	CodConglomeradoFinanceiro string `json:"CodConglomeradoFinanceiro"`
	CodConglomeradoPrudencial string `json:"CodConglomeradoPrudencial"`
	CnpjInstituicaoLider      string `json:"CnpjInstituicaoLider"`
	Situacao                  string `json:"Situacao"`

	Raw  json.RawMessage `json:"-"`
	Hash string          `json:"-"`
}

// DecodeIFData decodes an OData response ({"value":[…]}) into rows with their
// canonical hash. An empty value is valid: the quarter is not published (K18).
func DecodeIFData(body []byte) ([]IFDataRow, error) {
	var env struct {
		Value []json.RawMessage `json:"value"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, fmt.Errorf("decode IF.data: %w", err)
	}
	if env.Value == nil {
		return nil, fmt.Errorf("decode IF.data: no value array")
	}
	rows := make([]IFDataRow, 0, len(env.Value))
	for _, raw := range env.Value {
		var r IFDataRow
		if err := json.Unmarshal(raw, &r); err != nil {
			return nil, fmt.Errorf("decode IF.data row: %w", err)
		}
		if r.CodInst = strings.TrimSpace(r.CodInst); r.CodInst == "" {
			return nil, fmt.Errorf("decode IF.data row without CodInst")
		}
		h, err := CanonicalHash(raw)
		if err != nil {
			return nil, err
		}
		r.Raw, r.Hash = raw, h
		rows = append(rows, r)
	}
	return rows, nil
}

// CNPJRaiz is the row key: CodInst normalised to 8 digits.
func (r IFDataRow) CNPJRaiz() string {
	if raiz, ok := NormalizeRaiz(r.CodInst); ok {
		return raiz
	}
	return r.CodInst
}

// SnapshotRow is one row of an Olinda snapshot source (cad_snapshot_rows).
type SnapshotRow struct {
	Key      string
	CNPJRaiz string
	Raw      json.RawMessage
	Hash     string
}

// snapshotKeys lists, per snapshot source, the fields forming the row key, how
// many leading ones are required, and the field holding the institution's CNPJ
// raiz (spec §4.5). DOMINIO is empty for "Sem domínio verificado" rows (~1,070
// of 1,875); CNPJ alone is unique among them.
var snapshotKeys = map[string]struct {
	key      []string
	required int
	cnpj     string
}{
	SourceBaaS:     {[]string{"CnpjInstituicaoFinanceira", "CnpjTomadorDeServicos", "DataInicioVinculo"}, 3, "CnpjInstituicaoFinanceira"},
	SourceDominios: {[]string{"CNPJ", "DOMINIO"}, 1, "CNPJ"},
}

// DecodeSnapshot decodes an OData snapshot response into keyed rows. Rows with
// an empty required key field, or two rows with the same key, are rejected so a
// format change cannot collapse keys.
func DecodeSnapshot(source string, body []byte) ([]SnapshotRow, error) {
	spec, ok := snapshotKeys[source]
	if !ok {
		return nil, fmt.Errorf("unknown snapshot source %q", source)
	}
	var env struct {
		Value []json.RawMessage `json:"value"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, fmt.Errorf("decode %s: %w", source, err)
	}
	if env.Value == nil {
		return nil, fmt.Errorf("decode %s: no value array", source)
	}
	rows := make([]SnapshotRow, 0, len(env.Value))
	seen := make(map[string]bool, len(env.Value))
	for _, raw := range env.Value {
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			return nil, fmt.Errorf("decode %s row: %w", source, err)
		}
		parts := make([]string, len(spec.key))
		for i, k := range spec.key {
			v, _ := m[k].(string)
			if parts[i] = strings.TrimSpace(v); parts[i] == "" && i < spec.required {
				return nil, fmt.Errorf("decode %s row: empty key field %s", source, k)
			}
		}
		h, err := CanonicalHash(raw)
		if err != nil {
			return nil, err
		}
		cnpj, _ := m[spec.cnpj].(string)
		raiz, ok := NormalizeRaiz(cnpj)
		if !ok {
			raiz = strings.TrimSpace(cnpj)
		}
		key := strings.Join(parts, "|")
		if seen[key] {
			return nil, fmt.Errorf("decode %s: duplicate key %q", source, key)
		}
		seen[key] = true
		rows = append(rows, SnapshotRow{Key: key, CNPJRaiz: raiz, Raw: raw, Hash: h})
	}
	return rows, nil
}

// CanonicalHash is the sha256 of a JSON value re-encoded with sorted keys and
// no HTML escaping, so key order and whitespace never create a new version.
func CanonicalHash(raw []byte) (string, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return "", fmt.Errorf("canonical hash: %w", err)
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return "", fmt.Errorf("canonical hash: %w", err)
	}
	return BytesHash(bytes.TrimRight(buf.Bytes(), "\n")), nil
}

// BytesHash is the hex sha256 of raw bytes (ZIP files).
func BytesHash(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
