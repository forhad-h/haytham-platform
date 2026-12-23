package api

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"testing"

	"github.com/forhad-h/haytham-platform/internal/emulation"
	"github.com/forhad-h/haytham-platform/internal/orchestrator"
	"github.com/forhad-h/haytham-platform/internal/scenario"
	"github.com/forhad-h/haytham-platform/internal/store"
	"github.com/forhad-h/haytham-platform/internal/store/storetest"
)

type fakeEmulator struct{ ns string }

func (f *fakeEmulator) InstallAgents(_ context.Context, ns string, sc scenario.Scenario) ([]emulation.Install, error) {
	f.ns = ns
	return []emulation.Install{{Host: sc.Emulation.Agents[0], OK: true}}, nil
}
func (f *fakeEmulator) Agents(context.Context, string) ([]emulation.Agent, error) {
	return []emulation.Agent{{Paw: "abc", Group: "red"}}, nil
}
func (f *fakeEmulator) Adversaries(context.Context, string) ([]emulation.Adversary, error) {
	return []emulation.Adversary{{ID: "1", Name: "Discovery"}}, nil
}
func (f *fakeEmulator) Operations(context.Context, string) ([]emulation.Operation, error) {
	return []emulation.Operation{{ID: "op1", State: "running"}}, nil
}
func (f *fakeEmulator) StartOperation(_ context.Context, _, adversary, _ string) (emulation.Operation, error) {
	if adversary != "Discovery" {
		return emulation.Operation{}, emulation.ErrUnknownAdversary
	}
	return emulation.Operation{ID: "op2", Adversary: adversary, State: "running"}, nil
}

func TestEmulationAPI(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	plain := storetest.Scenario()
	emu := storetest.Scenario()
	emu.Emulation = &scenario.Emulation{Agents: []string{"web"}, Adversaries: []string{"Discovery"}}
	st := store.NewMemory()
	m, err := orchestrator.New(context.Background(), st, readyRanges{}, scenario.Catalog{plain.Slug: plain, emu.Slug: emu}, log)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	team := newTeam(t, st)
	launch := func(slug string) string {
		_, body := do(t, m2h(t, log, m, st, nil), http.MethodPost, "/v1/runs", map[string]any{"scenario": slug, "team_id": team})
		m.Wait()
		return body["id"].(string)
	}
	emuRun, plainRun := launch(emu.Slug), launch(plain.Slug)

	off := m2h(t, log, m, st, nil)
	if rec, _ := do(t, off, http.MethodGet, "/v1/runs/"+emuRun+"/emulation/agents", nil); rec.Code != http.StatusNotImplemented {
		t.Errorf("without an emulator: %d", rec.Code)
	}

	f := &fakeEmulator{}
	srv := m2h(t, log, m, st, f)
	if rec, _ := do(t, srv, http.MethodGet, "/v1/runs/"+plainRun+"/emulation/agents", nil); rec.Code != http.StatusConflict {
		t.Errorf("scenario without emulation: %d", rec.Code)
	}
	rec, body := do(t, srv, http.MethodPost, "/v1/runs/"+emuRun+"/emulation/agents", nil)
	if rec.Code != http.StatusOK || f.ns == "" {
		t.Errorf("install = %d %v", rec.Code, body)
	}
	rec, body = do(t, srv, http.MethodGet, "/v1/runs/"+emuRun+"/emulation/adversaries", nil)
	if sug, _ := body["suggested"].([]any); rec.Code != http.StatusOK || len(sug) != 1 {
		t.Errorf("adversaries = %d %v", rec.Code, body)
	}
	rec, body = do(t, srv, http.MethodPost, "/v1/runs/"+emuRun+"/emulation/operations", map[string]string{"adversary": "Discovery"})
	if rec.Code != http.StatusCreated || body["id"] != "op2" {
		t.Errorf("start = %d %v", rec.Code, body)
	}
	if rec, _ := do(t, srv, http.MethodPost, "/v1/runs/"+emuRun+"/emulation/operations", map[string]string{"adversary": "APT99"}); rec.Code != http.StatusBadRequest {
		t.Errorf("unknown adversary: %d", rec.Code)
	}
	if rec, _ := do(t, srv, http.MethodPost, "/v1/runs/"+emuRun+"/emulation/operations", map[string]string{}); rec.Code != http.StatusBadRequest {
		t.Errorf("empty body: %d", rec.Code)
	}
	rec, body = do(t, srv, http.MethodGet, "/v1/runs/"+emuRun+"/emulation/operations", nil)
	if ops, _ := body["operations"].([]any); rec.Code != http.StatusOK || len(ops) != 1 {
		t.Errorf("operations = %d %v", rec.Code, body)
	}
}

func m2h(t *testing.T, log *slog.Logger, m *orchestrator.Manager, st *store.Memory, e Emulator) http.Handler {
	t.Helper()
	opts := Options{}
	if e != nil {
		opts.Emulator = e
	}
	return New(log, m, st, opts)
}
