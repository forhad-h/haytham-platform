// Package bench measures how long ranges take to become ready (Plan 13): it provisions enough ranges of
// one scenario to reach a host count, all at once, times each until ready, and tears them down.
package bench

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"sync"
	"text/tabwriter"
	"time"

	"github.com/google/uuid"

	"github.com/forhad-h/haytham-platform/internal/rangeprov"
	"github.com/forhad-h/haytham-platform/internal/scenario"
)

// Provisioner is the part of rangeprov.Provisioner a benchmark uses.
type Provisioner interface {
	Provision(ctx context.Context, t rangeprov.Target, sc scenario.Scenario) (string, error)
	WaitReady(ctx context.Context, ns string, sc scenario.Scenario) error
	Teardown(ctx context.Context, ns string) error
}

// Options size a benchmark.
type Options struct {
	// Hosts is the number of scenario hosts to bring up; ranges = ceil(Hosts / hosts per range).
	Hosts int
	// Timeout bounds the wait for every range to be ready.
	Timeout time.Duration
	// Keep leaves the ranges in place afterwards.
	Keep bool
}

// Range is one range's timing.
type Range struct {
	Namespace string        `json:"namespace"`
	Ready     time.Duration `json:"ready_ns"`
	Error     string        `json:"error,omitempty"`
}

// Result is a benchmark's outcome.
type Result struct {
	Scenario  string        `json:"scenario"`
	Ranges    int           `json:"ranges"`
	Hosts     int           `json:"hosts"`
	Ready     int           `json:"ready_ranges"`
	Provision time.Duration `json:"provision_ns"`
	// AllReady is the time from the start until the last range was ready (0 if one never was).
	AllReady time.Duration `json:"all_ready_ns"`
	P50      time.Duration `json:"p50_ready_ns"`
	P95      time.Duration `json:"p95_ready_ns"`
	PerRange []Range       `json:"per_range"`
}

// OK reports whether every range became ready.
func (r Result) OK() bool { return r.Ready == r.Ranges }

// Run executes a benchmark.
func Run(ctx context.Context, p Provisioner, sc scenario.Scenario, opts Options) (Result, error) {
	if len(sc.Hosts) == 0 || opts.Hosts <= 0 {
		return Result{}, fmt.Errorf("need a scenario with hosts and a positive host count")
	}
	n := (opts.Hosts + len(sc.Hosts) - 1) / len(sc.Hosts)
	res := Result{Scenario: sc.Slug, Ranges: n, Hosts: n * len(sc.Hosts), PerRange: make([]Range, n)}
	team := uuid.New()

	start := time.Now()
	waitCtx, cancel := context.WithTimeout(ctx, opts.Timeout)
	defer cancel()
	var wg sync.WaitGroup
	var provMu sync.Mutex
	for i := range n {
		wg.Go(func() {
			t := rangeprov.Target{RunID: uuid.New(), TeamID: team}
			r := &res.PerRange[i]
			ns, err := p.Provision(waitCtx, t, sc)
			r.Namespace = ns
			provMu.Lock()
			res.Provision = max(res.Provision, time.Since(start))
			provMu.Unlock()
			if err == nil {
				err = p.WaitReady(waitCtx, ns, sc)
			}
			if err != nil {
				r.Error = err.Error()
				return
			}
			r.Ready = time.Since(start)
		})
	}
	wg.Wait()

	var ready []time.Duration
	for _, r := range res.PerRange {
		if r.Error == "" {
			ready = append(ready, r.Ready)
		}
	}
	res.Ready = len(ready)
	slices.Sort(ready)
	if len(ready) > 0 {
		res.P50 = ready[len(ready)/2]
		res.P95 = ready[min(len(ready)-1, len(ready)*95/100)]
	}
	if res.OK() && len(ready) > 0 {
		res.AllReady = ready[len(ready)-1]
	}

	if !opts.Keep {
		// Tear down even if ctx was cancelled, so an interrupted benchmark cleans up.
		tctx, tcancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Minute)
		defer tcancel()
		var tw sync.WaitGroup
		for _, r := range res.PerRange {
			if r.Namespace == "" {
				continue
			}
			tw.Go(func() { _ = p.Teardown(tctx, r.Namespace) })
		}
		tw.Wait()
	}
	return res, nil
}

// WriteTable prints a human summary.
func (r Result) WriteTable(w io.Writer) error {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	rows := [][2]string{
		{"scenario", r.Scenario},
		{"ranges", fmt.Sprintf("%d (%d ready)", r.Ranges, r.Ready)},
		{"hosts", fmt.Sprint(r.Hosts)},
		{"all objects created", r.Provision.Round(time.Second).String()},
		{"p50 range ready", r.P50.Round(time.Second).String()},
		{"p95 range ready", r.P95.Round(time.Second).String()},
		{"all hosts ready", allReady(r)},
	}
	for _, row := range rows {
		if _, err := fmt.Fprintf(tw, "%s\t%s\n", row[0], row[1]); err != nil {
			return err
		}
	}
	for _, pr := range r.PerRange {
		if pr.Error != "" {
			if _, err := fmt.Fprintf(tw, "failed %s\t%s\n", pr.Namespace, pr.Error); err != nil {
				return err
			}
		}
	}
	return tw.Flush()
}

func allReady(r Result) string {
	if !r.OK() {
		return "never (see failures)"
	}
	return r.AllReady.Round(time.Second).String()
}

// MarshalJSON writes durations as seconds alongside the raw values, for dashboards and CI logs.
func (r Result) MarshalJSON() ([]byte, error) {
	type alias Result
	return json.Marshal(struct {
		alias
		AllReadySeconds float64 `json:"all_ready_seconds"`
		P50Seconds      float64 `json:"p50_ready_seconds"`
	}{alias(r), r.AllReady.Seconds(), r.P50.Seconds()})
}
