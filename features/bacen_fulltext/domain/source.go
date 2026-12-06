// Package domain holds the pure rules of the bacen_fulltext feature: which
// endpoint serves a document type, how documents are hashed and versioned,
// which PDF to keep, queue priority, retry backoff and the change-feed walk.
package domain

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var (
	docTableRe  = regexp.MustCompile(`^ft_[a-z0-9_]+$`)
	feedTableRe = regexp.MustCompile(`^rss_[a-z0-9_]+$`)
)

// ErrInvalidTableName is returned for table names that could be used for SQL
// injection or that point outside the feature's namespace.
var ErrInvalidTableName = errors.New("invalid table name")

// Tier rules (spec §4.1).
const (
	TierRuleDepartments = "departments" // tier 1 for priority departments, else tier 3
	tierRuleFixedPrefix = "fixed:"      // e.g. "fixed:2"
)

// Queue tiers, lowest first (spec §4.1).
const (
	TierChanged  = 0
	TierPriority = 1
	TierFixed    = 2
	TierRest     = 3
	TierRefresh  = 4 // blind safety-net refresh, only when refresh_days > 0
)

// Source is one row of ft_sources: a bacen_rss feed whose documents get full text.
type Source struct {
	FeedSlug  string
	FeedTable string // rss_* table owned by bacen_rss, read only
	DocTable  string // ft_<slug>
	FileTable string // ft_<slug>_files
	TierRule  string
	Refresh   bool // periodic safety-net refresh applies (normativos)
	Active    bool
}

// ValidateTableName accepts only ft_[a-z0-9_]+ names.
func ValidateTableName(name string) error {
	if !docTableRe.MatchString(name) {
		return fmt.Errorf("%w: %q", ErrInvalidTableName, name)
	}
	return nil
}

// Validate checks every table name and the tier rule.
func (s Source) Validate() error {
	if s.FeedSlug == "" {
		return errors.New("source: empty feed_slug")
	}
	if !feedTableRe.MatchString(s.FeedTable) {
		return fmt.Errorf("%w: feed table %q", ErrInvalidTableName, s.FeedTable)
	}
	if err := ValidateTableName(s.DocTable); err != nil {
		return err
	}
	if err := ValidateTableName(s.FileTable); err != nil {
		return err
	}
	if _, err := s.fixedTier(); err != nil {
		return err
	}
	return nil
}

// fixedTier returns the tier of a "fixed:N" rule, or -1 for "departments".
func (s Source) fixedTier() (int, error) {
	if s.TierRule == TierRuleDepartments {
		return -1, nil
	}
	if n, ok := strings.CutPrefix(s.TierRule, tierRuleFixedPrefix); ok {
		t, err := strconv.Atoi(n)
		if err == nil && t >= TierPriority && t <= TierRest {
			return t, nil
		}
	}
	return 0, fmt.Errorf("source %s: invalid tier_rule %q", s.FeedSlug, s.TierRule)
}

// SeedSources is what an empty ft_sources table gets (spec §5.1).
func SeedSources() []Source {
	return []Source{
		{
			FeedSlug: "atosecomunicados", FeedTable: "rss_atosecomunicados",
			DocTable: "ft_atosecomunicados", FileTable: "ft_atosecomunicados_files",
			TierRule: TierRuleDepartments, Refresh: false, Active: true,
		},
		{
			FeedSlug: "normativos", FeedTable: "rss_normativos",
			DocTable: "ft_normativos", FileTable: "ft_normativos_files",
			TierRule: tierRuleFixedPrefix + strconv.Itoa(TierFixed), Refresh: true, Active: true,
		},
	}
}
