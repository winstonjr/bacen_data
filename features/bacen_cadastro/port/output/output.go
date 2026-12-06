// Package output declares the driven ports of bacen_cadastro: persistence
// (implemented by store/) and BCB access (implemented by adapter/output/).
package output

import (
	"context"
	"fmt"
	"time"

	"bacen/features/bacen_cadastro/domain"
)

// Clock abstracts time for tests.
type Clock interface{ Now() time.Time }

// Getter is the shared BCB HTTP client (the same *bcbhttp.Client instance
// bacen_rss and bacen_fulltext use, wired in cmd/web; K28). A non-2xx status
// returns an error together with the status and body.
type Getter interface {
	Get(ctx context.Context, rawURL, accept string) ([]byte, int, error)
}

// FetchError is a failed exchange with BCB, or a response that could not be read.
type FetchError struct {
	URL    string
	Status int
	Err    error
}

func (e *FetchError) Error() string {
	if e.Status != 0 {
		return fmt.Sprintf("GET %s: HTTP %d: %v", e.URL, e.Status, e.Err)
	}
	return fmt.Sprintf("GET %s: %v", e.URL, e.Err)
}

func (e *FetchError) Unwrap() error { return e.Err }

// ---------- BCB ----------

// UnicadLister lists the files of one Unicad folder (C5).
type UnicadLister interface {
	List(ctx context.Context, pasta string) ([]domain.ListItem, error)
}

// Downloader downloads a listed Unicad file.
type Downloader interface {
	Download(ctx context.Context, url string) ([]byte, error)
}

// IFDataFetcher reads one IF.data cadastro quarter. An empty slice with a nil
// error means the quarter is not published yet (K18).
type IFDataFetcher interface {
	Quarter(ctx context.Context, period string) ([]domain.IFDataRow, error)
}

// ParseMeta is what a parse learns about a file besides its rows.
type ParseMeta struct {
	Entry        string // spreadsheet name inside the ZIP
	ExtraEntries int    // ignored ZIP entries
	CNPJInvalid  int    // rows flagged cnpj_invalid
}

// Parser turns a Unicad ZIP into rows (implemented by parse/, which is pure).
type Parser interface {
	// Version is the code's parser version (K16).
	Version() int
	Sedes(zip []byte) ([]domain.Sede, ParseMeta, error)
	Conglomerados(zip []byte, period string) ([]domain.Conglomerado, ParseMeta, error)
}

// SnapshotFetcher reads a full Olinda snapshot (BaaS or verified domains).
type SnapshotFetcher interface {
	Snapshot(ctx context.Context, source string) ([]domain.SnapshotRow, error)
}

// ---------- persistence ----------

// SourceRepo manages cad_sources.
type SourceRepo interface {
	// SeedMissingSources inserts the seed sources not in cad_sources yet and
	// returns how many; existing rows (and their active flag) are kept (K01).
	SeedMissingSources(ctx context.Context, sources []domain.Source) (int, error)
	// ListSources returns every source, active or not, by name.
	ListSources(ctx context.Context) ([]domain.Source, error)
}

// SettingsRepo manages cad_settings.
type SettingsRepo interface {
	// SeedSettings inserts the keys that are missing; existing values are kept.
	SeedSettings(ctx context.Context, kv map[string]string, now time.Time) (int, error)
	LoadSettings(ctx context.Context) (map[string]string, error)
}

// Failure describes why an item could not be fetched (K24).
type Failure struct {
	Source, Period string
	Error          string
	HTTPStatus     int
	Now            time.Time
	RetryMaxHours  int
}

// StateRepo reads and updates cad_state outside the save paths.
type StateRepo interface {
	// States returns the state rows of one source, by period.
	States(ctx context.Context, source string) (map[string]domain.State, error)
	// MarkFailed sets status error, counts the attempt and schedules the retry.
	// The stored published_at, size and hash are kept, so a republished file
	// stays due (K24).
	MarkFailed(ctx context.Context, f Failure) error
}

// FileSave is one downloaded (or re-parsed) Unicad file and its parse result.
type FileSave struct {
	Source, Period string
	Item           domain.ListItem
	Zip            []byte
	SHA256         string
	Inner          string // spreadsheet name inside the ZIP
	Sedes          []domain.Sede
	Conglomerados  []domain.Conglomerado
	ParseError     string // non-empty: state parse_error, no rows (K15)
	ParserVersion  int
	RunID          string
	Now            time.Time
}

