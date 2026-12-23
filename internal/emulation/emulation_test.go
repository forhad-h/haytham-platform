package emulation

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/forhad-h/haytham-platform/internal/scenario"
)

type call struct {
	pod, container string
	cmd            []string
	stdin          []byte
}

type fakeExec struct {
	calls []call
	pods  map[string]string
	api   map[string]string // "METHOD path" -> response
	fail  map[string]bool   // container -> exec fails
}

func (f *fakeExec) RunningPod(_ context.Context, _, host string) (string, error) {
	if p, ok := f.pods[host]; ok {
		return p, nil
	}
	return "", errors.New("no pod")
}

func (f *fakeExec) Exec(_ context.Context, _, pod, container string, cmd []string, stdin []byte) ([]byte, []byte, error) {
	f.calls = append(f.calls, call{pod, container, cmd, stdin})
	if f.fail[container] {
		return nil, []byte("sh: curl: not found"), errors.New("exit 3")
	}
	if container == scenario.CalderaHost {
		resp, ok := f.api[cmd[3]+" "+cmd[4]]
		if !ok {
			return nil, []byte("HTTP 404"), errors.New("exit 2")
		}
		return []byte(resp), nil, nil
	}
	return []byte("started\n"), nil, nil
}

func newFake() *fakeExec {
	return &fakeExec{
		pods: map[string]string{"caldera": "caldera-0", "web": "web-0", "db": "db-0"},
		api: map[string]string{
			"GET /api/v2/agents":      `[{"paw":"abc","host":"web-0","group":"red","platform":"linux","last_seen":"2026-12-23T05:00:00Z","trusted":true}]`,
			"GET /api/v2/adversaries": `[{"adversary_id":"0f4c","name":"Discovery","description":"d"},{"adversary_id":"1a2b","name":"Collection"}]`,
			"GET /api/v2/planners":    `[{"id":"p-atomic","name":"atomic"},{"id":"p-batch","name":"batch"}]`,
			"GET /api/v2/sources":     `[{"id":"s-basic","name":"basic"}]`,
			"POST /api/v2/operations": `{"id":"op1","name":"Discovery run","state":"running","adversary":{"name":"Discovery"},"chain":[]}`,
			"GET /api/v2/operations":  `[{"id":"op1","name":"Discovery run","state":"finished","adversary":{"name":"Discovery"},"chain":[{"status":0},{"status":0},{"status":1},{"status":-3}]}]`,
		},
		fail: map[string]bool{},
	}
}

func sc() scenario.Scenario {
	return scenario.Scenario{Slug: "s", Emulation: &scenario.Emulation{Agents: []string{"web", "db"}}}
}

func TestInstallAgents(t *testing.T) {
	f := newFake()
	f.fail["db"] = true
	c := &Caldera{Exec: f}
	got, err := c.InstallAgents(context.Background(), "ns", sc())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || !got[0].OK || got[1].OK || !strings.Contains(got[1].Error, "curl: not found") {
		t.Errorf("installs = %+v", got)
	}
	if f.calls[0].container != "web" || !strings.Contains(f.calls[0].cmd[2], "file/download") {
		t.Errorf("first exec = %+v", f.calls[0])
	}

	f.pods = map[string]string{"web": "web-0"}
	if _, err := c.InstallAgents(context.Background(), "ns", sc()); !errors.Is(err, ErrNoEmulation) {
		t.Errorf("without a caldera pod: %v", err)
	}
	if _, err := c.InstallAgents(context.Background(), "ns", scenario.Scenario{}); !errors.Is(err, ErrNoEmulation) {
		t.Errorf("without emulation: %v", err)
	}
}

func TestOperations(t *testing.T) {
	f := newFake()
	c := &Caldera{Exec: f}
	ctx := context.Background()

	agents, err := c.Agents(ctx, "ns")
	if err != nil || len(agents) != 1 || agents[0].Paw != "abc" || agents[0].LastSeen.IsZero() {
		t.Fatalf("agents = %+v, %v", agents, err)
	}

	op, err := c.StartOperation(ctx, "ns", "discovery", "")
	if err != nil || op.ID != "op1" {
		t.Fatalf("start = %+v, %v", op, err)
	}
	post := f.calls[len(f.calls)-1]
	var body map[string]any
	if err := json.Unmarshal(post.stdin, &body); err != nil {
		t.Fatal(err)
	}
	if body["adversary"].(map[string]any)["adversary_id"] != "0f4c" || body["planner"].(map[string]any)["id"] != "p-atomic" ||
		body["source"].(map[string]any)["id"] != "s-basic" || body["group"] != "red" {
		t.Errorf("operation body = %v", body)
	}
	if _, err := c.StartOperation(ctx, "ns", "APT99", ""); !errors.Is(err, ErrUnknownAdversary) {
		t.Errorf("unknown adversary: %v", err)
	}

	ops, err := c.Operations(ctx, "ns")
	if err != nil || len(ops) != 1 {
		t.Fatal(err)
	}
	if o := ops[0]; o.Links != 4 || o.Succeeded != 2 || o.Failed != 1 || o.Pending != 1 || o.State != "finished" {
		t.Errorf("operation = %+v", o)
	}
}
