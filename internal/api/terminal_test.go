package api

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"

	"github.com/forhad-h/haytham-platform/internal/orchestrator"
	"github.com/forhad-h/haytham-platform/internal/scenario"
	"github.com/forhad-h/haytham-platform/internal/store"
	"github.com/forhad-h/haytham-platform/internal/store/storetest"
	"github.com/forhad-h/haytham-platform/internal/terminal"
)

// echoShell answers each input line with "> " + the line, and exits on "exit".
type echoShell struct{ sizes chan terminal.Size }

func (echoShell) Attacker(context.Context, string) (string, error) { return "attacker-pod", nil }

func (e echoShell) Shell(ctx context.Context, _, _ string, stdin io.Reader, stdout io.Writer, sizes <-chan terminal.Size) error {
	go func() {
		for s := range sizes {
			e.sizes <- s
		}
	}()
	sc := bufio.NewScanner(stdin)
	for sc.Scan() {
		if sc.Text() == "exit" {
			return nil
		}
		if _, err := io.WriteString(stdout, "> "+sc.Text()+"\n"); err != nil {
			return err
		}
	}
	return ctx.Err()
}

func TestTerminalSession(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	sc := storetest.Scenario()
	st := store.NewMemory()
	m, err := orchestrator.New(context.Background(), st, readyRanges{}, scenario.Catalog{sc.Slug: sc}, log)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	audit := &terminal.Audit{Dir: t.TempDir()}
	shell := echoShell{sizes: make(chan terminal.Size, 4)}
	srv := New(log, m, st, Options{
		Auth:     Auth{Verifier: tokens},
		Terminal: &Terminal{Exec: shell, Audit: audit},
	})
	e := &authEnv{t: t, srv: srv, m: m, slug: sc.Slug}

	red := e.must(http.StatusCreated, "instructor", http.MethodPost, "/v1/teams", map[string]any{"name": "red"})["id"].(string)
	e.must(http.StatusOK, "instructor", http.MethodPost, "/v1/teams/"+red+"/members", map[string]any{"username": "alice"})
	run := e.must(http.StatusAccepted, "instructor", http.MethodPost, "/v1/runs", map[string]any{"scenario": sc.Slug, "team_id": red})["id"].(string)
	m.Wait()

	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/v1/runs/" + run + "/terminal"
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	dial := func(token string) (*websocket.Conn, *http.Response, error) {
		protos := []string{TerminalSubprotocol}
		if token != "" {
			protos = append(protos, bearerProtocol+token)
		}
		return websocket.Dial(ctx, wsURL, &websocket.DialOptions{Subprotocols: protos})
	}
	for token, want := range map[string]int{"": http.StatusUnauthorized, "bob": http.StatusNotFound} {
		_, resp, err := dial(token)
		if resp != nil && resp.Body != nil {
			_ = resp.Body.Close()
		}
		if err == nil || resp == nil || resp.StatusCode != want {
			t.Fatalf("dial as %q: err=%v resp=%v, want %d", token, err, resp, want)
		}
	}

	conn, resp, err := dial("alice")
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err != nil {
		t.Fatalf("dial as alice: %v", err)
	}
	resize, _ := json.Marshal(map[string]any{"type": "resize", "cols": 120, "rows": 40})
	if err := conn.Write(ctx, websocket.MessageText, resize); err != nil {
		t.Fatal(err)
	}
	if got := <-shell.sizes; got.Cols != 120 || got.Rows != 40 {
		t.Fatalf("size = %+v", got)
	}
	if err := conn.Write(ctx, websocket.MessageBinary, []byte("curl http://dvwa/\n")); err != nil {
		t.Fatal(err)
	}
	_, out, err := conn.Read(ctx)
	if err != nil || string(out) != "> curl http://dvwa/\n" {
		t.Fatalf("output = %q %v", out, err)
	}
	input, _ := json.Marshal(map[string]any{"type": "input", "data": "exit\n"})
	_ = conn.Write(ctx, websocket.MessageText, input)
	if _, _, err := conn.Read(ctx); websocket.CloseStatus(err) != websocket.StatusNormalClosure {
		t.Fatalf("close = %v", err)
	}

	// The session is in the audit log, readable by instructors only.
	var sessions []any
	for i := 0; i < 50; i++ {
		sessions = e.must(http.StatusOK, "instructor", http.MethodGet, "/v1/runs/"+run+"/sessions", nil)["sessions"].([]any)
		if len(sessions) == 1 && sessions[0].(map[string]any)["ended_at"] != nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	s0 := sessions[0].(map[string]any)
	if s0["user"] != "alice" || s0["role"] != "trainee" || s0["ended_at"] == nil {
		t.Fatalf("session summary = %v", s0)
	}
	e.must(http.StatusForbidden, "alice", http.MethodGet, "/v1/runs/"+run+"/sessions", nil)
	events := e.must(http.StatusOK, "instructor", http.MethodGet, "/v1/runs/"+run+"/sessions/"+s0["id"].(string), nil)["events"].([]any)
	var typed strings.Builder
	types := []string{}
	for _, ev := range events {
		m := ev.(map[string]any)
		types = append(types, m["type"].(string))
		if m["type"] == "input" {
			typed.WriteString(m["data"].(string))
		}
	}
	if typed.String() != "curl http://dvwa/\nexit\n" || types[0] != "start" || types[len(types)-1] != "end" {
		t.Fatalf("audit = %v typed %q", types, typed.String())
	}
	e.must(http.StatusNotFound, "instructor", http.MethodGet, "/v1/runs/"+run+"/sessions/"+uuid.NewString(), nil)
}

func TestTerminalNeedsRunningRange(t *testing.T) {
	srv, _, _ := newServer(t)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/runs/"+uuid.NewString()+"/terminal", nil))
	if rec.Code != http.StatusNotImplemented {
		t.Fatalf("terminal without config = %d", rec.Code)
	}
}
