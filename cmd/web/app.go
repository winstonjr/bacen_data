package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"bacen/features/bacen_rss/adapter/output/atom"
	"bacen/features/bacen_rss/adapter/output/bcbhttp"
	"bacen/features/bacen_rss/adapter/output/discovery"
	"bacen/features/bacen_rss/adapter/output/history/normativos"
	"bacen/features/bacen_rss/adapter/output/history/ptax"
	"bacen/features/bacen_rss/adapter/output/history/servico"
	"bacen/features/bacen_rss/adapter/output/history/sml"
	"bacen/features/bacen_rss/domain"
	"bacen/features/bacen_rss/port/output"
	"bacen/features/bacen_rss/service"
	"bacen/features/bacen_rss/store"
	bsync "bacen/features/bacen_rss/sync"
	"bacen/features/shared/sqlite"
)

// config holds everything main reads from the environment.
type config struct {
	Addr       string
	DBPath     string
	Tick       time.Duration
	HTTPClient *http.Client // nil = default; tests inject a redirecting transport
	Log        *slog.Logger
}

// app is the wired application.
type app struct {
	db    *sqlite.DB
	store *store.Store
	svc   *service.Service
	sched *bsync.Scheduler
	mux   *http.ServeMux
}

type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }

// build is the composition root: open DB → stores → adapters → services →
// scheduler → routes. Nothing else constructs the feature's dependencies.
func build(ctx context.Context, cfg config) (*app, error) {
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}

	// 1. Databases
	db, err := sqlite.Open(ctx, cfg.DBPath)
	if err != nil {
		return nil, err
	}
	st := store.New(db)
	if err := st.Migrate(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("migrate %s: %w", cfg.DBPath, err)
	}

	// 2. Outbound adapters (one shared, rate-limited client)
	var opts []bcbhttp.Option
	if cfg.HTTPClient != nil {
		opts = append(opts, bcbhttp.WithHTTPClient(cfg.HTTPClient))
	}
	client := bcbhttp.New(domain.DefaultSettings(), opts...)
	history := map[domain.HistoryStrategy]output.HistorySource{
		domain.HistoryNormativosSearch: normativos.New(client),
		domain.HistoryPTAXOlinda:       ptax.New(client, time.Now),
		domain.HistorySMLOlinda:        sml.New(client),
		domain.HistoryServicoList:      servico.NewList(client),
		domain.HistoryServicoAno:       servico.NewYear(client),
	}

	// 3. Services
	svc := service.New(service.Deps{
		Registry: st, Settings: st, Tables: st, Items: st, State: st, Runs: st, Status: st,
		Fetcher: atom.NewFetcher(client), Index: discovery.New(client), History: history,
		Clock: realClock{}, Log: cfg.Log,
	})

	// 4. Background job
	sched := bsync.New(svc, bsync.Config{Tick: cfg.Tick, Configure: client.Configure, Log: cfg.Log})

	// 5. Routes
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	registerRoutes(mux, svc)

	return &app{db: db, store: st, svc: svc, sched: sched, mux: mux}, nil
}

func (a *app) Close() error { return a.db.Close() }
