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
apiVersion: haytham.dev/v1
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
		"no apiVersion":    strings.Replace(base, "apiVersion: haytham.dev/v1\n", "", 1),
		"future version":   strings.Replace(base, "haytham.dev/v1", "haytham.dev/v2", 1),
		"duplicate obj":    strings.Replace(base, "objectives: [{id: a, description: b, points: 1}]", "objectives: [{id: a, description: b, points: 1}, {id: a, description: c, points: 1}]", 1),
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
	base := `apiVersion: haytham.dev/v1
slug: x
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

const segmented = `apiVersion: haytham.dev/v1
slug: shop
name: Shop
difficulty: intermediate
category: red-team
durationMinutes: 60
objectives:
  - {id: dump-db, description: Read the orders table, points: 100}
networks:
  - {name: dmz, cidr: 10.10.1.0/24}
  - {name: app, cidr: 10.10.2.0/24}
  - {name: data}
hosts:
  - {name: web, image: nginx, networks: [dmz], ports: [{name: http, port: 80, expose: true}]}
  - {name: api, image: api, networks: [app], ports: [{name: http, port: 8080}]}
  - {name: db, image: postgres, networks: [data], ports: [{name: pg, port: 5432}]}
links:
  - {from: dmz, to: app, ports: [8080]}
  - {from: app, to: data, ports: [5432]}
attacker:
  networks: [dmz]
flags:
  - id: orders
    objective: dump-db
    host: db
    sha256: 2c26b46b68ffc68ff99b453c1d30413413422d706483bfa0f98a5e886266e7ae
