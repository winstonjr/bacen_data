package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"bacen/features/bacen_fulltext/domain"
	"bacen/features/bacen_fulltext/port/output"
)

// pendingSQL builds the shared FROM/WHERE of the queue (spec §4.1) and the
// tier expression (spec §4.1, domain.Tier). A document is pending when its
// feed row is current and
//   - it has no ft_state row, or
//   - it changed (status 'changed' or a new feed-row version) or failed, and
//     its next_attempt_at has passed, or
//   - refresh_days > 0 and it was fetched before the cut-off (tier 4, not
//     for revoked documents).
func pendingSQL(src domain.Source, p output.QueueParams) (q pendingQuery, err error) {
	feed, doc, _, err := tables(src)
	if err != nil {
		return q, err
	}

	// Tier of a document that is new or failed.
	base := fmt.Sprint(domain.TierRest)
	var tierArgs []any
	switch {
	case src.TierRule != domain.TierRuleDepartments:
		base = fmt.Sprint(domain.Tier(src, domain.DocRef{}, nil))
	case len(p.Priority) > 0:
		ph := strings.TrimSuffix(strings.Repeat("?,", len(p.Priority)), ",")
		base = fmt.Sprintf(`CASE WHEN f.raw_format = 'json' AND json_valid(f.raw) THEN
			(CASE WHEN upper(trim(json_extract(f.raw, '$.ResponsavelOWSText'))) IN (%s) THEN %d ELSE %d END)
			ELSE %d END`, ph, domain.TierPriority, domain.TierRest, domain.TierRest)
		for _, d := range p.Priority {
			tierArgs = append(tierArgs, strings.ToUpper(strings.TrimSpace(d)))
		}
	}
	q.tier = fmt.Sprintf(`CASE
		WHEN st.item_key IS NOT NULL AND (st.status = 'changed' OR st.source_content_hash <> f.content_hash) THEN %d
		WHEN st.status IN ('done','pdf_only') THEN %d
		ELSE %s END`, domain.TierChanged, domain.TierRefresh, base)

	now := ts(p.Now)
	from := fmt.Sprintf(`FROM %s f
		LEFT JOIN ft_state st ON st.feed_slug = ? AND st.item_key = f.item_key
		WHERE f.version_status = 'current' AND (
			st.item_key IS NULL
			OR ((st.status IN ('changed','not_found','error','id_mismatch') OR st.source_content_hash <> f.content_hash)
				AND (st.next_attempt_at IS NULL OR st.next_attempt_at <= ?))`, feed)
	args := []any{src.FeedSlug, now}

	if p.RefreshDays > 0 && src.Refresh {
		cutoff := ts(p.Now.Add(-time.Duration(p.RefreshDays) * 24 * time.Hour))
		from += fmt.Sprintf(`
			OR (st.status IN ('done','pdf_only') AND st.source_content_hash = f.content_hash
				AND st.last_fetched_at <= ?
				AND NOT EXISTS (SELECT 1 FROM %s d WHERE d.item_key = f.item_key
					AND d.version_status = 'current' AND d.revogado = 1))`, doc)
		args = append(args, cutoff)
	}
	from += `)`
	q.from, q.fromArgs, q.tierArgs = from, args, tierArgs
	return q, nil
}

// pendingQuery is the queue SQL split into its SELECT-list tier expression
// and its FROM/WHERE clause, each with its own arguments.
type pendingQuery struct {
	tier     string
	tierArgs []any
	from     string
	fromArgs []any
}

// Pending implements output.Queue (S03–S06, S16, S23). It reads through the
// read-only pool.
func (s *Store) Pending(ctx context.Context, src domain.Source, p output.QueueParams) ([]output.QueueItem, error) {
	if p.Limit <= 0 {
		return nil, nil
	}
	pq, err := pendingSQL(src, p)
	if err != nil {
		return nil, err
	}
	q := `SELECT f.item_key, f.content_hash, f.raw_format, f.raw, COALESCE(f.link, ''), f.published_at, ` + pq.tier + ` AS tier
		` + pq.from + ` ORDER BY tier, f.published_at DESC, f.item_key DESC LIMIT ?`
	args := append(append(append([]any{}, pq.tierArgs...), pq.fromArgs...), p.Limit)
	rows, err := s.r.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("pending %s: %w", src.FeedSlug, err)
	}
	defer rows.Close()

	var out []output.QueueItem
	for rows.Next() {
		var it output.QueueItem
		var pub sql.NullString
		if err := rows.Scan(&it.Row.ItemKey, &it.Row.ContentHash, &it.Row.RawFormat, &it.Row.Raw,
			&it.Row.Link, &pub, &it.Tier); err != nil {
			return nil, err
		}
		it.Row.PublishedAt = parseTS(pub)
		it.Changed = it.Tier == domain.TierChanged
		out = append(out, it)
	}
	return out, rows.Err()
}

// PendingCount implements output.Queue.
func (s *Store) PendingCount(ctx context.Context, src domain.Source, p output.QueueParams) (int, error) {
	pq, err := pendingSQL(src, p)
	if err != nil {
		return 0, err
	}
	var n int
	err = s.r.QueryRowContext(ctx, `SELECT COUNT(*) `+pq.from, pq.fromArgs...).Scan(&n)
	return n, err
}
