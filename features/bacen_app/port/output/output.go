// Package output declares what bacen_app needs from the outside: the raw
// features' views (read-only), its own index tables and custom feeds.
package output

import (
	"context"
	"time"

	"bacen/features/bacen_app/domain"
)

// SourceDoc is a document or RSS item as the raw views hand it out.
type SourceDoc struct {
	Key         string // "<feed>:<id>"
	Feed        string
	ID          string
	Tipo        string
	Numero      string
	Titulo      string
	Data        string // as stored (RFC 3339 UTC)
	Assunto     string // HTML
	Texto       string // HTML
	Link        string
	Revogado    bool
	Cancelado   bool
	HasPDF      bool
	PDFURL      string
	ContentHash string
	RSS         bool
}

// IndexedDoc is a document ready to be written into the indexes.
type IndexedDoc struct {
	Key, Kind, Feed, ID, Tipo, Numero, Titulo, Ementa, Texto, Link, ContentHash, PDFURL string
	PublishedAt                                                                         time.Time
	Revogado, Cancelado, HasPDF                                                         bool
	Mentions                                                                            []Mention
}

// Mention links a document to an institution.
type Mention struct {
	Raiz string
	How  string // cnpj | nome
}

// IndexState is the persisted state of the document indexes.
type IndexState struct {
	Version   int
	LastRunAt time.Time
	Docs      int
	Mentions  int
	Names     int
	LastError string
}

// IndexHealthReader feeds the /bko dashboard (docs/specs/bko_painel.md).
type IndexHealthReader interface {
	// LastIndexedAt is the latest indexed_at in app_docs (zero when empty).
	LastIndexedAt(ctx context.Context) (time.Time, error)
}

// IndexRepo is the indexer's persistence.
type IndexRepo interface {
	// SourcesReady reports whether the raw features have created the views
	// the indexer reads (they are built at their bootstrap).
	SourcesReady(ctx context.Context) (bool, error)
	IndexState(ctx context.Context) (IndexState, bool, error)
	SaveIndexState(ctx context.Context, st IndexState) error
	ResetIndex(ctx context.Context) error
	// SourceHashes returns key → content hash of every current source document.
	SourceHashes(ctx context.Context) (map[string]string, error)
	// IndexedHashes returns key → content hash of every indexed document.
	IndexedHashes(ctx context.Context) (map[string]string, error)
	SourceDocs(ctx context.Context, keys []string) ([]SourceDoc, error)
	RegistryNames(ctx context.Context) ([]domain.NameEntry, error)
	KnownRoots(ctx context.Context) (map[string]bool, error)
	SaveDocs(ctx context.Context, docs []IndexedDoc, now time.Time) error
	DeleteDocs(ctx context.Context, keys []string) error
	CountIndex(ctx context.Context) (docs, mentions int, err error)
}

// DocFilter selects documents for lists.
type DocFilter struct {
	Kinds      []string
	Tipos      []string // exact document types (Normas filter)
	FTS        string   // FTS5 MATCH expression
	OnlyActive bool     // not revoked nor cancelled
	Roots      []string // cite one of these institutions
	Since      time.Time
	Until      time.Time // exclusive
	Day        string    // YYYY-MM-DD, Brasília
	Rank       bool      // order by FTS rank (with FTS) instead of date
	Evento     string    // has this classified event (code or "ma"), via ref_eventos
	Keys       []string  // only these doc keys
	Offset     int
	Limit      int
}

// EventRow is a row of bacen_refined's ref_eventos view.
type EventRow struct {
	Fonte, DocKey, Tipo, Numero, Data, Evento, Estagio, Polaridade, Raiz string
}

// EventQuery selects ref_eventos rows.
type EventQuery struct {
	Eventos    []string // codes; "ma" = every ma.*; empty = all
	Fonte      string   // ato_comunicado | dou | "" (both)
	Polaridade string
	Roots      []string
	AllRoots   bool
	Since      time.Time
	Limit      int
}