`

func TestSegmentedScenario(t *testing.T) {
	s, err := Parse([]byte(segmented))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if got := s.AttackerNetworks(); len(got) != 1 || got[0] != "dmz" {
		t.Errorf("attacker networks = %v", got)
	}
	var topo struct {
		Subnets []Network `json:"subnets"`
		Links   []Link    `json:"links"`
		Nodes   []struct {
			Name     string   `json:"name"`
			Networks []string `json:"networks"`
		} `json:"nodes"`
	}
	if err := json.Unmarshal(s.Topology(), &topo); err != nil {
		t.Fatal(err)
	}
	if len(topo.Subnets) != 3 || len(topo.Links) != 2 || topo.Nodes[2].Networks[0] != "data" {
		t.Errorf("topology = %s", s.Topology())
	}
	if strings.Contains(string(s.Topology()), "2c26b46b") {
		t.Errorf("topology leaks flag digests: %s", s.Topology())
	}
}

func TestDefaultNetwork(t *testing.T) {
	cat, err := LoadDir("../../scenarios")
	if err != nil {
		t.Fatal(err)
	}
	d := cat["dvwa"]
	if got := d.HostNetworks(d.Hosts[0]); len(got) != 1 || got[0] != DefaultNetwork {
		t.Errorf("host networks = %v", got)
	}
	if got := d.AttackerNetworks(); len(got) != 1 || got[0] != DefaultNetwork {
		t.Errorf("attacker networks = %v", got)
	}
}

func TestSegmentedRejects(t *testing.T) {
	cases := map[string][2]string{
		"unknown host network": {"networks: [app], ports: [{name: http, port: 8080}]", "networks: [nope], ports: [{name: http, port: 8080}]"},
		"host without network": {"{name: api, image: api, networks: [app],", "{name: api, image: api,"},
		"unknown link target":  {"{from: app, to: data, ports: [5432]}", "{from: app, to: vault, ports: [5432]}"},
		"self link":            {"{from: app, to: data, ports: [5432]}", "{from: app, to: app, ports: [5432]}"},
		"link without ports":   {"{from: app, to: data, ports: [5432]}", "{from: app, to: data, ports: []}"},
		"duplicate link":       {"{from: app, to: data, ports: [5432]}", "{from: dmz, to: app, ports: [9090]}"},
		"overlapping cidr":     {"cidr: 10.10.2.0/24", "cidr: 10.10.0.0/16"},
		"host bits in cidr":    {"cidr: 10.10.2.0/24", "cidr: 10.10.2.7/24"},
		"bad cidr":             {"cidr: 10.10.2.0/24", "cidr: 10.10.2.0/33"},
		"duplicate network":    {"{name: data}", "{name: app}"},
		"attacker unknown net": {"networks: [dmz]\nflags", "networks: [lan]\nflags"},
		"flag unknown obj":     {"objective: dump-db", "objective: nope"},
		"flag unknown host":    {"host: db\n", "host: cache\n"},
		"flag bad digest":      {"sha256: 2c26b46b", "sha256: ZZ26b46b"},
		"flag plaintext":       {"sha256: 2c26b46b68ffc68ff99b453c1d30413413422d706483bfa0f98a5e886266e7ae", "value: FLAG{x}"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			doc := strings.Replace(segmented, c[0], c[1], 1)
			if doc == segmented {
				t.Fatalf("replacement %q did not apply", c[0])
			}
			if _, err := Parse([]byte(doc)); err == nil {
				t.Fatalf("expected error")
			}
		})
	}
}

// TestValidateWithoutSchema covers the checks a JSON Schema cannot express, on a value built in Go.
func TestValidateWithoutSchema(t *testing.T) {
	s, err := Parse([]byte(segmented))
	if err != nil {
		t.Fatal(err)
	}
	s.Hosts[0].Networks = []string{"lan"}
	s.Links = append(s.Links, Link{From: "data", To: "dmz", Ports: []int32{22}})
	s.Flags[0].Objective = "nope"
	err = s.Validate()
	if err == nil {
		t.Fatal("expected errors")
	}
	for _, want := range []string{`unknown network "lan"`, `unknown objective "nope"`} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q lacks %q", err, want)
		}
	}
}

func TestSchemaIsEmbedded(t *testing.T) {
	var doc map[string]any
	if err := json.Unmarshal(Schema(), &doc); err != nil || doc["title"] == nil {
		t.Fatalf("schema: %v", err)
	}
}

func TestTrafficValidation(t *testing.T) {
	cat, err := LoadDir("../../scenarios")
	if err != nil {
		t.Fatal(err)
	}
	busy := cat["dvwa-busy"]
	if len(busy.Traffic) != 1 || len(busy.Traffic[0].Actions.Enabled()) != 4 {
		t.Fatalf("dvwa-busy traffic = %+v", busy.Traffic)
	}
	seg, err := Parse([]byte(segmented))
	if err != nil {
		t.Fatal(err)
	}
	seg.Traffic = []Traffic{{Name: "users", Target: TrafficTarget{Host: "api", Port: 8080}, Actions: TrafficActionSet{Browse: &BrowseAction{Paths: []string{"/"}}}}}
	if err := seg.Validate(); err != nil {
		t.Fatal(err)
	}
	if got := seg.TrafficNetworks(seg.Traffic[0]); len(got) != 1 || got[0] != "app" {
		t.Errorf("generator networks = %v, want the target's [app]", got)
	}
	bad := map[string]func(*Traffic){
		"unknown host":        func(g *Traffic) { g.Target.Host = "nope" },
		"unknown port":        func(g *Traffic) { g.Target.Port = 9 },
		"no actions":          func(g *Traffic) { g.Actions = TrafficActionSet{} },
		"unknown network":     func(g *Traffic) { g.Networks = []string{"lan"} },
		"transition to unset": func(g *Traffic) { g.Transitions = map[string]map[string]float64{"browse": {"login": 1}} },
		"zero weights":        func(g *Traffic) { g.Transitions = map[string]map[string]float64{"browse": {"browse": 0}} },
		"loss over 100":       func(g *Traffic) { g.Network = &NetworkConditions{LossPercent: 101} },
	}
	for name, mutate := range bad {
		t.Run(name, func(t *testing.T) {
			s := seg
			g := s.Traffic[0]
			mutate(&g)
			s.Traffic = []Traffic{g}
			if err := s.Validate(); err == nil {
				t.Fatal("expected error")
			}
		})
	}
	clash := seg
	clash.Hosts = append(append([]Host{}, seg.Hosts...), Host{Name: "traffic-users", Image: "x", Networks: []string{"app"}, Ports: []Port{{Name: "p", Port: 1}}})
	if err := clash.Validate(); err == nil {
		t.Error("accepted a host named like the generator")
	}
}

func TestEmulationValidation(t *testing.T) {
	cat, err := LoadDir("../../scenarios")
	if err != nil {
		t.Fatal(err)
	}
	if e := cat["dvwa-busy"].Emulation; e == nil || e.Agents[0] != "dvwa" {
		t.Fatalf("dvwa-busy emulation = %+v", e)
	}
	base := cat["dvwa-busy"]
	for name, e := range map[string]*Emulation{
		"unknown host": {Agents: []string{"nope"}},
		"no agents":    {Agents: nil},
	} {
		s := base
		s.Emulation = e
		if err := s.Validate(); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
	vm := cat["vm-demo"]
	vm.Emulation = &Emulation{Agents: []string{"target"}}
	if err := vm.Validate(); err == nil {
		t.Error("accepted a vm agent host")
	}
}
