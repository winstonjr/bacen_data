// Package input declares the bacen_app use cases and the read models the
// views render.
package input

import (
	"context"
	"time"

	"bacen/features/bacen_app/domain"
	"bacen/features/bacen_app/port/output"
)

// MenuFeed is a published custom feed in the Feed submenu.
type MenuFeed struct {
	Slug, Name string
}

// Shell is what every /app page needs for its navigation.
type Shell struct {
	Feeds  []MenuFeed
	Viewer *Viewer // the signed-in user, nil for visitors
	// TeamFeeds are the published feeds of the viewer's active team, shown
	// under "Equipe <nome>" in the Feed menu (equipes §3.4).
	TeamFeeds []MenuFeed
}

// Viewer is the signed-in user of a request.
type Viewer struct {
	AccountID int64
	Name      string
	Email     string
	CSRF      string
	Unread    int
	Bko       bool // back-office operator
	// Team is the viewer's team while it is active (zero TeamID = none);
	// docs/specs/bacen_app_equipes.md.
	Team domain.Membership
}

type viewerKey struct{}

// WithViewer attaches the signed-in user to a request context.
func WithViewer(ctx context.Context, v *Viewer) context.Context {
	return context.WithValue(ctx, viewerKey{}, v)
}

// ViewerFrom returns the signed-in user of the context, or nil.
func ViewerFrom(ctx context.Context) *Viewer {
	v, _ := ctx.Value(viewerKey{}).(*Viewer)
	return v
}

// HomePage is /app (§4.3).
type HomePage struct {
	Shell
	Day         time.Time // last business day with comunicados/atos
	DayCounts   map[string]int
	WeekNormas  int
	DayItems    []domain.Item
	CTDate      time.Time
	CTCount     int
	UnicadMonth string // "10/2026"
	DOUDate     time.Time
	DOUCounts   []LabelCount
	DOUTotal    int
	Highlights  []domain.Item // A34
}

// LabelCount is a label and how many items have it.
type LabelCount struct {
	Key, Label string
	Count      int
}

// FeedQuery is the Feed's URL state (§4.4).
type FeedQuery struct {
	Tipo    string
	Decisao string
	Evento  string // classified event filter (A31)
	Q       string
	Page    int
}

// FeedPage is /app/feed and /app/feed/<slug>.
type FeedPage struct {
	Shell
	Query    FeedQuery
	Filter   domain.FeedFilter
	Custom   *CustomFeedInfo
	Days     []domain.Day
	HasMore  bool
	NextPage int
	DOUTipos []LabelCount // decision tipo filter options
	Eventos  []LabelCount // classified event filter options
}

// CustomFeedInfo describes a custom feed on its page.
type CustomFeedInfo struct {
	Slug, Name, Description string
	Base                    string // its address: /app/feed/<slug> or /app/feed/equipe/<slug>
	Institutions            []domain.InstRef
	Rules                   []string // human-readable rules
}

// DocPage is the reader (§4.10).
type DocPage struct {
	Shell
	Doc          output.DocRow
	Label        string
	Status       string // vigente | revogada | cancelada
	Texto        string // plain text paragraphs joined by \n
	PDFLink      string
	Institutions []domain.InstRef
}

// NormasQuery is the Normas URL state.
type NormasQuery struct {
	Tipo    string
	Vigente bool
	Q       string
	Page    int
}

// NormasPage is /app/normas.
type NormasPage struct {
	Shell
	Query    NormasQuery
	Tipos    []string
	Items    []domain.Item
	Total    int
	HasMore  bool
	NextPage int
}

// InstQuery is the Instituições URL state.
type InstQuery struct {
	Status   string
	Porte    string
	CT       bool
	BaaS     bool
	Segmento string
	Q        string
	Page     int
}

// InstRow is a row of the institutions table.
type InstRow struct {
	output.Institution
}

// InstitutionsPage is /app/instituicoes (§4.6).
type InstitutionsPage struct {
	Shell
	Query    InstQuery
	KPIs     KPIs
	Segments []LabelCount
	Rows     []output.Institution
	Total    int
	HasMore  bool
	NextPage int
}

