// Package traffic is the background traffic agent (Plan 12): simulated users who browse, search, log in
// and upload against one range host, so trainees and detectors see ordinary activity around an attack.
//
// Each user walks a Markov chain over the configured actions. A shared rate limiter holds the total
// request rate to the profile's ratePerMinute, and each request can be delayed (latency and jitter) or
// dropped (loss) to imitate a poor client network. Every request carries UserAgent, so the traffic is
// easy to pick out in the target's logs.
package traffic

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strconv"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"github.com/forhad-h/haytham-platform/internal/scenario"
)

// UserAgent prefixes the User-Agent of every generated request.
const UserAgent = "haytham-traffic/1"

// ConfigEnv is the environment variable that carries the agent's Config as JSON.
const ConfigEnv = "HAYTHAM_TRAFFIC_CONFIG"

// Config is what one agent runs: a traffic profile and the base URL of its target.
type Config struct {
	Profile scenario.Traffic `json:"profile"`
	// BaseURL is scheme://host:port of the target.
	BaseURL string `json:"baseURL"`
}

// ConfigFor builds the agent configuration for generator g. Inside a range the target host's service
// name resolves, so the URL needs no namespace.
func ConfigFor(g scenario.Traffic) Config {
	scheme := g.Target.Scheme
	if scheme == "" {
		scheme = "http"
	}
	return Config{Profile: g, BaseURL: fmt.Sprintf("%s://%s:%d", scheme, g.Target.Host, g.Target.Port)}
}

// Counts are what the agent did.
type Counts struct {
	Requests map[string]int `json:"requests"`
	Errors   map[string]int `json:"errors"`
	Status   map[string]int `json:"status"`
	Dropped  int            `json:"dropped"`
}

// Stats counts what the agent did, safe for concurrent use.
type Stats struct {
	mu sync.Mutex
	c  Counts
}

func newStats() *Stats {
	return &Stats{c: Counts{Requests: map[string]int{}, Errors: map[string]int{}, Status: map[string]int{}}}
}

func (s *Stats) record(action string, code int, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.c.Requests[action]++
	if err != nil {
		s.c.Errors[action]++
		return
	}
	s.c.Status[strconv.Itoa(code)]++
}

func (s *Stats) drop() {
	s.mu.Lock()
	s.c.Dropped++
	s.mu.Unlock()
}

// Snapshot returns a copy of the counts.
func (s *Stats) Snapshot() Counts {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := Counts{Requests: map[string]int{}, Errors: map[string]int{}, Status: map[string]int{}, Dropped: s.c.Dropped}
	for k, v := range s.c.Requests {
		c.Requests[k] = v
	}
	for k, v := range s.c.Errors {
		c.Errors[k] = v
	}
	for k, v := range s.c.Status {
		c.Status[k] = v
	}
	return c
}

// Total is the number of requests sent (dropped ones excluded).
func (s *Stats) Total() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, v := range s.c.Requests {
		n += v
	}
	return n
}

// Agent runs one traffic profile.
type Agent struct {
	cfg     Config
	base    *url.URL
	chain   map[string][]weighted
	limiter *rate.Limiter
	stats   *Stats
	log     *slog.Logger
	// Transport is used for every user's client; nil means http.DefaultTransport.
	Transport http.RoundTripper
	// ReportEvery is how often stats are logged; 0 means 30s.
	ReportEvery time.Duration
	sleep       func(context.Context, time.Duration) error
}

type weighted struct {
	action string
	weight float64
}

// New checks cfg and returns an agent.
func New(cfg Config, log *slog.Logger) (*Agent, error) {
	base, err := url.Parse(cfg.BaseURL)
	if err != nil || base.Scheme == "" || base.Host == "" {
		return nil, fmt.Errorf("base URL %q: must be scheme://host:port", cfg.BaseURL)
	}
	p := cfg.Profile
	enabled := p.Actions.Enabled()
	if len(enabled) == 0 {
		return nil, errors.New("profile has no actions")
	}
	if p.Users <= 0 {
		p.Users = 1
	}
	if p.RatePerMinute <= 0 {
		p.RatePerMinute = 30
	}
	cfg.Profile = p
	chain := map[string][]weighted{}
	for _, from := range enabled {
		next, ok := p.Transitions[from]
		var ws []weighted
		for _, to := range enabled {
			w := 1.0
			if ok {
				w = next[to]
			}
			if w > 0 {
				ws = append(ws, weighted{to, w})
			}
		}
		if len(ws) == 0 {
			return nil, fmt.Errorf("transitions from %s have no positive weight", from)
		}
		chain[from] = ws
	}
	perSecond := rate.Limit(float64(p.RatePerMinute) / 60)
	return &Agent{
		cfg: cfg, base: base, chain: chain, log: log, stats: newStats(),
		limiter: rate.NewLimiter(perSecond, 1),
		sleep:   sleepCtx,
	}, nil
}

