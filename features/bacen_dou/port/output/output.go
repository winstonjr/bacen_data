// Package output declares what bacen_dou needs from the outside world: the DOU
// search portal, a PDF text extractor and persistence. store/ and
// adapter/output/ implement it; cmd/web wires them.
package output

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"bacen/features/bacen_dou/domain"
)

// HTTPDoer sends one request through the shared rate-limited client
// (bcbhttp.Client.Do), returning status, headers and body.
type HTTPDoer interface {
	Do(ctx context.Context, req *http.Request) (int, http.Header, []byte, error)
}

// ErrBlocked means the portal's firewall rejected the request (edge HTTP 400
// or a "Request Rejected" page): the tick stops and the item backs off (D12).
var ErrBlocked = errors.New("rejected by the portal's firewall")

// FetchError is a failed exchange with the portal.
type FetchError struct {
	URL    string
	Status int
	Err    error
}

func (e *FetchError) Error() string {
	if e.Status != 0 {
		return fmt.Sprintf("%s: HTTP %d: %v", e.URL, e.Status, e.Err)
	}
	return fmt.Sprintf("%s: %v", e.URL, e.Err)
}

func (e *FetchError) Unwrap() error { return e.Err }

// SearchHit is one result: a page of an edition.
type SearchHit struct {
	Data   time.Time // publication date (BRT)
	Jornal string
	Pagina int
	Title  string
}

// SearchPage is one page of search results (10 hits).
type SearchPage struct {
	Total int
	Hits  []SearchHit
}

// Portal is the DOU search portal (spec F1, F2).
type Portal interface {
	// SetGap sets the minimum time between two requests (gap_seconds).
	SetGap(d time.Duration)
	// Search runs one search restricted to Seção 3; page starts at 1.
	Search(ctx context.Context, term string, r domain.SearchRange, page int) (SearchPage, error)
	// Page downloads one page of an edition as PDF.
	Page(ctx context.Context, k domain.PageKey) ([]byte, error)
}

// TextExtractor turns a PDF into text.
type TextExtractor interface {
	Text(pdf []byte) (string, error)
}

// Clock abstracts time for tests.
type Clock interface{ Now() time.Time }

// SettingsRepo stores dou_settings.
type SettingsRepo interface {
	SeedSettings(ctx context.Context, kv map[string]string, now time.Time) (int, error)
	LoadSettings(ctx context.Context) (map[string]string, error)
}

// MonthRepo stores months and their candidate pages.
type MonthRepo interface {
	MonthStates(ctx context.Context) (map[string]domain.MonthState, error)
	// SaveSearch records a finished month search and its candidates (new ones
	// pending, known ones kept). The month becomes partial, or done when no
	// candidate is pending.
	SaveSearch(ctx context.Context, month string, hits []domain.Candidate, now time.Time) error
	// AddCandidates records candidates found by the daily check.
	AddCandidates(ctx context.Context, hits []domain.Candidate, now time.Time) (int, error)
	FailSearch(ctx context.Context, month, msg string, now time.Time, maxHours int) error
	// DueCandidates returns pending candidates and failed ones whose backoff
	// elapsed, oldest month and page first.
	DueCandidates(ctx context.Context, limit int, now time.Time) ([]domain.Candidate, error)
	FailCandidate(ctx context.Context, k domain.PageKey, msg string, httpStatus int, now time.Time, maxHours int) error
}

// PageSave is one fetched page (and its continuation) to store.
type PageSave struct {
	Key           domain.PageKey
	Edicao        string
	PDF           []byte
	SHA256        string
	Text          string
	Block         domain.Block // parsed; decisions belong to this page
	ParserVersion int
	RunID         string
	Now           time.Time
}

// PageResult says what SavePage wrote.
type PageResult struct {
	NewVersion bool // a new page or new bytes
	Decisions  int
}

// StoredPage is a stored page offered for re-parsing.
type StoredPage struct {
	Key    domain.PageKey
	SHA256 string
	Text   string
	// NextText is the text of the next page, when stored; the parser decides
	// whether the page is cut (the stored cut flag is not trusted).
	NextText string
}

// PageRepo stores pages (append-only) and their decisions.
type PageRepo interface {
	// PageSHA returns the SHA of the current version of a page ("" if none).
	PageSHA(ctx context.Context, k domain.PageKey) (string, error)
	// PageText returns the stored text of a page ("" if none).
	PageText(ctx context.Context, k domain.PageKey) (string, error)
	SavePage(ctx context.Context, p PageSave) (PageResult, error)
	// ReparseCandidates returns current relevant pages parsed with an older version.
	ReparseCandidates(ctx context.Context, version, limit int) ([]StoredPage, error)
	SaveReparse(ctx context.Context, sha string, b domain.Block, version int) error
}

// RunResult is a finished dou_runs row.
type RunResult struct {
	ID       string
	Status   string
	Summary  domain.RunSummary
	Finished time.Time
}

// RunLog stores dou_runs.
type RunLog interface {
	StartRun(ctx context.Context, kind string, now time.Time) (string, error)
	FinishRun(ctx context.Context, r RunResult) error
	CloseStaleRuns(ctx context.Context, now time.Time) (int, error)
	// LastFinished is when the latest run of a kind finished (zero if never).
	LastFinished(ctx context.Context, kind string) (time.Time, error)
}

// YearStatus is one year on the status page.
type YearStatus struct {
	Year                      int
	Done, Partial, Pending    int
	PagesRelevant, PagesOther int
	Decisions, ParseErrors    int
	ByTipo                    map[string]int
}

// RunView is one dou_runs row for the status page.
type RunView struct {
	ID, Kind, Status  string
	Started, Finished time.Time
	Summary           string
}

// DecisionView is one decision for the status page lookup.
type DecisionView struct {
	Processo, Instituicao, CNPJRaiz, Orgao, Decisao, DataDecisao, DataPublicacao string
	Tipos                                                                        []string
	CapitalDe, CapitalPara                                                       int64
	Edicao                                                                       string
	Pagina                                                                       int
	Link                                                                         string
	Flags                                                                        []string
}

// StatusReader feeds /bko/dou.
type StatusReader interface {
	Years(ctx context.Context) ([]YearStatus, error)
	LatestRuns(ctx context.Context, n int) ([]RunView, error)
	LatestPublication(ctx context.Context) (time.Time, error)
	DecisionsByCNPJ(ctx context.Context, raiz string) ([]DecisionView, error)
}
