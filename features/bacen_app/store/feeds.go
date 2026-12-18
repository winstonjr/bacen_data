package store

import (
	"context"
	"database/sql"
	"errors"
	"sort"
	"time"

	"bacen/features/bacen_app/domain"
)

// ownedBy scopes a feed query to an owner: the global feeds for team 0, a
// team's otherwise (equipes §3.4). Its placeholder is the team id.
const ownedBy = `COALESCE(team_id, 0) = ?`

// CurrentFeeds implements output.FeedRepo: the current version of every feed
// of the owner, by position then name.
func (s *Store) CurrentFeeds(ctx context.Context, teamID int64) ([]domain.CustomFeed, error) {
	return s.feeds(ctx, `WHERE version_status = 'current' AND `+ownedBy+` ORDER BY position, name`, teamID)
}

// CurrentFeed implements output.FeedRepo.
func (s *Store) CurrentFeed(ctx context.Context, teamID int64, slug string) (domain.CustomFeed, bool, error) {
	list, err := s.feeds(ctx, `WHERE version_status = 'current' AND `+ownedBy+` AND slug = ?`, teamID, slug)
	if err != nil || len(list) == 0 {
		return domain.CustomFeed{}, false, err
	}
	return list[0], true, nil
}

// FeedVersions implements output.FeedRepo: how many versions a slug has.
func (s *Store) FeedVersions(ctx context.Context, teamID int64, slug string) (int, error) {
	var n int
	err := s.r.QueryRowContext(ctx, `SELECT COUNT(*) FROM app_custom_feeds WHERE `+ownedBy+` AND slug = ?`, teamID, slug).Scan(&n)
	return n, err
}

func (s *Store) feeds(ctx context.Context, where string, args ...any) ([]domain.CustomFeed, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT feed_id, slug, version, name, description, position, status,
  COALESCE(team_id, 0), COALESCE(created_by, 0)
FROM app_custom_feeds `+where, args...)
	if err != nil {
		return nil, err
	}
	var out []domain.CustomFeed
	var ids []int64
	for rows.Next() {
		var f domain.CustomFeed
		var id int64
		if err := rows.Scan(&id, &f.Slug, &f.Version, &f.Name, &f.Description, &f.Position, &f.Status, &f.TeamID, &f.CreatedBy); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
		out = append(out, f)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i, id := range ids {
		r, err := s.rules(ctx, id)
		if err != nil {
			return nil, err
		}
		out[i].Rules = r
	}
	return out, nil
}

func (s *Store) rules(ctx context.Context, feedID int64) (domain.Rules, error) {
	var r domain.Rules
	rows, err := s.r.QueryContext(ctx, `SELECT grupo, valor, opcao FROM app_custom_feed_rules WHERE feed_id = ? ORDER BY rowid`, feedID)
	if err != nil {
		return r, err
	}
	defer rows.Close()
	for rows.Next() {
		var g, v, o string
		if err := rows.Scan(&g, &v, &o); err != nil {
			return r, err
		}
		switch g {
		case "instituicao":
			r.Institutions = append(r.Institutions, domain.InstRule{Raiz: v, Conglomerado: o == "conglomerado"})
		case "atributo":
			switch v {
			case "ct":
				r.Attrs.CreditoTrabalhador = true
			case "baas":
				r.Attrs.BaaSProvider = true
			case "segmento":
				r.Attrs.Segments = append(r.Attrs.Segments, o)
			case "porte":
				r.Attrs.Sizes = append(r.Attrs.Sizes, o)
			}
		case "inclui":
			switch v {
			case "mencoes":
				r.Include.Mentions = true
			case "cadastro":
				r.Include.Registry = true
			case "dou":
				r.Include.DOU = true
			}
		case "dou_tipo":
			r.Include.DOUTipos = append(r.Include.DOUTipos, v)
		case "palavra":
			r.Keywords = append(r.Keywords, v)
		case "evento":
			r.Include.Eventos = append(r.Include.Eventos, v)
		}
	}
	return r, rows.Err()
}

// SaveFeed implements output.FeedRepo: appends a new version of the feed and
// deprecates the current one (of prevSlug when the slug changed). The
// previous versions are kept (A13).
func (s *Store) SaveFeed(ctx context.Context, f domain.CustomFeed, prevSlug string, now time.Time) (domain.CustomFeed, error) {
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return f, err
	}
	defer func() { _ = tx.Rollback() }()
	old := prevSlug
	if old == "" {
		old = f.Slug
	}
	if _, err := tx.ExecContext(ctx, `UPDATE app_custom_feeds SET version_status = 'deprecated', deprecated_at = ?
WHERE `+ownedBy+` AND slug IN (?, ?) AND version_status = 'current'`, ts(now), f.TeamID, old, f.Slug); err != nil {
		return f, err
	}
	var v sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT MAX(version) FROM app_custom_feeds WHERE `+ownedBy+` AND slug = ?`, f.TeamID, f.Slug).Scan(&v); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return f, err
	}
	f.Version = int(v.Int64) + 1
	res, err := tx.ExecContext(ctx, `INSERT INTO app_custom_feeds (team_id, slug, version, name, description, position, status, created_at, created_by)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, nullID(f.TeamID), f.Slug, f.Version, f.Name, f.Description, f.Position, f.Status, ts(now), nullID(f.CreatedBy))
	if err != nil {
		return f, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return f, err
	}
	add := func(g, v, o string) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO app_custom_feed_rules (feed_id, grupo, valor, opcao) VALUES (?, ?, ?, ?)`, id, g, v, o)
		return err
	}
	r := f.Rules
	var errs []error
	for _, in := range r.Institutions {
		o := ""
		if in.Conglomerado {
			o = "conglomerado"
		}
		errs = append(errs, add("instituicao", in.Raiz, o))
	}
	if r.Attrs.CreditoTrabalhador {
		errs = append(errs, add("atributo", "ct", ""))
	}
	if r.Attrs.BaaSProvider {
		errs = append(errs, add("atributo", "baas", ""))
	}
	for _, sg := range r.Attrs.Segments {
		errs = append(errs, add("atributo", "segmento", sg))
	}
	sizes := append([]string(nil), r.Attrs.Sizes...)
	sort.Strings(sizes)
	for _, sz := range sizes {
		errs = append(errs, add("atributo", "porte", sz))
	}
	if r.Include.Mentions {
		errs = append(errs, add("inclui", "mencoes", ""))
	}
	if r.Include.Registry {
		errs = append(errs, add("inclui", "cadastro", ""))
	}
	if r.Include.DOU {
		errs = append(errs, add("inclui", "dou", ""))
	}
	for _, t := range r.Include.DOUTipos {
		errs = append(errs, add("dou_tipo", t, ""))
	}
	for _, k := range r.Keywords {
		errs = append(errs, add("palavra", k, ""))
	}
	for _, e := range r.Include.Eventos {
		errs = append(errs, add("evento", e, ""))
	}
	if err := errors.Join(errs...); err != nil {
		return f, err
	}
	return f, tx.Commit()
}
