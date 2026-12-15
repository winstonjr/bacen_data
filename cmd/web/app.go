package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	appmailer "bacen/features/bacen_app/adapter/output/mailer"
	appservice "bacen/features/bacen_app/service"
	appstore "bacen/features/bacen_app/store"
	appsync "bacen/features/bacen_app/sync"
	cadgovbr "bacen/features/bacen_cadastro/adapter/output/govbr"
	cadolinda "bacen/features/bacen_cadastro/adapter/output/olinda"
	cadunicad "bacen/features/bacen_cadastro/adapter/output/unicad"
	cadwayback "bacen/features/bacen_cadastro/adapter/output/wayback"
	cadparse "bacen/features/bacen_cadastro/parse"
	cadservice "bacen/features/bacen_cadastro/service"
	cadstore "bacen/features/bacen_cadastro/store"
	cadsync "bacen/features/bacen_cadastro/sync"
	doupdf "bacen/features/bacen_dou/adapter/output/pdftext"
	douportal "bacen/features/bacen_dou/adapter/output/portal"
	douservice "bacen/features/bacen_dou/service"
	doustore "bacen/features/bacen_dou/store"
	dousync "bacen/features/bacen_dou/sync"
	ftchangefeed "bacen/features/bacen_fulltext/adapter/output/changefeed"
	ftcontent "bacen/features/bacen_fulltext/adapter/output/content"
	ftpdf "bacen/features/bacen_fulltext/adapter/output/pdf"
	ftservice "bacen/features/bacen_fulltext/service"
	ftstore "bacen/features/bacen_fulltext/store"
	ftsync "bacen/features/bacen_fulltext/sync"
	refservice "bacen/features/bacen_refined/service"
	refstore "bacen/features/bacen_refined/store"
	refsync "bacen/features/bacen_refined/sync"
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
	painelservice "bacen/features/bko_painel/service"
	"bacen/features/shared/sqlite"
)

// config holds everything main reads from the environment.
type config struct {
	Addr          string
	DBPath        string
	Tick          time.Duration    // bacen_rss scheduler tick (0 = default)
	FTTick        time.Duration    // bacen_fulltext scheduler tick (0 = ft_settings.tick_sec)
	CadTick       time.Duration    // bacen_cadastro scheduler tick (0 = cad_settings.tick_seconds)
	DouTick       time.Duration    // bacen_dou scheduler tick (0 = dou_settings.tick_seconds)
	DouNoWait     bool             // tests: no gap between DOU portal requests
	AppTick       time.Duration    // bacen_app indexer tick (0 = default 5 min)
	SMTP          appmailer.Config // bacen_app e-mail relay; empty Host = e-mail off
	BaseURL       string           // absolute base for links in e-mails (APP_BASE_URL)
	RefTick       time.Duration    // bacen_refined classifier tick (0 = default 5 min)
	HTTPClient    *http.Client     // nil = default; tests inject a redirecting transport
	PainelTimeout time.Duration    // per-source read limit on /bko (0 = 3 s)
	Log           *slog.Logger
}

