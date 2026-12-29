package main

import (
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/dnsimple/strillone/internal/config"
	xhttp "github.com/dnsimple/strillone/internal/http"
	"github.com/dnsimple/strillone/internal/logging"
	"github.com/dnsimple/strillone/internal/version"
)

func main() {
	logging.SetupDefault()

	slog.Info("Starting", "program", version.Program, "version", version.Version)
	if err := run(); err != nil {
		slog.Error("strillone failed", logging.Err(err))
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	server := &http.Server{
		Addr:        cfg.Addr(),
		Handler:     xhttp.NewServer(cfg.DNSimpleURL, cfg.SlackURL),
		ReadTimeout: 5 * time.Second,
		// The handler answers only after Slack does.
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  2 * time.Minute,
	}

	slog.Info("WebServer listening", "addr", server.Addr)
	return server.ListenAndServe()
}
