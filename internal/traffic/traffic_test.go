package traffic

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/forhad-h/haytham-platform/internal/scenario"
)

type recorder struct {
	mu       sync.Mutex
	paths    map[string]int
	agents   int
	loggedIn int
	uploads  int
}

func (r *recorder) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.paths[req.URL.Path]++
	if strings.HasPrefix(req.UserAgent(), UserAgent) {
		r.agents++
	}
	switch req.URL.Path {
	case "/login":
		if req.Method == http.MethodPost && req.FormValue("username") == "alice" {
			http.SetCookie(w, &http.Cookie{Name: "session", Value: "s1", Path: "/"})
			http.Redirect(w, req, "/account", http.StatusFound)
		}
	case "/upload":
		if f, _, err := req.FormFile("file"); err == nil {
			b, _ := io.ReadAll(f)
			if strings.HasPrefix(string(b), "meeting notes") {
				r.uploads++
			}
		}
	case "/account":
		if c, err := req.Cookie("session"); err == nil && c.Value == "s1" {
			r.loggedIn++
		}
	}
}

func profile() scenario.Traffic {
	return scenario.Traffic{
		Name:          "office",
		Target:        scenario.TrafficTarget{Host: "web", Port: 80},
		Users:         3,
		RatePerMinute: 1200, // 20 per second keeps the test short
		Actions: scenario.TrafficActionSet{
			Browse: &scenario.BrowseAction{Paths: []string{"/", "/account"}},
			Search: &scenario.SearchAction{Path: "/search", Param: "q", Terms: []string{"a", "b"}},
			Login:  &scenario.LoginAction{Path: "/login", Fields: map[string]string{"username": "alice", "password": "pw"}},
			Upload: &scenario.UploadAction{Path: "/upload", Field: "file"},
		},
	}
}

func runFor(t *testing.T, cfg Config, d time.Duration) (*Agent, *recorder) {
	t.Helper()
	rec := &recorder{paths: map[string]int{}}
	srv := httptest.NewServer(rec)
	t.Cleanup(srv.Close)
	cfg.BaseURL = srv.URL
	a, err := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	if err := a.Run(ctx); err != nil {
		t.Fatal(err)
	}
	return a, rec
}

func TestRateAndActions(t *testing.T) {
	a, rec := runFor(t, Config{Profile: profile()}, 3*time.Second)
	total := a.Stats().Total()
	// 20/s for 3s with a burst of 1: about 60.
	if total < 40 || total > 75 {
		t.Errorf("sent %d requests in 3s, want about 60", total)
	}
	rec.mu.Lock()
	defer rec.mu.Unlock()
	// Redirects are not followed, so the server saw exactly what the agent counted.
	if rec.agents != total {
		t.Errorf("%d of %d requests carried the agent's user agent", rec.agents, total)
	}
	for _, p := range []string{"/search", "/login", "/upload"} {
		if rec.paths[p] == 0 {
			t.Errorf("no requests to %s: %v", p, rec.paths)
		}
	}
	if rec.uploads == 0 {
		t.Error("no uploads carried a file")
	}
	if rec.paths["/account"] > 0 && rec.loggedIn == 0 {
		t.Error("users never kept their session cookie")
	}
}

func TestTransitionsAndLoss(t *testing.T) {
	p := profile()
	// Only browse -> search -> browse ...; login and upload are never reached once started elsewhere.
	p.Transitions = map[string]map[string]float64{
		"browse": {"search": 1},
		"search": {"browse": 1},
		"login":  {"browse": 1},
		"upload": {"search": 1},
	}
	p.Network = &scenario.NetworkConditions{LatencyMs: 5, JitterMs: 5, LossPercent: 50}
	a, rec := runFor(t, Config{Profile: p}, 3*time.Second)
	snap := a.Stats().Snapshot()
	if snap.Dropped == 0 {
		t.Error("50% loss dropped nothing")
	}
	rec.mu.Lock()
	defer rec.mu.Unlock()
	if rec.paths["/login"]+rec.paths["/upload"] > 3*2 { // at most one first step per user each
		t.Errorf("transitions ignored: %v", rec.paths)
	}
}

func TestConfigFor(t *testing.T) {
	c := ConfigFor(profile())
	if c.BaseURL != "http://web:80" {
		t.Errorf("base URL = %s", c.BaseURL)
	}
	if _, err := New(Config{Profile: scenario.Traffic{Name: "x"}, BaseURL: "http://web"}, nil); err == nil {
		t.Error("accepted a profile with no actions")
	}
}
