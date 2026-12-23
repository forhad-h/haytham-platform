package atomics

import (
	"context"
	"errors"
	"testing"

	k8sexec "k8s.io/client-go/util/exec"
)

func TestLoadCatalogue(t *testing.T) {
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Techniques) < 5 || len(c.Atomics) < 5 {
		t.Fatalf("catalogue = %d techniques, %d atomics", len(c.Techniques), len(c.Atomics))
	}
	if _, ok := c.Atomic("t1082-system-info"); !ok {
		t.Error("t1082-system-info missing")
	}
	// A scenario that lists T1059.004 should match the sub-technique atomic and anything on T1059.
	got := c.ForTechniques([]string{"T1059.004", "T1082"})
	ids := map[string]bool{}
	for _, a := range got {
		ids[a.ID] = true
	}
	if !ids["t1059004-shell-marker"] || !ids["t1082-system-info"] {
		t.Errorf("ForTechniques = %v", ids)
	}
	// The parent T1059 should also match the sub-technique atomic.
	if got := c.ForTechniques([]string{"T1059"}); len(got) == 0 {
		t.Error("parent technique matched nothing")
	}
}

// fakeExec records the scripts and replies per script substring.
type fakeExec struct {
	scripts []string
	reply   map[string]struct {
		out  string
		code int
	}
}

func (f *fakeExec) RunningPod(context.Context, string, string) (string, error) { return "pod-0", nil }

func (f *fakeExec) Exec(_ context.Context, _, _, _ string, cmd []string, _ []byte) ([]byte, []byte, error) {
	script := cmd[len(cmd)-1]
	f.scripts = append(f.scripts, script)
	for sub, r := range f.reply {
		if contains(script, sub) {
			if r.code != 0 {
				return []byte(r.out), nil, k8sexec.CodeExitError{Err: errors.New("exit"), Code: r.code}
			}
			return []byte(r.out), nil, nil
		}
	}
	return []byte("ok"), nil, nil
}

func contains(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && indexOf(s, sub) >= 0)
}
func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

func runner(t *testing.T, f *fakeExec) *Runner {
	t.Helper()
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	return &Runner{Exec: f, Catalogue: c}
}

func TestRunWithCheck(t *testing.T) {
	f := &fakeExec{reply: map[string]struct {
		out  string
		code int
	}{"test -f /tmp/haytham-t1059.txt": {"", 0}}}
	r := runner(t, f)
	res, err := r.Run(context.Background(), "ns", "web", "t1059004-shell-marker")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Succeeded || !res.Checked || !res.CleanedUp {
		t.Errorf("result = %+v", res)
	}
	// command, check, cleanup.
	if len(f.scripts) != 3 {
		t.Errorf("ran %d scripts, want 3", len(f.scripts))
	}
}

func TestRunExpectFailure(t *testing.T) {
	f := &fakeExec{reply: map[string]struct {
		out  string
		code int
	}{"example.com": {"no route", 6}}}
	r := runner(t, f)
	res, err := r.Run(context.Background(), "ns", "web", "t1105-egress-check")
	if err != nil {
		t.Fatal(err)
	}
	// A non-zero exit is the expected outcome for a blocked download.
	if !res.Succeeded || res.ExitCode != 6 {
		t.Errorf("result = %+v", res)
	}
}

func TestRunPlainCommand(t *testing.T) {
	r := runner(t, &fakeExec{})
	res, err := r.Run(context.Background(), "ns", "web", "t1082-system-info")
	if err != nil || !res.Succeeded || res.Checked {
		t.Fatalf("result = %+v, err %v", res, err)
	}
	if _, err := r.Run(context.Background(), "ns", "web", "nope"); err == nil {
		t.Error("unknown atomic accepted")
	}
}