// Stats returns the agent's counters.
func (a *Agent) Stats() *Stats { return a.stats }

func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// Run sends traffic until ctx ends. It returns nil when ctx is cancelled.
func (a *Agent) Run(ctx context.Context) error {
	every := a.ReportEvery
	if every <= 0 {
		every = 30 * time.Second
	}
	var wg sync.WaitGroup
	for i := range a.cfg.Profile.Users {
		jar, _ := cookiejar.New(nil)
		client := &http.Client{
			Jar: jar, Timeout: 15 * time.Second, Transport: a.Transport,
			// One action is one request: redirects are not followed, so the target sees exactly the
			// configured rate (cookies from a redirecting response are still kept).
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}
		rng := rand.New(rand.NewPCG(uint64(time.Now().UnixNano()), uint64(i)))
		wg.Go(func() { a.user(ctx, i, client, rng) })
	}
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			wg.Wait()
			a.report()
			return nil
		case <-tick.C:
			a.report()
		}
	}
}

func (a *Agent) report() {
	snap := a.stats.Snapshot()
	b, _ := json.Marshal(snap)
	a.log.Info("traffic stats", "profile", a.cfg.Profile.Name, "stats", json.RawMessage(b))
}

func (a *Agent) user(ctx context.Context, id int, client *http.Client, rng *rand.Rand) {
	enabled := a.cfg.Profile.Actions.Enabled()
	state := enabled[rng.IntN(len(enabled))]
	net := a.cfg.Profile.Network
	for {
		if err := a.limiter.Wait(ctx); err != nil {
			return
		}
		if net != nil {
			delay := time.Duration(net.LatencyMs) * time.Millisecond
			if net.JitterMs > 0 {
				delay += time.Duration(rng.IntN(2*net.JitterMs+1)-net.JitterMs) * time.Millisecond
			}
			if err := a.sleep(ctx, delay); err != nil {
				return
			}
			if net.LossPercent > 0 && rng.Float64()*100 < net.LossPercent {
				a.stats.drop()
				state = a.next(state, rng)
				continue
			}
		}
		code, err := a.do(ctx, client, state, id, rng)
		if ctx.Err() != nil {
			return
		}
		a.stats.record(state, code, err)
		state = a.next(state, rng)
	}
}

func (a *Agent) next(from string, rng *rand.Rand) string {
	ws := a.chain[from]
	var total float64
	for _, w := range ws {
		total += w.weight
	}
	x := rng.Float64() * total
	for _, w := range ws {
		if x < w.weight {
			return w.action
		}
		x -= w.weight
	}
	return ws[len(ws)-1].action
}

func (a *Agent) url(path string, query url.Values) string {
	u := *a.base
	u.Path = path
	u.RawQuery = query.Encode()
	return u.String()
}

func (a *Agent) do(ctx context.Context, client *http.Client, action string, user int, rng *rand.Rand) (int, error) {
	acts := a.cfg.Profile.Actions
	var req *http.Request
	var err error
	switch action {
	case scenario.ActionBrowse:
		req, err = http.NewRequestWithContext(ctx, http.MethodGet, a.url(acts.Browse.Paths[rng.IntN(len(acts.Browse.Paths))], nil), nil)
	case scenario.ActionSearch:
		q := url.Values{acts.Search.Param: {acts.Search.Terms[rng.IntN(len(acts.Search.Terms))]}}
		req, err = http.NewRequestWithContext(ctx, http.MethodGet, a.url(acts.Search.Path, q), nil)
	case scenario.ActionLogin:
		form := url.Values{}
		for k, v := range acts.Login.Fields {
			form.Set(k, v)
		}
		req, err = http.NewRequestWithContext(ctx, http.MethodPost, a.url(acts.Login.Path, nil), bytes.NewBufferString(form.Encode()))
		if err == nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
	case scenario.ActionUpload:
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		for k, v := range acts.Upload.Fields {
			_ = mw.WriteField(k, v)
		}
		fw, ferr := mw.CreateFormFile(acts.Upload.Field, fmt.Sprintf("notes-%d-%d.txt", user, rng.IntN(100000)))
		if ferr != nil {
			return 0, ferr
		}
		if _, err := fmt.Fprintf(fw, "meeting notes %d\n", rng.IntN(1000000)); err != nil {
			return 0, err
		}
		if err := mw.Close(); err != nil {
			return 0, err
		}
		req, err = http.NewRequestWithContext(ctx, http.MethodPost, a.url(acts.Upload.Path, nil), &body)
		if err == nil {
			req.Header.Set("Content-Type", mw.FormDataContentType())
		}
	default:
		return 0, fmt.Errorf("unknown action %q", action)
	}
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", fmt.Sprintf("%s (%s; user %d)", UserAgent, a.cfg.Profile.Name, user))
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	_ = resp.Body.Close()
	return resp.StatusCode, nil
}