// DocRow is a document in a list.
type DocRow struct {
	Key, Kind, Feed, ID, Tipo, Numero, Titulo, Ementa, Link, PDFURL string
	PublishedAt                                                     time.Time
	Revogado, Cancelado, HasPDF                                     bool
	Snippet                                                         string
}

// DocFull is a document for the reader.
type DocFull struct {
	DocRow
	Texto string // HTML as published
}

// MentionRow is a document's link to an institution, with names for display.
type MentionRow struct {
	DocKey string
	Raiz   string
	How    string
	Name   string
}

// RegistryEvent is a row of cad_eventos.
type RegistryEvent struct {
	ID     int64
	Raiz   string
	Name   string
	Evento string
	Date   string // YYYY-MM-DD
	Detail string // detail_json
	Fonte  string
}

// EventFilter selects registry events or DOU decisions.
type EventFilter struct {
	Roots    []string // empty = all
	AllRoots bool     // ignore Roots (no institution filter)
	Tipos    []string // DOU tipos
	Since    time.Time
	Limit    int
}

// Institution is a registry row with the attributes the app shows.
type Institution struct {
	Raiz               string
	Nome               string
	Segmento           string
	Porte              string
	EmFuncionamento    bool
	SituacaoIFData     string
	Municipio, UF      string
	UnicadPrimeiro     string // YYYYMM
	UnicadUltimo       string
	CreditoTrabalhador bool
	CTDesde            string // YYYY-MM-DD
	BaaSClients        int
}

// NameRow is one name of an institution.
type NameRow struct {
	Nome, Fonte, Primeiro, Ultimo string
}

// BaaSClient is a client of a BaaS provider.
type BaaSClient struct {
	Raiz, Nome, Inicio, Fim string
}

// Conglomerado members of a root in the latest Unicad month.
type ConglomeradoRepo interface {
	ConglomeradoMembers(ctx context.Context, raiz string) ([]string, error)
}

// Reader serves the pages.
type Reader interface {
	ConglomeradoRepo
	Docs(ctx context.Context, f DocFilter) ([]DocRow, error)
	CountDocs(ctx context.Context, f DocFilter) (int, error)
	Doc(ctx context.Context, feed, id string) (DocFull, bool, error)
	DocByNumber(ctx context.Context, tipo, numero string) ([]DocRow, error)
	Mentions(ctx context.Context, docKeys []string) ([]MentionRow, error)
	CountMentions(ctx context.Context, raiz string) (int, error)
	RegistryEvents(ctx context.Context, f EventFilter) ([]RegistryEvent, error)
	DOUEvents(ctx context.Context, f EventFilter) ([]domain.DOURow, error)
	// DocEvents returns the classified events of these documents.
	DocEvents(ctx context.Context, docKeys []string) ([]EventRow, error)
	// Events returns ref_eventos rows, newest first.
	Events(ctx context.Context, q EventQuery) ([]EventRow, error)
	LastDocDay(ctx context.Context, kinds []string) (string, error)
	LatestCT(ctx context.Context) (date string, count int, err error)
	LatestUnicad(ctx context.Context) (string, error)
	// AllInstitutions returns every registry institution with its attributes
	// (the service caches it; ~5.6k rows).
	AllInstitutions(ctx context.Context) ([]Institution, error)
	RegistryNames(ctx context.Context) ([]domain.NameEntry, error)
	Names(ctx context.Context, raiz string) ([]NameRow, error)
	BaaSClients(ctx context.Context, raiz string) ([]BaaSClient, error)
	NormaTipos(ctx context.Context) ([]string, error)
}

// FeedRepo stores custom feeds (append-only versions). teamID scopes every
// call: 0 is the back office's global feeds, never a team's (equipes §3.4).
type FeedRepo interface {
	CurrentFeeds(ctx context.Context, teamID int64) ([]domain.CustomFeed, error)
	CurrentFeed(ctx context.Context, teamID int64, slug string) (domain.CustomFeed, bool, error)
	// SaveFeed appends a version in f.TeamID's feeds.
	SaveFeed(ctx context.Context, f domain.CustomFeed, prevSlug string, now time.Time) (domain.CustomFeed, error)
	FeedVersions(ctx context.Context, teamID int64, slug string) (int, error)
}

