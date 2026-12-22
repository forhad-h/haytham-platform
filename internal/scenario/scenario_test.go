package scenario

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestLoadRepoScenarios(t *testing.T) {
	cat, err := LoadDir("../../scenarios")
	if err != nil {
		t.Fatalf("LoadDir: %v", err)
	}
	dvwa, ok := cat["dvwa"]
	if !ok {
		t.Fatalf("dvwa scenario missing; have %v", cat.List())
	}
	if len(dvwa.Hosts) != 2 {
		t.Fatalf("dvwa hosts = %d, want 2", len(dvwa.Hosts))
	}
	var topo struct {
		Nodes []struct{ Name string } `json:"nodes"`
	}
	if err := json.Unmarshal(dvwa.Topology(), &topo); err != nil || len(topo.Nodes) != 2 {
		t.Fatalf("topology = %s, err %v", dvwa.Topology(), err)
	}
}

func TestValidateRejects(t *testing.T) {
	base := `
slug: demo
name: Demo
difficulty: beginner
category: ctf
durationMinutes: 10
objectives: [{id: a, description: b, points: 1}]
hosts:
  - name: web
    image: nginx
    ports: [{name: http, port: 80}]
`
	if _, err := Parse([]byte(base)); err != nil {
		t.Fatalf("valid scenario rejected: %v", err)
	}

	cases := map[string]string{
		"bad slug":         strings.Replace(base, "slug: demo", "slug: Demo_1", 1),
		"bad difficulty":   strings.Replace(base, "beginner", "easy", 1),
		"no hosts":         strings.SplitAfter(base, "objectives: [{id: a, description: b, points: 1}]\n")[0] + "hosts: []\n",
		"bad port":         strings.Replace(base, "port: 80", "port: 70000", 1),
		"unknown field":    base + "extra: 1\n",
		"bad technique":    base + "mitreTechniques: [X1]\n",
		"bad quantity":     strings.Replace(base, "image: nginx", "image: nginx\n    resources: {cpuLimit: lots}", 1),
		"duplicate host":   base + "  - name: web\n    image: nginx\n    ports: [{name: http, port: 80}]\n",
		"missing duration": strings.Replace(base, "durationMinutes: 10", "durationMinutes: 0", 1),
	}
	for name, doc := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse([]byte(doc)); err == nil {
				t.Fatalf("expected error")
			}
		})
	}
}

func TestEgressValidation(t *testing.T) {
	base := `slug: x
name: X
difficulty: beginner
category: ctf
durationMinutes: 10
objectives: [{id: a, description: b, points: 1}]
hosts: [{name: web, image: nginx, ports: [{name: http, port: 80}]}]
`
	if _, err := Parse([]byte(base + "egress: [{fqdn: updates.example.org, ports: [443]}]\n")); err != nil {
		t.Fatalf("valid egress: %v", err)
	}
	for _, bad := range []string{
		"egress: [{fqdn: 'not a name', ports: [443]}]\n",
		"egress: [{fqdn: example.org, ports: []}]\n",
		"egress: [{fqdn: example.org, ports: [70000]}]\n",
		"egress: [{fqdn: '*.example.org', ports: [443]}]\n",
	} {
		if _, err := Parse([]byte(base + bad)); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}
