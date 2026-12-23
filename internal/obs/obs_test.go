package obs

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSetupServesMetrics(t *testing.T) {
	ctx := context.Background()
	p, err := Setup(ctx, Config{ServiceName: "haytham-orchestrator", ServiceVersion: "test"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Shutdown(ctx) })

	if err := p.ObserveActiveRuns(func(context.Context) int64 { return 3 }); err != nil {
		t.Fatal(err)
	}
	done, err := p.ProvisionTimer()
	if err != nil {
		t.Fatal(err)
	}
	done(true)

	rec := httptest.NewRecorder()
	p.MetricsHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("metrics status = %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{"haytham_runs_active", "haytham_provision_duration"} {
		if !strings.Contains(body, want) {
			t.Errorf("metrics output missing %q", want)
		}
	}
	gauge := firstLines(body, "haytham_runs_active")
	if !strings.Contains(gauge, " 3") {
		t.Errorf("active-runs gauge did not report 3:\n%s", gauge)
	}
}

func TestSetupWithoutOTLPHasNoTracerExport(t *testing.T) {
	ctx := context.Background()
	p, err := Setup(ctx, Config{ServiceName: "svc", ServiceVersion: "v"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Shutdown(ctx) })
	if p.tp != nil {
		t.Fatal("tracer provider should be unset without an OTLP endpoint")
	}
}

func firstLines(body, needle string) string {
	var out []string
	for _, l := range strings.Split(body, "\n") {
		if strings.Contains(l, needle) {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}
