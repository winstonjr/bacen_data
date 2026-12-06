// Package input declares the use cases of the bacen_rss feature.
package input

import (
	"context"

	"bacen/features/bacen_rss/domain"
)

// Snapshot is the registry view the scheduler works from on each tick.
type Snapshot struct {
	Feeds    []domain.Feed               // active, valid feeds with tables and state ensured
	States   map[string]domain.FeedState // by slug
	Settings domain.Settings
}

// Sync is the background-job use case (`bacen_rss_sync`).
type Sync interface {
	// Bootstrap seeds the registry and settings into an empty database (S01, S02).
	Bootstrap(ctx context.Context) error
	// SyncRegistry reloads registry and settings and prepares tables/state for
	// active feeds (S03, S04, S05).
	SyncRegistry(ctx context.Context) (Snapshot, error)
	// PollFeed ingests one feed's Atom window (S15–S23).
	PollFeed(ctx context.Context, f domain.Feed) error
	// BackfillFeed loads a feed's history newest → oldest, resuming from its cursor (S07–S14).
	BackfillFeed(ctx context.Context, f domain.Feed) error
	// DiscoverFeeds compares BCB's index page with the registry (S30, S31).
	DiscoverFeeds(ctx context.Context) error
}

// Status is the read use case behind /bko/feeds (S32).
type Status interface {
	ListStatus(ctx context.Context) ([]domain.FeedStatus, error)
	LatestSummary(ctx context.Context, slug string) (domain.FeedStatus, error)
}
