package api

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/forhad-h/haytham-platform/internal/orchestrator"
	"github.com/forhad-h/haytham-platform/internal/scenario"
	"github.com/forhad-h/haytham-platform/internal/store"
	"github.com/forhad-h/haytham-platform/internal/store/storetest"
	"github.com/forhad-h/haytham-platform/internal/terminal"
)

func replayServer(t *testing.T) (http.Handler, *terminal.Audit, store.Store, string) {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	sc := storetest.Scenario()
	st := store.NewMemory()
	m, err := orchestrator.New(context.Background(), st, readyRanges{}, scenario.Catalog{sc.Slug: sc}, log)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	audit := &terminal.Audit{Dir: t.TempDir()}
	srv := New(log, m, st, Options{Terminal: &Terminal{Audit: audit}})
	team := newTeam(t, st)
	_, body := do(t, srv, http.MethodPost, "/v1/runs", map[string]any{"scenario": sc.Slug, "team_id": team})
	m.Wait()
	return srv, audit, st, body["id"].(string)
}

func TestSessionReplayAndAnnotations(t *testing.T) {
	srv, audit, _, run := replayServer(t)
	runID := uuid.MustParse(run)

	// Record a session with input and output, as the terminal would.
	sess, err := audit.Start(runID, "trainee", "trainee", "pod-1")
	if err != nil {
		t.Fatal(err)
	}
	sess.Input([]byte("whoami\n"))
	sess.OutputData([]byte("root\n"))
	sess.End("done")

	// The session shows up in the list.
	_, list := do(t, srv, http.MethodGet, "/v1/runs/"+run+"/sessions", nil)
	if sessions, _ := list["sessions"].([]any); len(sessions) != 1 {
		t.Fatalf("sessions = %v", list["sessions"])
	}

	// Its events carry recorded output for replay.
	_, got := do(t, srv, http.MethodGet, "/v1/runs/"+run+"/sessions/"+sess.ID.String(), nil)
	events, _ := got["events"].([]any)
	var outputs int
	for _, e := range events {
		if e.(map[string]any)["type"] == "output" {
			outputs++
		}
	}
	if outputs != 1 {
		t.Fatalf("expected a recorded output event, got %d in %v", outputs, events)
	}

	// Add an annotation on the timeline.
	rec, note := do(t, srv, http.MethodPost, "/v1/runs/"+run+"/sessions/"+sess.ID.String()+"/annotations",
		map[string]any{"at_ms": 1500, "text": "got root here"})
	if rec.Code != http.StatusCreated || note["text"] != "got root here" {
		t.Fatalf("annotate = %d %v", rec.Code, note)
	}

	// It comes back with the session.
	_, got2 := do(t, srv, http.MethodGet, "/v1/runs/"+run+"/sessions/"+sess.ID.String(), nil)
	notes, _ := got2["annotations"].([]any)
	if len(notes) != 1 || notes[0].(map[string]any)["text"] != "got root here" {
		t.Fatalf("annotations = %v", got2["annotations"])
	}
}

func TestAnnotateUnknownSession404(t *testing.T) {
	srv, _, _, run := replayServer(t)
	rec, _ := do(t, srv, http.MethodPost, "/v1/runs/"+run+"/sessions/"+uuid.New().String()+"/annotations",
		map[string]any{"at_ms": 0, "text": "x"})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown session, got %d", rec.Code)
	}
}
