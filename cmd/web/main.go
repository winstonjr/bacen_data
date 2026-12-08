// Command web is the composition root: it opens the databases, wires stores,
// services and adapters, starts background jobs and registers HTTP routes.
package main

import (
	appmailer "bacen/features/bacen_app/adapter/output/mailer"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "bko-operador" {
		cfg := config{DBPath: envOr("BACEN_RAW_DB", "./raw_bc_rss.db"), Log: slog.Default(), BaseURL: os.Getenv("APP_BASE_URL")}
		if err := runBkoOperador(context.Background(), cfg, os.Args[2:], os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "bko-operador:", err)
			os.Exit(1)
		}
		return
	}
	if err := run(); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg := config{
		Addr:   envOr("ADDR", ":8080"),
		DBPath: envOr("BACEN_RAW_DB", "./raw_bc_rss.db"),
		Log:    slog.Default(),
		SMTP: appmailer.Config{Host: os.Getenv("SMTP_HOST"), Port: os.Getenv("SMTP_PORT"), User: os.Getenv("SMTP_USER"),
			Pass: os.Getenv("SMTP_PASS"), From: os.Getenv("SMTP_FROM")},
		BaseURL: os.Getenv("APP_BASE_URL"),
	}
	a, err := build(ctx, cfg)
	if err != nil {
		return err
	}
	defer a.Close()

	schedDone := make(chan error, 1)
	go func() { schedDone <- a.sched.Run(ctx) }()
	ftDone := make(chan error, 1)
	go func() { ftDone <- a.ftSched.Run(ctx) }()
	cadDone := make(chan error, 1)
	go func() { cadDone <- a.cadSched.Run(ctx) }()
	douDone := make(chan error, 1)
	go func() { douDone <- a.douSched.Run(ctx) }()
	appDone := make(chan error, 1)
	go func() { appDone <- a.appSched.Run(ctx) }()
	refDone := make(chan error, 1)
	go func() { refDone <- a.refSched.Run(ctx) }()

	srv := &http.Server{Addr: cfg.Addr, Handler: a.handler, ReadHeaderTimeout: 10 * time.Second}
	httpErr := make(chan error, 1)
	go func() {
		slog.Info("http server listening", "addr", cfg.Addr, "db", cfg.DBPath)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			httpErr <- err
		}
		close(httpErr)
	}()

	var runErr error
	schedFinished := false
	select {
	case err := <-httpErr:
		runErr = err
	case err := <-schedDone: // bootstrap failed, or ctx was cancelled
		runErr, schedFinished = err, true
	case <-ctx.Done():
	}

	slog.Info("shutting down")
	stop() // cancels the scheduler; in-flight work resumes from cursors next start
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil && runErr == nil {
		runErr = err
	}
	if !schedFinished {
		if err := <-schedDone; err != nil && runErr == nil {
			runErr = err
		}
	}
	if err := <-ftDone; err != nil && runErr == nil { // returns once ctx is cancelled
		runErr = err
	}
	if err := <-cadDone; err != nil && runErr == nil {
		runErr = err
	}
	if err := <-douDone; err != nil && runErr == nil {
		runErr = err
	}
	if err := <-appDone; err != nil && runErr == nil {
		runErr = err
	}
	if err := <-refDone; err != nil && runErr == nil {
		runErr = err
	}
	return runErr
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
