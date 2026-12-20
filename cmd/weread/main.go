// Command weread is a self-hosted e-reader server.
package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/Alanaktion/weread/internal/api"
	"github.com/Alanaktion/weread/internal/config"
	"github.com/Alanaktion/weread/internal/scanner"
	"github.com/Alanaktion/weread/internal/store"
	"github.com/Alanaktion/weread/web"
)

func main() {
	cfg, err := config.Load(os.Args[1:])
	if errors.Is(err, flag.ErrHelp) {
		return
	} else if err != nil {
		slog.Error("config", "err", err)
		os.Exit(2)
	}
	var level slog.Level
	level.UnmarshalText([]byte(cfg.LogLevel))
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))
	if err := run(cfg, log); err != nil {
		log.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run(cfg *config.Config, log *slog.Logger) error {
	if err := os.MkdirAll(cfg.DataDir, 0o755); err != nil {
		return err
	}
	st, err := store.Open(filepath.Join(cfg.DataDir, "weread.db"))
	if err != nil {
		return err
	}
	defer st.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	libs := make([]store.SourceConfig, len(cfg.Libraries))
	for i, l := range cfg.Libraries {
		libs[i] = store.SourceConfig{Path: l.Path, Type: l.Type, Name: l.Name}
	}
	if err := st.SyncSources(ctx, libs); err != nil {
		return err
	}
	if len(cfg.Libraries) == 0 {
		log.Warn("no library configured; set WEREAD_LIBRARY or -library")
	}
	// Older versions pre-rendered cover thumbnails; covers are now served
	// straight from the book files.
	os.RemoveAll(filepath.Join(cfg.DataDir, "covers"))
	sc := &scanner.Scanner{Store: st, Log: log}
	sc.AfterScan = func(context.Context) {
		start := time.Now()
		n, err := st.FillKoDigests(ctx)
		if n > 0 || err != nil {
			log.Info("KOReader digests", "files", n, "took", time.Since(start).Round(time.Millisecond), "err", err)
		}
	}

	go func() {
		sc.ScanAll(ctx)
		if cfg.ScanInterval <= 0 {
			return
		}
		t := time.NewTicker(cfg.ScanInterval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				sc.ScanAll(ctx)
			}
		}
	}()

	srv := &http.Server{
		Addr: cfg.Addr,
		Handler: (&api.Server{
			Store:    st,
			Scanner:  sc,
			CacheDir: filepath.Join(cfg.DataDir, "cache"),
			Web:      web.FS(),
			Log:      log,
			Auth:     cfg.Auth,
		}).Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(shutdown)
	}()
	switch {
	case cfg.Auth.Disabled:
		log.Warn("sign-in is turned off (WEREAD_AUTH=none): anyone who can reach this server has full access")
	default:
		if setup, _ := st.NeedsSetup(ctx); setup {
			log.Warn("no accounts yet: open the web app to create the admin account")
		}
	}
	log.Info("listening", "addr", cfg.Addr, "libraries", cfg.Libraries, "data", cfg.DataDir)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