// KPIs of the institutions page.
type KPIs struct {
	Total, Operando, CT, BaaSProviders int
}

// TimelineYear groups timeline entries by year.
type TimelineYear struct {
	Year  int
	Items []domain.Item
}

// InstitutionPage is /app/instituicoes/<raiz> (§4.7).
type InstitutionPage struct {
	Shell
	Inst        output.Institution
	Banner      *Banner // A33
	Tab         string
	DocCount    int
	DOUCount    int
	LastCapital string // "R$ Y em dd/mm/aaaa"
	Timeline    []TimelineYear
	Docs        []domain.Item
	BaaS        []output.BaaSClient
	Names       []output.NameRow
	// HasConglomerado: the root has other members in its prudential
	// conglomerado ("Acompanhar" › "Com o conglomerado", §12).
	HasConglomerado bool
}

// Banner warns about the latest adverse classified event (A33).
type Banner struct {
	Label, Stage, Doc, Link string
	Date                    time.Time
}

// SearchPage is /app/busca (§4.2).
type SearchPage struct {
	Shell
	Q            string
	Redirect     string // set when the query is a known CNPJ
	Institutions []output.Institution
	InstTotal    int
	Docs         []domain.Item
	DocTotal     int
	Page         int
	HasMore      bool
}

// Pages serves the /app pages.
type Pages interface {
	Shell(ctx context.Context) (Shell, error)
	Home(ctx context.Context) (HomePage, error)
	Feed(ctx context.Context, q FeedQuery) (FeedPage, error)
	CustomFeed(ctx context.Context, slug string, q FeedQuery) (FeedPage, bool, error)
	Document(ctx context.Context, feed, id string) (DocPage, bool, error)
	Normas(ctx context.Context, q NormasQuery) (NormasPage, error)
	Institutions(ctx context.Context, q InstQuery) (InstitutionsPage, error)
	Institution(ctx context.Context, raiz, tab string) (InstitutionPage, bool, error)
	Search(ctx context.Context, q string, page int) (SearchPage, error)
}

// FeedSummary is a row of the back-office list.
type FeedSummary struct {
	domain.CustomFeed
	Versions int
}

// Preview is the back-office preview (A15).
type Preview struct {
	Count  int
	Latest []domain.Item
}

// PickerResult is an institution offered by the back-office picker.
type PickerResult struct {
	Raiz, Nome string
	OldNames   []string
	Segmento   string
}

// FeedAdmin is the back office of custom feeds (§4.9).
type FeedAdmin interface {
	List(ctx context.Context) ([]FeedSummary, error)
	Get(ctx context.Context, slug string) (domain.CustomFeed, bool, error)
	Save(ctx context.Context, f domain.CustomFeed, prevSlug string) (domain.CustomFeed, domain.FieldErrors, error)
	Preview(ctx context.Context, f domain.CustomFeed) (Preview, error)
	Pick(ctx context.Context, q string) ([]PickerResult, error)
	InstitutionNames(ctx context.Context, roots []string) map[string]string
	Segments(ctx context.Context) []string
}

// IndexResult summarises an index run.
type IndexResult struct {
	NotReady bool // the raw views do not exist yet
	Rebuilt  bool
	Indexed  int
	Deleted  int
	Docs     int
	Mentions int
	Names    int
	Took     time.Duration
}

// Indexer keeps the search and mention indexes current (§4.8).
type Indexer interface {
	Index(ctx context.Context) (IndexResult, error)
	// WarmRegistry reloads the cached registry the pages use.
	WarmRegistry(ctx context.Context) error
}

// IndexHealth is the short index status the /bko dashboard reads
// (docs/specs/bko_painel.md).
type IndexHealth struct {
	State         output.IndexState
	Found         bool // a run has been recorded
	CodeVersion   int  // service.IndexVersion of the running code
	LastIndexedAt time.Time
}

// IndexStatus reads IndexHealth.
type IndexStatus interface {
	IndexHealth(ctx context.Context) (IndexHealth, error)
}

