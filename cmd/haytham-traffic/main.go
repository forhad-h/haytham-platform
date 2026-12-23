// Command haytham-traffic is the background traffic agent that runs inside a range (Plan 12). The
// orchestrator starts one per traffic profile and passes the profile in $HAYTHAM_TRAFFIC_CONFIG.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/forhad-h/haytham-platform/internal/traffic"
	"github.com/forhad-h/haytham-platform/internal/version"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "version" {
		fmt.Println(version.String())
		return
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(log); err != nil {
		log.Error("traffic agent stopped", "error", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	raw := os.Getenv(traffic.ConfigEnv)
	if raw == "" {
		return errors.New(traffic.ConfigEnv + " is not set")
	}
	var cfg traffic.Config
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return fmt.Errorf("%s: %w", traffic.ConfigEnv, err)
	}
	a, err := traffic.New(cfg, log)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log.Info("traffic agent started", "profile", cfg.Profile.Name, "target", cfg.BaseURL,
		"users", cfg.Profile.Users, "rate_per_minute", cfg.Profile.RatePerMinute, "version", version.String())
	return a.Run(ctx)
}
