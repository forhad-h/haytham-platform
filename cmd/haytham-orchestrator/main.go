// Command haytham-orchestrator runs the Ibn al-Haytham range orchestration API.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"

	"github.com/forhad-h/haytham-platform/internal/api"
	"github.com/forhad-h/haytham-platform/internal/orchestrator"
	"github.com/forhad-h/haytham-platform/internal/rangeprov"
	"github.com/forhad-h/haytham-platform/internal/scenario"
	"github.com/forhad-h/haytham-platform/internal/store"
	"github.com/forhad-h/haytham-platform/internal/store/postgres"
	"github.com/forhad-h/haytham-platform/internal/version"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: haytham-orchestrator <serve|version> [flags]")
	}
	switch args[0] {
	case "version":
		fmt.Println(version.String())
		return nil
	case "serve":
		return serve(args[1:])
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func serve(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	addr := fs.String("addr", envOr("HAYTHAM_ADDR", ":8080"), "listen address")
	scenariosDir := fs.String("scenarios", envOr("HAYTHAM_SCENARIOS", "scenarios"), "directory of scenario definitions")
	kubeconfig := fs.String("kubeconfig", "", "path to a kubeconfig (default: $KUBECONFIG, ~/.kube/config, then in-cluster)")
	databaseURL := fs.String("database-url", os.Getenv("DATABASE_URL"), "Postgres URL; runs are kept in memory when empty")
	webDir := fs.String("web-dir", os.Getenv("HAYTHAM_WEB_DIR"), "directory of the exported dashboard (web/out) to serve at /; empty serves only the API")
	corsOrigin := fs.String("cors-origin", os.Getenv("HAYTHAM_CORS_ORIGIN"), "browser origin allowed to call the API, e.g. http://localhost:3000 for `next dev`")
	gw := rangeprov.DefaultGateway()
	fs.StringVar(&gw.Domain, "access-domain", envOr("HAYTHAM_ACCESS_DOMAIN", gw.Domain), "domain for per-run gateway routes (<run>.<domain>); empty disables routes")
	fs.StringVar(&gw.Scheme, "access-scheme", envOr("HAYTHAM_ACCESS_SCHEME", gw.Scheme), "scheme trainees use to reach the gateway")
	fs.IntVar(&gw.Port, "access-port", gw.Port, "port trainees use to reach the gateway")
	fs.StringVar(&gw.IngressClass, "access-ingress-class", gw.IngressClass, "IngressClass of the access gateway")
	fs.StringVar(&gw.Namespace, "access-namespace", gw.Namespace, "namespace the access gateway runs in")
	if err := fs.Parse(args); err != nil {
		return err
	}

	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	catalog, err := scenario.LoadDir(*scenariosDir)
	if err != nil {
		return fmt.Errorf("load scenarios: %w", err)
	}

	var st store.Store = store.NewMemory()
	if *databaseURL != "" {
		pg, err := postgres.Open(ctx, *databaseURL)
		if err != nil {
			return fmt.Errorf("open database: %w", err)
		}
		defer pg.Close()
		st = pg
	} else {
		log.Warn("DATABASE_URL not set; runs are kept in memory and lost on restart")
	}

	kube, err := kubeClient(*kubeconfig)
	if err != nil {
		return fmt.Errorf("kubernetes client: %w", err)
	}
	prov := rangeprov.New(kube, log)
	prov.Gateway = gw
	mgr, err := orchestrator.New(ctx, st, prov, catalog, log)
	if err != nil {
		return err
	}
	mgr.Gateway = gw
	defer mgr.Close()

	httpSrv := &http.Server{
		Addr:              *addr,
		Handler:           api.New(log, mgr, api.Options{WebDir: *webDir, CORSOrigin: *corsOrigin}),
		ReadHeaderTimeout: 10 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Info("orchestrator listening", "addr", *addr, "version", version.String())
		errCh <- httpSrv.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		log.Info("shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		return httpSrv.Shutdown(shutdownCtx)
	}
}

func kubeClient(path string) (kubernetes.Interface, error) {
	rules := clientcmd.NewDefaultClientConfigLoadingRules()
	if path != "" {
		rules.ExplicitPath = path
	}
	cfg, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(rules, &clientcmd.ConfigOverrides{}).ClientConfig()
	if err != nil {
		return nil, err
	}
	return kubernetes.NewForConfig(cfg)
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