// Auth signs users in and out (bacen_app_alertas §3.2).
type Auth interface {
	// Viewer resolves a session cookie value; ok is false for unknown,
	// expired or deactivated sessions.
	Viewer(ctx context.Context, sessionToken string) (*Viewer, bool, error)
	SignIn(ctx context.Context, email, password string) (sessionToken string, ok bool, err error)
	SignOut(ctx context.Context, sessionToken string) error
	TokenValid(ctx context.Context, token string) (bool, error)
	// SetPassword uses a one-time token; it returns a session token, or a
	// problem with the password or the token.
	SetPassword(ctx context.Context, token, password string) (sessionToken, problem string, err error)
}

// AccountsAdmin is the back office of accounts (§3.1).
type AccountsAdmin interface {
	ListAccounts(ctx context.Context) ([]domain.Account, error)
	// CreateAccount creates the account and, with teamID ≠ 0, adds it to that
	// team with role (bacen_app_equipes §3.1).
	CreateAccount(ctx context.Context, email, name string, teamID int64, role string) (domain.Account, string, domain.FieldErrors, error)
	ResetLink(ctx context.Context, accountID int64) (string, error)
	SetAccountActive(ctx context.Context, accountID int64, active bool) error
	RecentEmails(ctx context.Context) ([]output.Email, error)
	// SetOperator grants or revokes the back-office permission; an operator
	// cannot revoke their own (bko_acesso K5).
	SetOperator(ctx context.Context, actorID, accountID int64, on bool) error
	RecentAudit(ctx context.Context) ([]domain.AuditEntry, error)
}

// TeamAdminPage is /bko/equipes/<id>.
type TeamAdminPage struct {
	Team    domain.Team
	Members []domain.Member
	Audit   []domain.AuditEntry // the last 50 /app actions
	Feeds   []domain.CustomFeed // the team's feeds, read-only (§3.4)
}

// TeamsAdmin is the back office of teams (docs/specs/bacen_app_equipes.md §3.1).
type TeamsAdmin interface {
	ListTeams(ctx context.Context) ([]domain.Team, error)
	CreateTeam(ctx context.Context, name string) (domain.Team, domain.FieldErrors, error)
	RenameTeam(ctx context.Context, id int64, name string) (domain.FieldErrors, error)
	TeamAdmin(ctx context.Context, id int64) (TeamAdminPage, bool, error)
	// AddMember adds an existing account by e-mail; errors are keyed "email" or "role".
	AddMember(ctx context.Context, teamID int64, email, role string) (int64, domain.FieldErrors, error)
	// RemoveMember and SetMemberRole skip the last-admin rule (E-D12).
	RemoveMember(ctx context.Context, teamID, accountID int64) error
	SetMemberRole(ctx context.Context, teamID, accountID int64, role string) error
	SetTeamActive(ctx context.Context, id int64, active bool) error
}

// TeamPage is /app/equipe: members carry no e-mail (§5).
type TeamPage struct {
	Shell
	Team    domain.Membership
	Members []domain.Member
}

// MyTeam is the viewer's team in /app (§3.2). Errors meant for the user are
// domain.ErrLastAdmin, ErrNotAdmin, ErrNotInTeam and ErrInvalidRole.
type MyTeam interface {
	// TeamPage is false when the viewer has no active team (404, E-D9).
	TeamPage(ctx context.Context, v *Viewer) (TeamPage, bool, error)
	RemoveTeamMember(ctx context.Context, v *Viewer, accountID int64) error
	SetTeamRole(ctx context.Context, v *Viewer, accountID int64, role string) error
	LeaveTeam(ctx context.Context, v *Viewer) error
}

// Operators is what the /bko guard and the bko-operador command need
// (docs/specs/bko_acesso.md §3).
type Operators interface {
	HasOperator(ctx context.Context) (bool, error)
	RecordBkoAction(ctx context.Context, accountID int64, action, object string) error
	// EnsureOperator creates the account if needed and grants the permission;
	// link is a one-time password link when the account has no password yet.
	EnsureOperator(ctx context.Context, email, name string) (link string, created bool, errs domain.FieldErrors, err error)
}

// Suggestion is a one-click alert (§3.3).
type Suggestion struct {
	Key, Name, Description string
	Team                   bool // a team feed: following it makes a team alert
}