// Clock tells the time.
type Clock interface{ Now() time.Time }

// AccountRepo stores accounts, one-time tokens and sessions.
type AccountRepo interface {
	CreateAccount(ctx context.Context, a domain.Account, now time.Time) (int64, error)
	Account(ctx context.Context, id int64) (domain.Account, bool, error)
	AccountByEmail(ctx context.Context, email string) (domain.Account, string, bool, error) // with password hash
	Accounts(ctx context.Context) ([]domain.Account, error)
	SetAccountActive(ctx context.Context, id int64, active bool) error
	SetPassword(ctx context.Context, id int64, hash string) error
	RecordLogin(ctx context.Context, id int64, ok bool, now time.Time, lockAfter int, lockFor time.Duration) error
	CreateToken(ctx context.Context, hash string, accountID int64, kind string, now, expires time.Time) error
	// UseToken marks an unused, unexpired token used and returns its account.
	UseToken(ctx context.Context, hash string, now time.Time) (int64, bool, error)
	PeekToken(ctx context.Context, hash string, now time.Time) (int64, bool, error)
	CreateSession(ctx context.Context, hash string, accountID int64, csrf string, now, expires time.Time) error
	Session(ctx context.Context, hash string, now time.Time) (accountID int64, csrf string, ok bool, err error)
	TouchSession(ctx context.Context, hash string, now, expires time.Time) error
	DeleteSession(ctx context.Context, hash string) error
	DeleteSessions(ctx context.Context, accountID int64) error
	// Back office (docs/specs/bko_acesso.md).
	SetOperator(ctx context.Context, id int64, on bool) error
	HasOperator(ctx context.Context) (bool, error)
	RecordBkoAction(ctx context.Context, accountID int64, action, object string, now time.Time) error
	BkoAudit(ctx context.Context, limit int) ([]domain.AuditEntry, error)
}

// TeamRepo stores teams, their members and the /app team audit
// (docs/specs/bacen_app_equipes.md §4).
type TeamRepo interface {
	CreateTeam(ctx context.Context, name string, now time.Time) (int64, error)
	TeamNameTaken(ctx context.Context, name string, exceptID int64) (bool, error)
	RenameTeam(ctx context.Context, id int64, name string) error
	// SetTeamActive deactivates, or reactivates and moves active_since to now.
	SetTeamActive(ctx context.Context, id int64, active bool, now time.Time) error
	Teams(ctx context.Context) ([]domain.Team, error)
	Team(ctx context.Context, id int64) (domain.Team, bool, error)
	Members(ctx context.Context, teamID int64) ([]domain.Member, error)
	// Membership returns the account's team, active or not.
	Membership(ctx context.Context, accountID int64) (domain.Membership, bool, error)
	AddMember(ctx context.Context, teamID, accountID int64, role string, now time.Time) error
	RemoveMember(ctx context.Context, teamID, accountID int64) error
	SetRole(ctx context.Context, teamID, accountID int64, role string) error
	RecordTeamAction(ctx context.Context, teamID, accountID int64, action, object string, now time.Time) error
	TeamAudit(ctx context.Context, teamID int64, limit int) ([]domain.AuditEntry, error)
}

// Hit is a notification: an item that matched an alert.
type Hit struct {
	ID        int64
	AlertID   int64
	AlertName string
	ItemKey   string
	Kind      string
	ItemDate  time.Time
	Label     string
	Title     string
	Link      string
	Reasons   string
	CreatedAt time.Time
	Read      bool
	Team      bool // from a team alert
}

// Scope is who reads alerts: the account and, while it is active, its team
// (docs/specs/bacen_app_equipes.md §3.3, §5). Every alert read goes through it.
type Scope struct {
	AccountID int64
	TeamID    int64     // 0 = no active team
	AddedAt   time.Time // when the account joined the team (E-D6)
}

