// Command coreshift-crypt is a small service for the owner of a Remnawave
// panel: it hands the users coreshift://crypt/… links (a page for them and an
// API for a bot). See docs/crypt-links.md.
//
// It reads CRYPT_* variables (see internal/cryptsvc/config.go), keeps no data
// and has no secret of CoreShift: it encrypts with the public key.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"coreshift/engine/internal/cryptsvc"
)

func main() {
	cfg, err := cryptsvc.LoadConfig(os.Getenv)
	if err != nil {
		fmt.Fprintln(os.Stderr, "coreshift-crypt:", err)
		os.Exit(2)
	}
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	srv := cryptsvc.NewServer(cfg, cryptsvc.NewPanel(cfg.PanelURL, cfg.PanelToken, cfg.PanelTimeout), logger)
	hs := &http.Server{
		Addr:              cfg.Listen,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      20 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
		// The server's own error lines can hold request details.
		ErrorLog: log.New(io.Discard, "", 0),
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	errc := make(chan error, 1)
	go func() { errc <- hs.ListenAndServe() }()
	logger.Log(context.Background(), slog.LevelInfo, "started", "listen", cfg.Listen, "api", cfg.BotToken != "")
	select {
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server stopped", "err", err)
			os.Exit(1)
		}
	case <-ctx.Done():
		sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := hs.Shutdown(sctx); err != nil {
			logger.Error("shutdown", "err", err)
		}
		logger.Log(context.Background(), slog.LevelInfo, "stopped")
	}
}