// AlertsPage is /app/alertas.
type AlertsPage struct {
	Shell
	Suggestions []Suggestion
	Alerts      []domain.Alert
	Hits        []output.Hit
	Page        int
	HasMore     bool
	EmailOn     bool     // the server can send e-mail
	Tags        []string // the tags in use, for the chip row (equipes §3.5)
	Tag         string   // the ?tag= filter, "" = all
}

// AlertForm is the alert editor.
type AlertForm struct {
	Shell
	Alert     domain.Alert
	Errors    domain.FieldErrors
	Names     map[string]string
	Segments  []string
	Preview   *Preview
	EmailOn   bool
	Flash     string
	TagsInUse []string // suggestions for the tag inputs
}

// Alerts is the signed-in user's alerts (§3.3–§3.5).
type Alerts interface {
	// AlertsPage lists the alerts and notifications; tag filters both ("" = all).
	AlertsPage(ctx context.Context, v *Viewer, page int, tag string) (AlertsPage, error)
	AlertForm(ctx context.Context, v *Viewer, alertID int64) (AlertForm, bool, error)
	NewAlertForm(ctx context.Context, v *Viewer) (AlertForm, error)
	SaveAlert(ctx context.Context, v *Viewer, a domain.Alert) (int64, domain.FieldErrors, error)
	CreateSuggested(ctx context.Context, v *Viewer, key string) (int64, error)
	// Follow creates an alert on one institution (kind domain.Follow*), or
	// returns the viewer's alert with the same rules and existing=true.
	Follow(ctx context.Context, v *Viewer, raiz, kind string) (alertID int64, existing bool, err error)
	// DeleteAlert answers domain.ErrAlertNotFound outside the viewer's scope
	// and domain.ErrCannotDelete when the viewer may not delete it.
	DeleteAlert(ctx context.Context, v *Viewer, alertID int64) error
	// ShareAlert moves the viewer's personal alert to their team (E13).
	ShareAlert(ctx context.Context, v *Viewer, alertID int64) error
	// DuplicateAlert copies a team alert as a new personal alert.
	DuplicateAlert(ctx context.Context, v *Viewer, alertID int64) (int64, error)
	PreviewAlert(ctx context.Context, v *Viewer, a domain.Alert) (Preview, error)
	MarkRead(ctx context.Context, v *Viewer, hitID int64) error
	MarkAllRead(ctx context.Context, v *Viewer) error
}

// AlertRun summarises an alert job run.
type AlertRun struct {
	Alerts, NewHits, Queued, Sent, Failed int
}

// AlertJob evaluates alerts and delivers e-mail (§3.5, §3.6).
type AlertJob interface {
	RunAlerts(ctx context.Context) (AlertRun, error)
}

// TeamFeedsPage is /app/equipe/feeds.
type TeamFeedsPage struct {
	Shell
	Feeds []FeedSummary
}

// TeamFeedForm is the team feed editor at /app/equipe/feeds.
type TeamFeedForm struct {
	Shell
	Feed     domain.CustomFeed
	PrevSlug string // "" for a new feed
	Errors   domain.FieldErrors
	Names    map[string]string
	Segments []string
	CanHide  bool
	Flash    string
}

// TeamFeeds are the viewer's team feeds (equipes §3.4). Every method answers
// ok=false, or domain.ErrNotInTeam, for a viewer without an active team.
type TeamFeeds interface {
	TeamFeedsPage(ctx context.Context, v *Viewer) (TeamFeedsPage, bool, error)
	// TeamFeedForm opens the editor; slug "" is a new feed.
	TeamFeedForm(ctx context.Context, v *Viewer, slug string) (TeamFeedForm, bool, error)
	// SaveTeamFeed appends a version; hiding it without the right is
	// domain.ErrCannotHide.
	SaveTeamFeed(ctx context.Context, v *Viewer, f domain.CustomFeed, prevSlug string) (domain.CustomFeed, domain.FieldErrors, error)
	// TeamFeed is a published team feed's page, for members only.
	TeamFeed(ctx context.Context, v *Viewer, slug string, q FeedQuery) (FeedPage, bool, error)
}