// RunAlert is an alert the job evaluates (§3.5 and equipes §3.3).
type RunAlert struct {
	domain.Alert
	// From is when items start to count: the alert's creation or, for a team
	// alert, the team's last reactivation if later (E-D14).
	From time.Time
	// EmailTo are the accounts that get this alert by e-mail: the owner of a
	// personal alert with e-mail on, or the opted-in members of a team alert.
	EmailTo []int64
}

// AlertRepo stores alerts and their notifications. Reads are scoped: an
// account sees its personal alerts and the alerts of its active team, and a
// team alert's hits from when it joined (or all of them, as the creator).
type AlertRepo interface {
	// SaveAlert inserts when a.ID is 0, else updates an alert visible in sc.
	// a.Email is the account's own e-mail choice: the alert's flag when
	// personal, sc's opt-in when it is a team alert. a.Tags replace the
	// alert's tags.
	SaveAlert(ctx context.Context, sc Scope, a domain.Alert, now time.Time) (int64, error)
	Alert(ctx context.Context, sc Scope, alertID int64) (domain.Alert, bool, error)
	// Alerts lists sc's alerts; a non-empty tag keeps those with that tag
	// (compared by domain.TagKey; equipes §3.5).
	Alerts(ctx context.Context, sc Scope, tag string) ([]domain.Alert, error)
	DeleteAlert(ctx context.Context, sc Scope, alertID int64, now time.Time) error
	// ShareAlert moves sc's personal alert to sc's team, keeping its hits.
	ShareAlert(ctx context.Context, sc Scope, alertID int64, now time.Time) error
	// ActiveAlerts returns the alerts to evaluate: active alerts of active
	// accounts and of active teams; recipients holds every account that may get
	// alert e-mail (digests run per account).
	ActiveAlerts(ctx context.Context) (alerts []RunAlert, recipients map[int64]domain.Account, err error)
	// AddHits inserts the hits not seen before for the alert; returns the new ones.
	AddHits(ctx context.Context, alertID int64, hits []Hit, now time.Time) ([]Hit, error)
	MarkAlertRun(ctx context.Context, alertID int64, now time.Time) error
	Hits(ctx context.Context, sc Scope, tag string, limit, offset int) ([]Hit, error)
	// TagsInUse are the tags on sc's alerts, first spelling kept, sorted.
	TagsInUse(ctx context.Context, sc Scope) ([]string, error)
	Unread(ctx context.Context, sc Scope) (int, error)
	MarkRead(ctx context.Context, sc Scope, hitID int64, now time.Time) error
	MarkAllRead(ctx context.Context, sc Scope, now time.Time) error
	// HitsForDigest returns sc's hits not yet e-mailed to it, from alerts of
	// this frequency it gets by e-mail, created since `since`.
	HitsForDigest(ctx context.Context, sc Scope, freq string, since time.Time) ([]Hit, error)
	MarkEmailed(ctx context.Context, accountID int64, hitIDs []int64, now time.Time) error
}

// Email is one message in the outbox.
type Email struct {
	ID        int64
	AccountID int64
	To        string
	Subject   string
	Body      string
	Kind      string
	Status    string
	Attempts  int
	CreatedAt time.Time
}

// OutboxRepo stores outgoing e-mail.
type OutboxRepo interface {
	QueueEmail(ctx context.Context, e Email, now time.Time) (int64, error)
	DueEmails(ctx context.Context, now time.Time, limit int) ([]Email, error)
	EmailResult(ctx context.Context, id int64, status string, errText string, attempts int, next time.Time, now time.Time) error
	LastDigest(ctx context.Context, accountID int64, kind string) (time.Time, error)
	Outbox(ctx context.Context, limit int) ([]Email, error)
}

// Mailer delivers e-mail. Enabled is false when no SMTP relay is configured.
type Mailer interface {
	Enabled() bool
	Send(ctx context.Context, to, subject, body string) error
}
