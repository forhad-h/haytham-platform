package api

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"testing"

	"github.com/forhad-h/haytham-platform/internal/atomics"
	"github.com/forhad-h/haytham-platform/internal/orchestrator"
	"github.com/forhad-h/haytham-platform/internal/playbook"
	"github.com/forhad-h/haytham-platform/internal/scenario"
	"github.com/forhad-h/haytham-platform/internal/store"
	"github.com/forhad-h/haytham-platform/internal/store/storetest"
)

func TestPlaybooksAPI(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	sc := storetest.Scenario()
	st := store.NewMemory()
	m, err := orchestrator.New(context.Background(), st, readyRanges{}, scenario.Catalog{sc.Slug: sc}, log)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	ac, err := atomics.Load()
	if err != nil {
		t.Fatal(err)
	}
	pc, err := playbook.Load(ac)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeAtomicRunner{}
	svc := &PlaybookService{Catalogue: pc, PlaybookRunner: &playbook.Runner{Atomics: f}}
	srv := New(log, m, st, Options{Playbooks: svc})
	team := newTeam(t, st)
	_, body := do(t, srv, http.MethodPost, "/v1/runs", map[string]any{"scenario": sc.Slug, "team_id": team})
	m.Wait()
	run := body["id"].(string)

	rec, cat := do(t, srv, http.MethodGet, "/v1/playbooks", nil)
	if pbs, _ := cat["playbooks"].([]any); rec.Code != http.StatusOK || len(pbs) < 2 {
		t.Fatalf("catalogue = %d %v", rec.Code, cat)
	}

	rec, res := do(t, srv, http.MethodPost, "/v1/runs/"+run+"/playbooks", map[string]string{"playbook": "linux-recon-sweep"})
	if rec.Code != http.StatusOK || res["completed"] != true {
		t.Fatalf("run = %d %v", rec.Code, res)
	}
	if steps, _ := res["steps"].([]any); len(steps) < 5 {
		t.Errorf("steps = %v", res["steps"])
	}

	// A Caldera playbook against a scenario with no emulation is a conflict.
	if rec, _ := do(t, srv, http.MethodPost, "/v1/runs/"+run+"/playbooks", map[string]string{"playbook": "caldera-discovery"}); rec.Code != http.StatusConflict {
		t.Errorf("caldera playbook without emulation = %d", rec.Code)
	}
	if rec, _ := do(t, srv, http.MethodPost, "/v1/runs/"+run+"/playbooks", map[string]string{"playbook": "nope"}); rec.Code != http.StatusBadRequest {
		t.Errorf("unknown playbook = %d", rec.Code)
	}
}
