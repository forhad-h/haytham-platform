package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/forhad-h/haytham-platform/internal/orchestrator"
	"github.com/forhad-h/haytham-platform/internal/scenario"
	"github.com/forhad-h/haytham-platform/internal/store"
	"github.com/forhad-h/haytham-platform/internal/store/storetest"
	"github.com/forhad-h/haytham-platform/internal/terminal"
)

// fakeVNC answers with an RFB banner, then echoes.
type fakeVNC struct{ dialed chan string }

func (f fakeVNC) Dial(_ context.Context, ns, vmi string) (io.ReadWriteCloser, error) {
	f.dialed <- ns + "/" + vmi
	server, client := net.Pipe()
	go func() {
		_, _ = server.Write([]byte("RFB 003.008\n"))
		_, _ = io.Copy(server, server)
	}()
	return client, nil
}

func TestVNCConsole(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	sc := storetest.Scenario()
	sc.Hosts = append(sc.Hosts, scenario.Host{Name: "target", Kind: scenario.KindVM, Image: "disk", Ports: []scenario.Port{{Name: "ssh", Port: 22}}})
	st := store.NewMemory()
	m, err := orchestrator.New(context.Background(), st, readyRanges{}, scenario.Catalog{sc.Slug: sc}, log)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	vnc := fakeVNC{dialed: make(chan string, 1)}
	srv := New(log, m, st, Options{VNC: vnc, Terminal: &Terminal{Audit: &terminal.Audit{Dir: t.TempDir()}}})
	team := newTeam(t, st)
	rec, body := do(t, srv, http.MethodPost, "/v1/runs", map[string]any{"scenario": sc.Slug, "team_id": team})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("launch = %d %v", rec.Code, body)
	}
	m.Wait()
	run := body["id"].(string)

	if _, s := do(t, srv, http.MethodGet, "/v1/scenarios", nil); !strings.Contains(stringifyJSON(s), `"vm_hosts":["target"]`) {
		t.Errorf("scenario view lacks vm_hosts: %v", s)
	}
	if rec, _ := do(t, srv, http.MethodGet, "/v1/runs/"+run+"/hosts/web/vnc", nil); rec.Code != http.StatusNotFound {
		t.Errorf("console of a container host = %d", rec.Code)
	}

	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(ts.URL, "http")+"/v1/runs/"+run+"/hosts/target/vnc",
		&websocket.DialOptions{Subprotocols: []string{ConsoleSubprotocol}})
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err != nil {
		t.Fatal(err)
	}
	if got := <-vnc.dialed; !strings.HasSuffix(got, "/target") {
		t.Errorf("dialed %s", got)
	}
	_, banner, err := conn.Read(ctx)
	if err != nil || string(banner) != "RFB 003.008\n" {
		t.Fatalf("banner = %q %v", banner, err)
	}
	if err := conn.Write(ctx, websocket.MessageBinary, []byte("RFB 003.008\n")); err != nil {
		t.Fatal(err)
	}
	if _, echo, err := conn.Read(ctx); err != nil || string(echo) != "RFB 003.008\n" {
		t.Fatalf("echo = %q %v", echo, err)
	}
	_ = conn.Close(websocket.StatusNormalClosure, "bye")
}

func stringifyJSON(v map[string]any) string {
	var b strings.Builder
	_ = jsonEncoder(&b).Encode(v)
	return b.String()
}

func jsonEncoder(w io.Writer) *json.Encoder { return json.NewEncoder(w) }
