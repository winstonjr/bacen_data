// Package olinda reads the IF.data cadastro quarters and the
// Instituicoes_em_funcionamento snapshots from olinda.bcb.gov.br (spec C1, C10).
package olinda

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"bacen/features/bacen_cadastro/domain"
	"bacen/features/bacen_cadastro/port/output"
)

// Base is the production Olinda service root.
const Base = "https://olinda.bcb.gov.br/olinda/servico"

// snapshotPaths maps each snapshot source to its OData entity set.
var snapshotPaths = map[string]string{
	domain.SourceBaaS:     "/Instituicoes_em_funcionamento/versao/v1/odata/TomadoresDeServicosBaas()",
	domain.SourceDominios: "/Instituicoes_em_funcionamento/versao/v1/odata/DominiosVerificados",
}

// Client implements output.IFDataFetcher and output.SnapshotFetcher.
type Client struct {
	http output.Getter
	base string
}

var (
	_ output.IFDataFetcher   = (*Client)(nil)
	_ output.SnapshotFetcher = (*Client)(nil)
)

// New returns a client on the production service.
func New(g output.Getter) *Client { return NewWithBase(g, Base) }

// NewWithBase is for tests.
func NewWithBase(g output.Getter, base string) *Client {
	return &Client{http: g, base: strings.TrimRight(base, "/")}
}

// QuarterURL builds the IfDataCadastro request of one quarter.
func (c *Client) QuarterURL(period string) (string, error) {
	if !domain.IsQuarter(period) {
		return "", fmt.Errorf("olinda: %q is not a quarter (YYYYMM, month 03/06/09/12)", period)
	}
	return c.base + "/IFDATA/versao/v1/odata/IfDataCadastro(AnoMes=" + period + ")?" + format(), nil
}

// SnapshotURL builds the request of a snapshot source.
func (c *Client) SnapshotURL(source string) (string, error) {
	p, ok := snapshotPaths[source]
	if !ok {
		return "", fmt.Errorf("olinda: unknown snapshot source %q", source)
	}
	return c.base + p + "?" + format(), nil
}

func format() string { return url.Values{"$format": {"json"}}.Encode() }

// Quarter implements output.IFDataFetcher. An empty value is a valid answer:
// the quarter is not published yet (K18).
func (c *Client) Quarter(ctx context.Context, period string) ([]domain.IFDataRow, error) {
	u, err := c.QuarterURL(period)
	if err != nil {
		return nil, err
	}
	body, status, err := c.http.Get(ctx, u, "application/json")
	if err != nil {
		return nil, &output.FetchError{URL: u, Status: status, Err: err}
	}
	rows, err := domain.DecodeIFData(body)
	if err != nil {
		return nil, &output.FetchError{URL: u, Status: status, Err: err}
	}
	for _, r := range rows {
		if r.Data != "" && r.Data != period {
			return nil, &output.FetchError{URL: u, Status: status,
				Err: fmt.Errorf("row %s belongs to %s, not %s", r.CodInst, r.Data, period)}
		}
	}
	return rows, nil
}

// Snapshot implements output.SnapshotFetcher.
func (c *Client) Snapshot(ctx context.Context, source string) ([]domain.SnapshotRow, error) {
	u, err := c.SnapshotURL(source)
	if err != nil {
		return nil, err
	}
	body, status, err := c.http.Get(ctx, u, "application/json")
	if err != nil {
		return nil, &output.FetchError{URL: u, Status: status, Err: err}
	}
	rows, err := domain.DecodeSnapshot(source, body)
	if err != nil {
		return nil, &output.FetchError{URL: u, Status: status, Err: err}
	}
	return rows, nil
}
