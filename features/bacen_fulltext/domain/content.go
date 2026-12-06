package domain

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// ErrMultipleContent means an endpoint returned more than one document.
var ErrMultipleContent = errors.New("conteudo has more than one document")

// Content is conteudo[0] of a full-text response. Raw keeps the exact bytes.
type Content struct {
	Raw        json.RawMessage
	ID         int64
	Tipo       string
	Titulo     string
	Texto      string
	Documentos string
	Versao     *float64
	Revogado   bool
	Cancelado  bool
}

type contentFields struct {
	ID         json.Number `json:"Id"`
	Tipo       string      `json:"Tipo"`
	Titulo     string      `json:"Titulo"`
	Texto      string      `json:"Texto"`
	Documentos *string     `json:"Documentos"`
	Versao     *float64    `json:"VersaoNormativo"`
	Revogado   *bool       `json:"Revogado"`
	Cancelado  *bool       `json:"Cancelado"`
}

// DecodeContent parses a full-text response body. It returns (nil, nil) for
// an empty conteudo: the wrong endpoint, or an unknown document (S10, S12).
func DecodeContent(body []byte) (*Content, error) {
	var env struct {
		Conteudo []json.RawMessage `json:"conteudo"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, fmt.Errorf("decode full-text response: %w", err)
	}
	switch len(env.Conteudo) {
	case 0:
		return nil, nil
	case 1:
	default:
		return nil, ErrMultipleContent
	}
	raw := env.Conteudo[0]
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var f contentFields
	if err := dec.Decode(&f); err != nil {
		return nil, fmt.Errorf("decode conteudo[0]: %w", err)
	}
	id, err := parseID(f.ID)
	if err != nil {
		return nil, err
	}
	c := &Content{
		Raw: append(json.RawMessage(nil), raw...), ID: id,
		Tipo: f.Tipo, Titulo: f.Titulo, Texto: f.Texto, Versao: f.Versao,
	}
	if f.Documentos != nil {
		c.Documentos = *f.Documentos
	}
	if f.Revogado != nil {
		c.Revogado = *f.Revogado
	}
	if f.Cancelado != nil {
		c.Cancelado = *f.Cancelado
	}
	return c, nil
}

func parseID(n json.Number) (int64, error) {
	if n == "" {
		return 0, errors.New("conteudo[0] has no Id")
	}
	if id, err := n.Int64(); err == nil {
		return id, nil
	}
	f, err := n.Float64()
	if err != nil || f != float64(int64(f)) {
		return 0, fmt.Errorf("conteudo[0] Id %q is not an integer", n)
	}
	return int64(f), nil
}

// MatchesItem reports whether the document belongs to the feed row (F3, S11).
func (c *Content) MatchesItem(itemKey string) bool {
	return strconv.FormatInt(c.ID, 10) == strings.TrimSpace(itemKey)
}

var (
	tagRe   = regexp.MustCompile(`<[^>]*>`)
	spaceRe = regexp.MustCompile(`\s+`)
)

// PlainText strips HTML tags, unescapes entities and collapses whitespace.
func PlainText(htmlText string) string {
	t := tagRe.ReplaceAllString(htmlText, " ")
	t = html.UnescapeString(t)
	t = strings.ReplaceAll(t, " ", " ")
	return strings.TrimSpace(spaceRe.ReplaceAllString(t, " "))
}

// HasText reports whether Texto carries at least minChars characters of text
// (spec F5: below that, the document only exists as PDF).
func (c *Content) HasText(minChars int) bool {
	return utf8.RuneCountInString(PlainText(c.Texto)) >= minChars
}

// Hash is sha256 of conteudo[0] as canonical JSON: keys sorted, no
// insignificant whitespace, numbers and strings kept as sent (spec §4.3).
func (c *Content) Hash() (string, error) {
	return CanonicalHash(c.Raw)
}

// CanonicalHash hashes any JSON value canonically.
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
	if err := enc.Encode(v); err != nil { // maps are encoded with sorted keys
		return "", fmt.Errorf("canonical hash: %w", err)
	}
	sum := sha256.Sum256(bytes.TrimRight(buf.Bytes(), "\n"))
	return hex.EncodeToString(sum[:]), nil
}

// BytesHash is the sha256 of raw bytes (PDF files).
func BytesHash(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
