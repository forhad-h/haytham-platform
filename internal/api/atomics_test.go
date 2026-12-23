package api

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"testing"

	"github.com/forhad-h/haytham-platform/internal/atomics"
	"github.com/forhad-h/haytham-platform/internal/orchestrator"
	"github.com/forhad-h/haytham-platform/internal/scenario"
	"github.com/forhad-h/haytham-platform/internal/store"
	"github.com/forhad-h/haytham-platform/internal/store/storetest"
)

type fakeAtomicRunner struct{ lastHost, lastAtomic string }

func (f *fakeAtomicRunner) Run(_ context.Context, _, host, atomicID string) (atomics.Result, error) {
	f.lastHost, f.lastAtomic = host, atomicID
	return atomics.Result{Atomic: atomicID, Host: host, ExitCode: 0, Succeeded: true, Output: "ok"}, nil
}

func atomicServer(t *testing.T) (http.Handler, *fakeAtomicRunner, string) {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	sc := storetest.Scenario()
	sc.MitreTechniques = []string{"T1082"}
	st := store.NewMemory()
	m, err := orchestrator.New(context.Background(), st, readyRanges{}, scenario.Catalog{sc.Slug: sc}, log)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	cat, err := atomics.Load()
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeAtomicRunner{}
	srv := New(log, m, st, Options{Atomics: &AtomicService{Catalogue: cat, AtomicRunner: f}})
	team := newTeam(t, st)
	_, body := do(t, srv, http.MethodPost, "/v1/runs", map[string]any{"scenario": sc.Slug, "team_id": team})
	m.Wait()
	return srv, f, body["id"].(string)
}

func TestAtomicsCatalogueAndRun(t *testing.T) {
	srv, f, run := atomicServer(t)

	rec, body := do(t, srv, http.MethodGet, "/v1/atomics", nil)
	if atoms, _ := body["atomics"].([]any); rec.Code != http.StatusOK || len(atoms) < 5 {
		t.Fatalf("catalogue = %d %v", rec.Code, body)
	}

	rec, body = do(t, srv, http.MethodGet, "/v1/runs/"+run+"/atomics", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list = %d %v", rec.Code, body)
	}
	techs, _ := body["scenario_techniques"].([]any)
	hosts, _ := body["hosts"].([]any)
	if len(techs) != 1 || techs[0] != "T1082" || len(hosts) < 2 {
		t.Errorf("list body = %v", body)
	}
	// The T1082 atomic is suggested because the scenario declares T1082.
	suggested := false
	for _, a := range body["atomics"].([]any) {
		m := a.(map[string]any)
		if m["id"] == "t1082-system-info" && m["suggested"] == true {
			suggested = true
		}
	}
	if !suggested {
		t.Error("t1082-system-info should be suggested")
	}

	rec, body = do(t, srv, http.MethodPost, "/v1/runs/"+run+"/atomics", map[string]string{"host": "web", "atomic": "t1082-system-info"})
	if rec.Code != http.StatusOK || body["succeeded"] != true || f.lastHost != "web" || f.lastAtomic != "t1082-system-info" {
		t.Fatalf("run = %d %v (ran %s on %s)", rec.Code, body, f.lastAtomic, f.lastHost)
	}

	for _, bad := range []map[string]string{
		{"host": "web", "atomic": "nope"},
		{"host": "ghost", "atomic": "t1082-system-info"},
		{"atomic": "t1082-system-info"},
	} {
		if rec, _ := do(t, srv, http.MethodPost, "/v1/runs/"+run+"/atomics", bad); rec.Code != http.StatusBadRequest {
			t.Errorf("%v accepted: %d", bad, rec.Code)
		}
	}
}

func TestAtomicsOffWhenNotConfigured(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	st := store.NewMemory()
	sc := storetest.Scenario()
	m, _ := orchestrator.New(context.Background(), st, readyRanges{}, scenario.Catalog{sc.Slug: sc}, log)
	t.Cleanup(m.Close)
	srv := New(log, m, st)
	if rec, _ := do(t, srv, http.MethodGet, "/v1/atomics", nil); rec.Code != http.StatusNotFound {
		t.Errorf("atomics route present without a service: %d", rec.Code)
	}
}
