package store_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"bacen/features/bacen_fulltext/domain"
	"bacen/features/bacen_fulltext/store"
	"bacen/features/shared/sqlite"
)

// TestPerf_QueueOnRealDB times the queue query on a copy of the real
// database (plan C2: < 200 ms). Run with
//
//	BACEN_PERF_DB=/path/to/copy.db go test ./features/bacen_fulltext/store -run Perf -v
//
// Never point it at the live database: it applies migrations.
func TestPerf_QueueOnRealDB(t *testing.T) {
	path := os.Getenv("BACEN_PERF_DB")
	if path == "" {
		t.Skip("BACEN_PERF_DB not set")
	}
	ctx := context.Background()
	db, err := sqlite.Open(ctx, path)
	require.NoError(t, err)
	defer db.Close()
	st := store.New(db)
	require.NoError(t, st.Migrate(ctx))
	_, err = st.SeedSourcesIfEmpty(ctx, domain.SeedSources())
	require.NoError(t, err)
	srcs, _, err := st.ListSources(ctx)
	require.NoError(t, err)
	p := (&env{}).params(50)
	p.Now = time.Now()
	for _, src := range srcs {
		require.NoError(t, st.EnsureTables(ctx, src))
		require.NoError(t, st.CheckFeedContract(ctx, src))
		start := time.Now()
		items, err := st.Pending(ctx, src, p)
		require.NoError(t, err)
		pend := time.Since(start)
		start = time.Now()
		n, err := st.PendingCount(ctx, src, p)
		require.NoError(t, err)
		cnt := time.Since(start)
		t.Logf("%s: Pending(50)=%d in %v, PendingCount=%d in %v, first=%s tier=%d",
			src.FeedSlug, len(items), pend, n, cnt, items[0].Row.ItemKey, items[0].Tier)
	}
}