// app is the wired application.
type app struct {
	db       *sqlite.DB
	store    *store.Store
	svc      *service.Service
	sched    *bsync.Scheduler
	ft       *ftservice.Service
	ftSched  *ftsync.Scheduler
	cad      *cadservice.Service
	cadSched *cadsync.Scheduler
	dou      *douservice.Service
	douSched *dousync.Scheduler
	douPDF   *doupdf.Extractor
	appSvc   *appservice.Service
	appSched *appsync.Scheduler
	ref      *refservice.Service
	refSched *refsync.Scheduler
	client   *bcbhttp.Client // shared by every feature
	mux      *http.ServeMux  // feature routes, unguarded (feature tests use it)
	handler  http.Handler    // what the server serves: mux behind the /bko guard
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
	// bacen_fulltext shares raw_bc_rss.db; it reads the rss_* tables and
	// writes only ft_* tables (its migrations run after bacen_rss's).
	fts := ftstore.New(db)
	if err := fts.Migrate(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("migrate bacen_fulltext %s: %w", cfg.DBPath, err)
	}
	// bacen_cadastro shares the file too and touches only cad_* tables.
	cads := cadstore.New(db)
	if err := cads.Migrate(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("migrate bacen_cadastro %s: %w", cfg.DBPath, err)
	}
	// bacen_dou shares the file, writes only dou_* tables and reads the
	// cad_instituicao view (its migrations run after bacen_cadastro's).
	dous := doustore.New(db)
	if err := dous.Migrate(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("migrate bacen_dou %s: %w", cfg.DBPath, err)
	}
	// bacen_refined shares the file, reads ft_documentos, the cad_* views and
	// dou_eventos, and writes only ref_* tables (after bacen_dou's migrations).
	refs := refstore.New(db)
	if err := refs.Migrate(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("migrate bacen_refined %s: %w", cfg.DBPath, err)
	}
	// bacen_app shares the file, reads only the raw features' views and writes
	// only app_* tables (its migrations run last).
	apps := appstore.New(db)
	if err := apps.Migrate(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("migrate bacen_app %s: %w", cfg.DBPath, err)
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

	// The same client instance serves bacen_fulltext, so the per-host rate
	// limit is shared between both features (bacen_fulltext S24, S25).
	ft, err := ftservice.New(ftservice.Deps{
		Clock: realClock{}, Sources: fts, Settings: fts, Queue: fts, Docs: fts, Changes: fts, Runs: fts, Progress: fts,
		Content: ftcontent.New(client), PDFs: ftpdf.New(client), ChangeFeed: ftchangefeed.New(client),
		Log: cfg.Log, RequestInterval: client.RequestInterval,
	})
	if err != nil {
		_ = db.Close()
		return nil, err
	}

	// bacen_cadastro also uses the same client (K28): www.bcb.gov.br requests
	// share the per-host limit with the other features; Olinda has its own slot.
	unicad := cadunicad.New(client)
	olinda := cadolinda.New(client)
	cad, err := cadservice.New(cadservice.Deps{
		Clock: realClock{}, Sources: cads, Settings: cads, State: cads, Files: cads, IFData: cads, Snapshots: cads,
		Runs: cads, Status: cads, Lister: unicad, Downloader: unicad, Quarters: olinda, Fetcher: olinda,
		Parser: cadparse.Parser{}, CTrab: cads, CTrabPage: cadgovbr.New(client), Wayback: cadwayback.New(client),
		CTrabParser: cadparse.Parser{}, Log: cfg.Log,
	})
	if err != nil {
		_ = db.Close()
		return nil, err
	}

	// bacen_dou: the DOU search portal through the same client (its own host
	// slot) plus its own gap between requests; PDF text by PDFium (WASM).
	portal := douportal.New(client)
	if cfg.DouNoWait {
		portal = portal.WithoutWait()
	}
	douPDF := doupdf.New()
	dou, err := douservice.New(douservice.Deps{
		Clock: realClock{}, Settings: dous, Months: dous, Pages: dous, Runs: dous, Status: dous,
		Portal: portal, Extractor: douPDF, Log: cfg.Log,
	})
	if err != nil {
		_ = db.Close()
		return nil, err
	}

	// bacen_app: the /app frontend over the raw features' views.
	// Accounts and alerts (phase 4): e-mail only through a configured relay.
	appSvc := appservice.New(appservice.Deps{Index: apps, Reader: apps, Feeds: apps, Clock: realClock{}, Log: cfg.Log,
		Accounts: apps, Alerts: apps, Outbox: apps, Teams: apps, Mailer: appmailer.New(cfg.SMTP), BaseURL: cfg.BaseURL,
		IndexHealth: apps})

	// bacen_refined: rule-based events for atos and comunicados.
	ref := refservice.New(refservice.Deps{Repo: refs, Status: refs, Clock: realClock{}, Log: cfg.Log})

	// 4. Background jobs
	sched := bsync.New(svc, bsync.Config{Tick: cfg.Tick, Configure: client.Configure, Log: cfg.Log})
	ftSched := ftsync.New(ft, ftsync.Config{Tick: cfg.FTTick, Log: cfg.Log})
	cadSched := cadsync.New(cad, cadsync.Config{Tick: cfg.CadTick, Log: cfg.Log})
	douSched := dousync.New(dou, dousync.Config{Tick: cfg.DouTick, Log: cfg.Log})
	appSched := appsync.New(appSvc, appsync.Config{Tick: cfg.AppTick, Alerts: appSvc, Log: cfg.Log})
	refSched := refsync.New(ref, refsync.Config{Tick: cfg.RefTick, Log: cfg.Log})

	// 5. Routes
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	// bko_painel: the /bko dashboard over every feature's status port.
	painel := painelservice.New(painelSources(svc, ft, cad, dou, ref, appSvc, time.Now), realClock{}, cfg.PainelTimeout, cfg.Log)
	registerRoutes(mux, svc, ft, cad, dou, appSvc, ref, painel, strings.HasPrefix(cfg.BaseURL, "https://"))

	return &app{db: db, store: st, svc: svc, sched: sched, ft: ft, ftSched: ftSched, cad: cad, cadSched: cadSched,
		dou: dou, douSched: douSched, douPDF: douPDF, appSvc: appSvc, appSched: appSched, ref: ref, refSched: refSched, client: client, mux: mux,
		handler: bkoGuard(mux, appSvc, appSvc)}, nil
}

func (a *app) Close() error {
	_ = a.douPDF.Close()
	return a.db.Close()
}
