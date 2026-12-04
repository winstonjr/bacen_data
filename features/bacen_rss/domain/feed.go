// Package domain holds the pure business rules of the BACEN RSS raw-ingestion
// feature. It must not import database, HTTP, templ or other project packages.
package domain

import (
	"errors"
	"fmt"
	"regexp"
	"time"
)

// FeedKind distinguishes publications (one entry per document) from
// snapshots (entries that report the latest value of a series).
type FeedKind string

const (
	KindPublication FeedKind = "publication"
	KindSnapshot    FeedKind = "snapshot"
)

// KeyRule tells how an Atom entry is turned into an ItemKey (spec §5.3).
type KeyRule string

const (
	// KeyNumericSuffix uses the numeric suffix of the Atom <id> ("sitefeeds_21337" -> "21337").
	KeyNumericSuffix KeyRule = "numeric_suffix"
	// KeySeriesTimestamp uses "<series>@<UTC timestamp>", the series being the
	// Atom <id> suffix after "INDICADOR_CAMBIO_" (cambio).
	KeySeriesTimestamp KeyRule = "series_timestamp"
	// KeyTitlePairDate uses "<pair from title>@<date>" (sml).
	KeyTitlePairDate KeyRule = "title_pair_date"
)

// HistoryStrategy names the source used to backfill a feed's history.
type HistoryStrategy string

const (
	HistoryNone             HistoryStrategy = "none"
	HistoryNormativosSearch HistoryStrategy = "normativos_search"
	HistoryServicoList      HistoryStrategy = "servico_list"
	HistoryPTAXOlinda       HistoryStrategy = "ptax_olinda"
	HistorySMLOlinda        HistoryStrategy = "sml_olinda"
	HistoryServicoAno       HistoryStrategy = "servico_ano"
)

// Feed is one entry of the registry (the `feeds` table).
type Feed struct {
	Slug            string
	Name            string
	Category        string
	Kind            FeedKind
	KeyRule         KeyRule
	URL             string // absolute, exactly as published (incl. ?ano=)
	TableName       string
	HistoryStrategy HistoryStrategy
	PollInterval    time.Duration // 0 = use the global setting
	Active          bool
}

var (
	slugRe      = regexp.MustCompile(`^[a-z0-9_]+$`)
	tableNameRe = regexp.MustCompile(`^rss_[a-z0-9_]+$`)
)

// ErrInvalidTableName is returned when a registry table name is unsafe to
// interpolate into DDL.
var ErrInvalidTableName = errors.New("invalid_table_name")

// ValidateTableName guards every per-feed DDL statement (S05).
func ValidateTableName(name string) error {
	if !tableNameRe.MatchString(name) {
		return fmt.Errorf("%w: %q", ErrInvalidTableName, name)
	}
	return nil
}

// TableNameFor returns the conventional table name for a slug.
func TableNameFor(slug string) string { return "rss_" + slug }

// Validate checks a registry row before the feature acts on it.
func (f Feed) Validate() error {
	var errs []error
	if !slugRe.MatchString(f.Slug) {
		errs = append(errs, fmt.Errorf("invalid slug %q", f.Slug))
	}
	if err := ValidateTableName(f.TableName); err != nil {
		errs = append(errs, err)
	}
	switch f.Kind {
	case KindPublication, KindSnapshot:
	default:
		errs = append(errs, fmt.Errorf("unknown kind %q", f.Kind))
	}
	switch f.KeyRule {
	case KeyNumericSuffix, KeySeriesTimestamp, KeyTitlePairDate:
	default:
		errs = append(errs, fmt.Errorf("unknown key_rule %q", f.KeyRule))
	}
	if f.URL == "" {
		errs = append(errs, errors.New("empty feed_url"))
	}
	if f.HistoryStrategy == "" {
		errs = append(errs, errors.New("empty history_strategy"))
	}
	if f.PollInterval < 0 {
		errs = append(errs, errors.New("negative poll interval"))
	}
	return errors.Join(errs...)
}
