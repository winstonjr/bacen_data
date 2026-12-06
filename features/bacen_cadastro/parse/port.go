package parse

import (
	"bacen/features/bacen_cadastro/domain"
	"bacen/features/bacen_cadastro/port/output"
)

// Parser implements output.Parser over the package functions.
type Parser struct{}

var (
	_ output.Parser      = Parser{}
	_ output.CTrabParser = Parser{}
)

// CTrab implements output.CTrabParser.
func (Parser) CTrab(page []byte, origin string) (domain.CTrabPage, error) { return CTrab(page, origin) }

// Version implements output.Parser.
func (Parser) Version() int { return Version }

// Sedes implements output.Parser.
func (Parser) Sedes(zip []byte) ([]domain.Sede, output.ParseMeta, error) {
	rows, m, err := Sedes(zip)
	return rows, portMeta(m), err
}

// Conglomerados implements output.Parser.
func (Parser) Conglomerados(zip []byte, period string) ([]domain.Conglomerado, output.ParseMeta, error) {
	rows, m, err := Conglomerados(zip, period)
	return rows, portMeta(m), err
}

func portMeta(m Meta) output.ParseMeta {
	return output.ParseMeta{Entry: m.Entry, ExtraEntries: m.ExtraEntries, CNPJInvalid: m.CNPJInvalid}
}
