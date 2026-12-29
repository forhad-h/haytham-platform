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
	"strings"
	"syscall"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.temporal.io/sdk/client"
	tlog "go.temporal.io/sdk/log"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"

	"github.com/forhad-h/haytham-platform/internal/api"
	"github.com/forhad-h/haytham-platform/internal/atomics"
	"github.com/forhad-h/haytham-platform/internal/console"
	"github.com/forhad-h/haytham-platform/internal/emulation"
	"github.com/forhad-h/haytham-platform/internal/identity"
	"github.com/forhad-h/haytham-platform/internal/obs"
	"github.com/forhad-h/haytham-platform/internal/orchestrator"
	"github.com/forhad-h/haytham-platform/internal/playbook"
	"github.com/forhad-h/haytham-platform/internal/policy"
	"github.com/forhad-h/haytham-platform/internal/rangeprov"
	"github.com/forhad-h/haytham-platform/internal/runflow"
	"github.com/forhad-h/haytham-platform/internal/scenario"
	"github.com/forhad-h/haytham-platform/internal/scoring"
	"github.com/forhad-h/haytham-platform/internal/store"
	"github.com/forhad-h/haytham-platform/internal/store/postgres"
	"github.com/forhad-h/haytham-platform/internal/telemetry"
	"github.com/forhad-h/haytham-platform/internal/terminal"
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
		return errors.New("usage: haytham-orchestrator <serve|bench|version> [flags]")
	}
	switch args[0] {
	case "version":
		fmt.Println(version.String())
		return nil
	case "serve":
		return serve(args[1:])
	case "bench":
		return benchCmd(args[1:])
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
	authMode := fs.String("auth", envOr("HAYTHAM_AUTH", "none"), "authentication: none (everyone is an instructor; dev only) or oidc")
	issuer := fs.String("oidc-issuer", os.Getenv("HAYTHAM_OIDC_ISSUER"), "OIDC issuer URL, e.g. http://localhost:8180/realms/haytham")
	audience := fs.String("oidc-audience", envOr("HAYTHAM_OIDC_AUDIENCE", "haytham-api"), "audience API tokens must carry")
	webClient := fs.String("oidc-web-client", envOr("HAYTHAM_OIDC_WEB_CLIENT", "haytham-web"), "public OIDC client the dashboard logs in with")
	temporalAddr := fs.String("temporal-address", os.Getenv("HAYTHAM_TEMPORAL_ADDRESS"), "Temporal frontend (host:port) for the durable run lifecycle; empty runs it in process (dev only)")
	temporalNS := fs.String("temporal-namespace", envOr("HAYTHAM_TEMPORAL_NAMESPACE", "default"), "Temporal namespace")
	policyEngine := fs.String("policy-engine", envOr("HAYTHAM_POLICY_ENGINE", string(rangeprov.PolicyKubernetes)), "range isolation objects: kubernetes (NetworkPolicy) or cilium (CiliumNetworkPolicy, adds FQDN egress)")
	attackerImage := fs.String("attacker-image", envOr("HAYTHAM_ATTACKER_IMAGE", "docker.io/nicolaka/netshoot:v0.13"), "image of the per-range attacker box behind the browser terminal; empty turns the terminal off")
	trafficImage := fs.String("traffic-image", envOr("HAYTHAM_TRAFFIC_IMAGE", ""), "image of the background traffic agent (haytham-traffic); empty skips scenarios' traffic profiles")
	calderaImage := fs.String("caldera-image", envOr("HAYTHAM_CALDERA_IMAGE", ""), "image of the per-range MITRE Caldera server for scenarios with emulation, e.g. ghcr.io/mitre/caldera:5.2.0; empty turns emulation off")
	prepull := fs.Bool("prepull", envOr("HAYTHAM_PREPULL", "") == "true", "keep every catalog image on every node with a pre-pull DaemonSet in namespace "+rangeprov.PrepullNamespace)
	auditDir := fs.String("audit-dir", envOr("HAYTHAM_AUDIT_DIR", "data/terminal-audit"), "directory for terminal session audit logs")
	otlpEndpoint := fs.String("otlp-endpoint", envOr("OTEL_EXPORTER_OTLP_ENDPOINT", ""), "OTLP/gRPC collector host:port for platform traces (for example al-Idrisi's Collector); empty keeps metrics on /metrics only")
	otlpInsecure := fs.Bool("otlp-insecure", envOr("HAYTHAM_OTLP_INSECURE", "") == "true", "send OTLP over plaintext gRPC (dev collectors without TLS)")
	imageAllow := fs.String("image-allow", os.Getenv("HAYTHAM_IMAGE_ALLOW"), "comma-separated registry/repository prefixes a scenario's images must match (for example ghcr.io/forhad-h/,docker.io/library/); empty allows any registry and only warns on unpinned images")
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

	// Platform observability (Plan 14): metrics on /metrics, and traces to an OTLP collector (for
	// example al-Idrisi's) when --otlp-endpoint is set.
	obsProvider, err := obs.Setup(ctx, obs.Config{
		ServiceName: "haytham-orchestrator", ServiceVersion: version.String(),
		OTLPEndpoint: *otlpEndpoint, OTLPInsecure: *otlpInsecure,
	})
	if err != nil {
		return fmt.Errorf("observability: %w", err)
	}
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := obsProvider.Shutdown(shutdownCtx); err != nil {
			log.Warn("observability shutdown", "err", err)
		}
	}()
	if *otlpEndpoint != "" {
		log.Info("exporting traces to OTLP collector", "endpoint", *otlpEndpoint)
	}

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

	var auth api.Auth
	switch *authMode {
	case "none":
		log.Warn("authentication is off: every caller is an instructor (--auth=oidc for real use)")
	case "oidc":
		if *issuer == "" {
			return errors.New("--auth=oidc needs --oidc-issuer")
		}
		v, err := identity.NewOIDC(ctx, *issuer, *audience, 2*time.Minute, log)
		if err != nil {
			return err
		}
		auth = api.Auth{Verifier: v, Issuer: *issuer, ClientID: *webClient}
	default:
		return fmt.Errorf("--auth must be none or oidc, not %q", *authMode)
	}

	kubeCfg, err := kubeConfig(*kubeconfig)
	if err != nil {
		return fmt.Errorf("kubernetes client: %w", err)
	}
	kube, err := kubernetes.NewForConfig(kubeCfg)
	if err != nil {
		return fmt.Errorf("kubernetes client: %w", err)
	}
	prov := rangeprov.New(kube, log)
	prov.Gateway = gw
	prov.AttackerImage = *attackerImage
	prov.TrafficImage = *trafficImage
	prov.CalderaImage = *calderaImage
	var term *api.Terminal
	if *attackerImage != "" {
		term = &api.Terminal{Exec: &terminal.Kube{Client: kube, Config: kubeCfg}, Audit: &terminal.Audit{Dir: *auditDir}}
	}
	exec := &emulation.Kube{Client: kube, Config: kubeCfg}
	var emu api.Emulator
	if *calderaImage != "" {
		emu = &emulation.Caldera{Exec: exec}
	}
	atomicCatalogue, err := atomics.Load()
	if err != nil {
		return fmt.Errorf("load atomics catalogue: %w", err)
	}
	atomicRunner := &atomics.Runner{Exec: exec, Catalogue: atomicCatalogue}
	atomicSvc := &api.AtomicService{Catalogue: atomicCatalogue, AtomicRunner: atomicRunner}
	playbookCatalogue, err := playbook.Load(atomicCatalogue)
	if err != nil {
		return fmt.Errorf("load playbook catalogue: %w", err)
	}
	var playbookEmu playbook.Emulator
	if c, ok := emu.(*emulation.Caldera); ok {
		playbookEmu = c
	}
	playbookSvc := &api.PlaybookService{Catalogue: playbookCatalogue, PlaybookRunner: &playbook.Runner{Atomics: atomicRunner, Emulator: playbookEmu}}
	// Range telemetry (Plan 18): events go to Postgres when a database is configured, otherwise to an
	// in-memory ring buffer so the dashboard still works. A deployment can Tee in al-Idrisi's Kafka
	// ingestion or Ibn Majid's streaming here without touching collectors.
	var eventSink telemetry.Sink
	var eventQuerier telemetry.Querier
	if pg, ok := st.(*postgres.Store); ok {
		ps := telemetry.NewPostgresSink(pg.Pool())
		eventSink, eventQuerier = ps, ps
	} else {
		mem := telemetry.NewMemorySink(0)
		eventSink, eventQuerier = mem, mem
	}
	telemetrySvc := &api.Telemetry{Sink: eventSink, Querier: eventQuerier, Collector: &telemetry.HostCollector{Exec: exec}}
	// Real-time scoring (Plan 20): reads events and detections, writes scoring_components and runs.score.
	var components scoring.ComponentWriter = scoring.NopComponentWriter{}
	var detections scoring.DetectionReader = scoring.NoDetections{}
	if pg, ok := st.(*postgres.Store); ok {
		ss := scoring.NewPostgresStore(pg.Pool())
		components, detections = ss, ss
	}
	scoringSvc := &api.Scoring{
		Engine: scoring.Default(), Store: st, Events: eventQuerier,
		Detections: detections, Components: components, Sink: eventSink,
	}
	// ATT&CK coverage (Plan 22): reads events and names techniques from the atomics catalogue.
	coverageSvc := &api.Coverage{Events: eventQuerier, Catalogue: atomicCatalogue}
	// The dynamic client creates CiliumNetworkPolicies and KubeVirt VMs.
	if prov.Dynamic, err = dynamic.NewForConfig(kubeCfg); err != nil {
		return fmt.Errorf("kubernetes dynamic client: %w", err)
	}
	vnc, err := console.NewKubeVirt(kubeCfg)
	if err != nil {
		return fmt.Errorf("vnc dialer: %w", err)
	}
	if *prepull {
		images := rangeprov.CatalogImages(catalog.List(), *attackerImage, *trafficImage, *calderaImage)
		if err := prov.EnsurePrepull(ctx, images, rangeprov.DefaultPrepullBusybox, rangeprov.DefaultPrepullPause); err != nil {
			log.Error("image pre-pull not applied; ranges will pull on start", "error", err)
		}
	}
	switch rangeprov.PolicyEngine(*policyEngine) {
	case rangeprov.PolicyKubernetes:
	case rangeprov.PolicyCilium:
		prov.Policies = rangeprov.PolicyCilium
	default:
		return fmt.Errorf("--policy-engine must be kubernetes or cilium, not %q", *policyEngine)
	}

	var runs api.Runs
	if *temporalAddr == "" {
		log.Warn("no --temporal-address: runs live in this process and a restart strands those that are starting")
		mgr, err := orchestrator.New(ctx, st, prov, catalog, log)
		if err != nil {
			return err
		}
		defer mgr.Close()
		mgr.Gateway = gw
		// Time range provisioning into the platform's duration histogram (Plan 14).
		mgr.ProvisionObserver = func() func(ok bool) {
			stop, err := obsProvider.ProvisionTimer()
			if err != nil {
				log.Warn("provision timer", "err", err)
				return func(bool) {}
			}
			return stop
		}
		runs = mgr
	} else {
		tc, err := dialTemporal(ctx, *temporalAddr, *temporalNS, log)
		if err != nil {
			return err
		}
		defer tc.Close()
		mgr, err := runflow.NewManager(ctx, tc, st, catalog, log)
		if err != nil {
			return err
		}
		mgr.Gateway = gw
		w := runflow.NewWorker(tc, runflow.TaskQueue, &runflow.Activities{Store: st, Ranges: prov, Catalog: catalog, Metrics: obsProvider.RecordProvision})
		if err := w.Start(); err != nil {
			return fmt.Errorf("start temporal worker: %w", err)
		}
		defer w.Stop()
		log.Info("durable run lifecycle on temporal", "address", *temporalAddr, "namespace", *temporalNS)
		runs = mgr
	}

	if err := obsProvider.ObserveActiveRuns(func(ctx context.Context) int64 {
		list, err := runs.List(ctx)
		if err != nil {
			return 0
		}
		var active int64
		for _, r := range list {
			if r.Status == store.StatusPending || r.Status == store.StatusRunning || r.Status == store.StatusPaused {
				active++
			}
		}
		return active
	}); err != nil {
		return fmt.Errorf("active-runs metric: %w", err)
	}

	apiHandler := api.New(log, runs, st, api.Options{WebDir: *webDir, CORSOrigin: *corsOrigin, Auth: auth, Terminal: term, VNC: vnc, Emulator: emu, Atomics: atomicSvc, Playbooks: playbookSvc, Telemetry: telemetrySvc, Scoring: scoringSvc, Coverage: coverageSvc, ImagePolicy: policy.ImagePolicy{Allow: splitList(*imageAllow)}})
	// /metrics is scraped directly; every other route is traced and request-metered via OpenTelemetry.
	top := http.NewServeMux()
	top.Handle("GET /metrics", obsProvider.MetricsHandler())
	top.Handle("/", otelhttp.NewHandler(apiHandler, "haytham", otelhttp.WithMeterProvider(otel.GetMeterProvider())))
	httpSrv := &http.Server{
		Addr:              *addr,
		Handler:           top,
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

// dialTemporal connects to Temporal, retrying for a minute so the orchestrator can start beside it.
func dialTemporal(ctx context.Context, addr, namespace string, log *slog.Logger) (client.Client, error) {
	deadline := time.Now().Add(time.Minute)
	for {
		c, err := client.DialContext(ctx, client.Options{HostPort: addr, Namespace: namespace, Logger: tlog.NewStructuredLogger(log)})
		if err == nil {
			return c, nil
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("connect to temporal at %s: %w", addr, err)
		}
		log.Warn("waiting for temporal", "address", addr, "err", err)
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}

func kubeConfig(path string) (*rest.Config, error) {
	rules := clientcmd.NewDefaultClientConfigLoadingRules()
	if path != "" {
		rules.ExplicitPath = path
	}
	cfg, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(rules, &clientcmd.ConfigOverrides{}).ClientConfig()
	if err != nil {
		return nil, err
	}
	// client-go's default of 5 requests per second (burst 10) serialised range creation; ranges create
	// a few dozen objects each and many may start at once (Plan 13).
	cfg.QPS, cfg.Burst = 50, 100
	return cfg, nil
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// splitList parses a comma-separated flag into a trimmed, non-empty list.
func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