// FileResult says what SaveFile wrote.
type FileResult struct {
	NewFile      bool // a file row was inserted
	NewVersion   bool // another file of (source, period) was deprecated
	Restored     bool // an older stored file became current again
	RowsInserted int
}

// StoredFile is a kept ZIP to parse again (K16).
type StoredFile struct {
	Source, Period string
	Item           domain.ListItem
	SHA256         string
	Zip            []byte
}

// FileRepo stores Unicad files and their rows (spec §4.3). Each call is one transaction.
type FileRepo interface {
	// SaveFile makes the file current for (source, period), inserts its rows
	// unless rows for that file already exist, and updates cad_state.
	// Saving the current file again only refreshes published_at and size
	// (or inserts the rows of a file that failed to parse before).
	SaveFile(ctx context.Context, f FileSave) (FileResult, error)
	// ReparseCandidates returns the current files in parse_error stored under
	// an older parser version (K16).
	ReparseCandidates(ctx context.Context, parserVersion int) ([]StoredFile, error)
}

// QuarterResult says what SaveQuarter wrote.
type QuarterResult struct {
	Inserted  int // new CNPJ raiz or new version
	Restored  int // a deprecated version became current again
	Removed   int // current rows missing from the response (removed_at set)
	Unchanged int
}

// IFDataRepo stores IF.data quarters (spec §4.4). Each call is one transaction.
type IFDataRepo interface {
	// SaveQuarter applies one quarter's response. An empty response sets the
	// state to empty and changes no row (K18).
	SaveQuarter(ctx context.Context, period string, rows []domain.IFDataRow, runID string, now time.Time) (QuarterResult, error)
}

// SnapshotResult says what SaveSnapshot wrote.
type SnapshotResult struct {
	Inserted    int // new keys
	NewVersions int // same key, new content
	Seen        int // unchanged (last_seen_at refreshed)
	Removed     int // keys missing from the response
}

// SnapshotRepo stores Olinda snapshots (spec §4.5). Each call is one transaction.
type SnapshotRepo interface {
	// SaveSnapshot applies a full response. An empty response sets the state
	// to empty and removes nothing; a failed fetch never reaches it (K23).
	SaveSnapshot(ctx context.Context, source string, rows []domain.SnapshotRow, now time.Time) (SnapshotResult, error)
}

// CTrabSave is one Crédito do Trabalhador page to store (live or Wayback
// capture). Rows are Page converted with domain.CTrabPage.SnapshotRows; both
// are ignored when ParseError is set.
type CTrabSave struct {
	Period        string    // cad_state period: domain.PeriodCurrent or "wb:<timestamp>"
	Origin        string    // domain.OriginLive | domain.OriginWayback
	URL           string    // what was fetched
	Now           time.Time // snapshot time: fetch time, or the capture time for Wayback
	HTML          []byte
	SHA256        string
	ParserVersion int
	Page          domain.CTrabPage
	Rows          []domain.SnapshotRow
	ParseError    string
	RunID         string
}

// CTrabResult says what SaveCTrab wrote.
type CTrabResult struct {
	Snapshot SnapshotResult
	Changes  []domain.PresenceChange // appended to cad_presence_log
}

// CTrabRepo stores Crédito do Trabalhador pages (spec cadastro_credito_trabalhador
// §4.3–§4.5). SaveCTrab writes the page, the rows, the presence log and the
// state in one transaction. A page failing domain.GuardPage returns
// domain.ErrEmptyPage or domain.ErrTruncatedPage and writes nothing.
type CTrabRepo interface {
	SaveCTrab(ctx context.Context, s CTrabSave) (CTrabResult, error)
	// CTrabNames returns (cnpj_raiz, nome) pairs of cad_nome_historico for
	// resolving old-layout names (§4.4).
	CTrabNames(ctx context.Context) ([][2]string, error)
	// CTrabLiveExists reports whether a live page was ever stored (T15).
	CTrabLiveExists(ctx context.Context) (bool, error)
}

