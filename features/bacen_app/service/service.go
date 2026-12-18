// Package service implements the bacen_app use cases: the indexer, the /app
// read models and the custom feeds (evaluation and back office).
package service

import (
	"context"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"bacen/features/bacen_app/domain"
	"bacen/features/bacen_app/port/input"
	"bacen/features/bacen_app/port/output"
)

// Deps are the service's collaborators.
type Deps struct {
	Index  output.IndexRepo
	Reader output.Reader
	Feeds  output.FeedRepo
	Clock  output.Clock
	// Phase 4 (accounts and alerts); nil disables those use cases.
	Accounts output.AccountRepo
	Alerts   output.AlertRepo
	Outbox   output.OutboxRepo
	Mailer   output.Mailer
	Teams    output.TeamRepo // nil disables teams
	// BaseURL makes e-mail links absolute ("https://…"); empty keeps them relative.
	BaseURL string
	Log     *slog.Logger
	// IndexHealth feeds the /bko dashboard; nil leaves LastIndexedAt zero.
	IndexHealth output.IndexHealthReader
	// RegistryTTL is how long the cached registry is reused (default 5 min).
	RegistryTTL time.Duration
}

// Service implements input.Pages, input.FeedAdmin and input.Indexer.
type Service struct {
	d Deps

	mu         sync.Mutex
	reg        *registry
	regAt      time.Time
	refreshing bool // a background registry refresh is running
}

var (
	_ input.Pages      = (*Service)(nil)
	_ input.FeedAdmin  = (*Service)(nil)
	_ input.Indexer    = (*Service)(nil)
	_ input.TeamsAdmin = (*Service)(nil)
	_ input.MyTeam     = (*Service)(nil)
)

// New builds the service.
func New(d Deps) *Service {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	if d.RegistryTTL == 0 {
		d.RegistryTTL = 5 * time.Minute
	}
	return &Service{d: d}
}

// registry is the cached registry: institutions with attributes and every
// current or old name folded for search.
type registry struct {
	list     []output.Institution
	byRaiz   map[string]*output.Institution
	names    map[string][]string // raiz → folded names (current first)
	oldNames map[string][]string // raiz → old names as printed
}

// InvalidateRegistry marks the cached registry stale (after an index run);
// pages keep the old copy until the refresh is done.
func (s *Service) InvalidateRegistry() {
	s.mu.Lock()
	s.regAt = time.Time{}
	s.mu.Unlock()
}

// WarmRegistry reloads the registry now (the indexer scheduler calls it after
// every run, so pages never wait for the reload).
func (s *Service) WarmRegistry(ctx context.Context) error {
	r, err := s.loadRegistry(ctx)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.reg, s.regAt = r, s.d.Clock.Now()
	s.mu.Unlock()
	return nil
}

// registry returns the cached registry. Only the first call waits for the
// load; a stale copy is served while one background refresh runs.
func (s *Service) registry(ctx context.Context) (*registry, error) {
	s.mu.Lock()
	reg, fresh := s.reg, s.reg != nil && s.d.Clock.Now().Sub(s.regAt) < s.d.RegistryTTL
	if reg != nil && !fresh && !s.refreshing {
		s.refreshing = true
		go func() {
			r, err := s.loadRegistry(context.WithoutCancel(ctx))
			s.mu.Lock()
			if err == nil {
				s.reg, s.regAt = r, s.d.Clock.Now()
			} else {
				s.d.Log.Warn("bacen_app: registry refresh failed", "err", err)
			}
			s.refreshing = false
			s.mu.Unlock()
		}()
	}
	s.mu.Unlock()
	if reg != nil {
		return reg, nil
	}
	if err := s.WarmRegistry(ctx); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reg, nil
}

func (s *Service) loadRegistry(ctx context.Context) (*registry, error) {
	list, err := s.d.Reader.AllInstitutions(ctx)
	if err != nil {
		return nil, err
	}
	names, err := s.d.Reader.RegistryNames(ctx)
	if err != nil {
		return nil, err
	}
	r := &registry{list: list, byRaiz: map[string]*output.Institution{}, names: map[string][]string{},
		oldNames: map[string][]string{}}
	for i := range r.list {
		in := &r.list[i]
		r.byRaiz[in.Raiz] = in
		r.names[in.Raiz] = []string{domain.Fold(in.Nome)}
	}
	for _, n := range names {
		f := domain.Fold(n.Name)
		if !contains(r.names[n.Raiz], f) {
			r.names[n.Raiz] = append(r.names[n.Raiz], f)
			if in := r.byRaiz[n.Raiz]; in != nil && !n.Current && domain.Fold(in.Nome) != f {
				r.oldNames[n.Raiz] = append(r.oldNames[n.Raiz], n.Name)
			}
		}
	}
	return r, nil
}

// match reports whether every word appears in a current or old name of the
// institution, or the words are (part of) its CNPJ raiz.
func (r *registry) match(raiz string, words []string) bool {
	if len(words) == 0 {
		return true
	}
	if len(words) == 1 && domain.Digits(words[0]) == words[0] && strings.HasPrefix(raiz, words[0]) {
		return true
	}
	for _, n := range r.names[raiz] {
		ok := true
		for _, w := range words {
			if !containsWord(n, w) {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

// containsWord reports whether a folded name contains the word as a prefix of
// one of its tokens.
func containsWord(name, w string) bool {
	for i := 0; ; {
		j := strings.Index(name[i:], w)
		if j < 0 {
			return false
		}
		at := i + j
		if at == 0 || name[at-1] == ' ' {
			return true
		}
		i = at + 1
	}
}

func (r *registry) ref(raiz, printed string) domain.InstRef {
	if in := r.byRaiz[raiz]; in != nil {
		return domain.InstRef{Raiz: raiz, Name: in.Nome, Short: domain.ShortName(in.Nome)}
	}
	return domain.InstRef{Name: printed, Short: domain.ShortName(printed)}
}

// sortInstitutions orders by size (S1 → S5, none last), then name.
func sortInstitutions(list []output.Institution) {
	rank := func(p string) string {
		if p == "" {
			return "S9"
		}
		return p
	}
	sort.SliceStable(list, func(i, j int) bool {
		if a, b := rank(list[i].Porte), rank(list[j].Porte); a != b {
			return a < b
		}
		return domain.Fold(list[i].Nome) < domain.Fold(list[j].Nome)
	})
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

// Shell implements input.Pages: the published custom feeds for the menu.
func (s *Service) Shell(ctx context.Context) (input.Shell, error) {
	sh := input.Shell{Viewer: input.ViewerFrom(ctx)}
	var err error
	if sh.Feeds, err = s.menuFeeds(ctx, 0); err != nil {
		return sh, err
	}
	if sh.Viewer != nil && sh.Viewer.Team.TeamID != 0 {
		sh.TeamFeeds, err = s.menuFeeds(ctx, sh.Viewer.Team.TeamID)
	}
	return sh, err
}

// menuFeeds are the owner's published feeds, by position (0 = global).
func (s *Service) menuFeeds(ctx context.Context, teamID int64) ([]input.MenuFeed, error) {
	feeds, err := s.d.Feeds.CurrentFeeds(ctx, teamID)
	if err != nil {
		return nil, err
	}
	var out []input.MenuFeed
	for _, f := range feeds {
		if f.Status == domain.StatusPublicado {
			out = append(out, input.MenuFeed{Slug: f.Slug, Name: f.Name})
		}
	}
	return out, nil
}