// PageFetcher reads the Crédito do Trabalhador page on gov.br (F1).
type PageFetcher interface {
	// CTrabPage returns the page body and the URL fetched.
	CTrabPage(ctx context.Context) ([]byte, string, error)
}

// WaybackClient reads archived copies of a page from the Wayback Machine (§4.6).
type WaybackClient interface {
	// Captures lists the distinct successful captures of pageURL
	// (timestamps yyyymmddhhmmss, oldest first).
	Captures(ctx context.Context, pageURL string) ([]string, error)
	// Capture returns one capture as originally served (decompressed) and the URL fetched.
	Capture(ctx context.Context, timestamp, pageURL string) ([]byte, string, error)
}

// CTrabParser parses a Crédito do Trabalhador page (implemented by parse/).
type CTrabParser interface {
	CTrab(page []byte, origin string) (domain.CTrabPage, error)
}

// RunResult is a finished cad_runs row.
type RunResult struct {
	ID           string
	Status       string
	ItemsChanged int
	RowsInserted int
	Summary      domain.RunSummary
	Finished     time.Time
}

// RunLog writes cad_runs.
type RunLog interface {
	StartRun(ctx context.Context, kind string, now time.Time) (string, error)
	FinishRun(ctx context.Context, r RunResult) error
	// CloseStaleRuns finishes runs left "running" by a previous process as
	// partial with the warning interrupted (K25).
	CloseStaleRuns(ctx context.Context, now time.Time) (int, error)
}

// SourceStatus is the status-page view of one source (K29).
type SourceStatus struct {
	Source      domain.Source
	ByStatus    map[string]int // cad_state counts
	LatestDone  string         // latest period with status done
	LastFetched time.Time
	Rows        int // rows of current files / current IF.data rows / current snapshot rows
	// Crédito do Trabalhador only: the newest "Última atualização" stored and
	// how many old-layout names found no CNPJ raiz (T16).
	PageUpdated string
	Unresolved  int
}

// RunView is one cad_runs row for the status page.
type RunView struct {
	ID           string
	Kind         string
	Status       string
	Started      time.Time
	Finished     time.Time
	ItemsSeen    int
	ItemsChanged int
	RowsInserted int
	Summary      string
}

// Institution is one cad_instituicao row (K26).
type Institution struct {
	CNPJRaiz        string
	Nome            string
	Segmento        string
	FonteNome       string // unicad | ifdata
	UnicadSource    string
	EmFuncionamento bool
	SituacaoIFData  string
	SR              string
	TC              int
	UnicadFirst     string
	UnicadLast      string
	IFDataFirst     string
	IFDataLast      string
	// Crédito do Trabalhador (cad_instituicao columns).
	CreditoTrabalhador      bool
	CreditoTrabalhadorDesde string
}

// CTrabCurrent is one enabled CNPJ of an institution (cad_credito_trabalhador_current).
type CTrabCurrent struct {
	CNPJ, Nome, DataHabilitacao, Canal, Site string
	FirstSeen                                time.Time
}

// Event is one cad_eventos row (spec cadastro_credito_trabalhador §4.5).
type Event struct {
	Evento     string // e.g. credito_trabalhador.habilitacao
	EventDate  string // yyyy-mm-dd; empty for a window
	DateKind   string // habilitacao | observado
	DateFrom   string // window start (descredenciamento, rehabilitação)
	DateTo     string
	Origin     string // live | wayback
	ObservedAt time.Time
	Detail     string // JSON
}

// NameHistory is one cad_nome_historico row (K27).
type NameHistory struct {
	Nome, Fonte, First, Last string
}

// StatusReader feeds the /bko/cadastro page.
type StatusReader interface {
	SourceStatuses(ctx context.Context) ([]SourceStatus, error)
	LatestRuns(ctx context.Context, n int) ([]RunView, error)
	// Lookup returns the institution of a CNPJ raiz and its names; nil when unknown.
	Lookup(ctx context.Context, cnpjRaiz string) (*Institution, []NameHistory, error)
	// CTrab returns the enabled CNPJs of a root and its events, oldest first.
	CTrab(ctx context.Context, cnpjRaiz string) ([]CTrabCurrent, []Event, error)
	// LastCheckFinished is when the latest check run finished (zero if never).
	LastCheckFinished(ctx context.Context) (time.Time, error)
}
