// Package scenario loads and validates range scenario definitions from scenarios/<slug>/scenario.yaml.
package scenario

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"

	"k8s.io/apimachinery/pkg/api/resource"
	"sigs.k8s.io/yaml"
)

// Allowed values for difficulty and category, matching the README schema comments.
var (
	Difficulties = []string{"beginner", "intermediate", "advanced", "expert"}
	Categories   = []string{"red-team", "blue-team", "purple-team", "ctf"}
)

var (
	dnsLabel  = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$`)
	techIDRef = regexp.MustCompile(`^T[0-9]{4}(\.[0-9]{3})?$`)
	fqdn      = regexp.MustCompile(`^([a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)
)

// Scenario is one exercise: the hosts to run and what trainees must achieve.
type Scenario struct {
	Slug            string      `json:"slug"`
	Name            string      `json:"name"`
	Description     string      `json:"description,omitempty"`
	Difficulty      string      `json:"difficulty"`
	Category        string      `json:"category"`
	DurationMinutes int         `json:"durationMinutes"`
	MitreTechniques []string    `json:"mitreTechniques,omitempty"`
	Objectives      []Objective `json:"objectives"`
	Hosts           []Host      `json:"hosts"`
	// Egress lists internet destinations the range may reach, by name. Everything else stays blocked.
	// It needs the Cilium policy engine.
	Egress []Egress `json:"egress,omitempty"`
}

// Egress allows TCP to one host name outside the range.
type Egress struct {
	FQDN  string  `json:"fqdn"`
	Ports []int32 `json:"ports"`
}

// Objective is something a trainee is scored on.
type Objective struct {
	ID          string `json:"id"`
	Description string `json:"description"`
	Points      int    `json:"points"`
}

// Host kinds.
const (
	KindContainer = "container"
	KindVM        = "vm" // a KubeVirt virtual machine booted from a containerDisk image (Plan 08)
)

// Host is one machine in the range: a container, or a KubeVirt VM whose Image is a containerDisk.
type Host struct {
	Name string `json:"name"`
	// Kind is "container" (the default) or "vm".
	Kind      string    `json:"kind,omitempty"`
	Image     string    `json:"image"`
	Ports     []Port    `json:"ports,omitempty"`
	Env       []EnvVar  `json:"env,omitempty"`
	Resources Resources `json:"resources,omitempty"`
	// Readiness is an HTTP path probed on the first port. Empty means a TCP check on the first port.
	Readiness string `json:"readinessPath,omitempty"`
}

// Port is a TCP port the host listens on.
type Port struct {
	Name string `json:"name"`
	Port int32  `json:"port"`
	// Expose makes the port reachable from trainees' browsers through the access gateway (HTTP only).
	Expose bool `json:"expose,omitempty"`
}

// EnvVar is an environment variable set on the host's container.
type EnvVar struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Resources are CPU and memory requests and limits, in Kubernetes quantity syntax.
type Resources struct {
	CPURequest    string `json:"cpuRequest,omitempty"`
	CPULimit      string `json:"cpuLimit,omitempty"`
	MemoryRequest string `json:"memoryRequest,omitempty"`
	MemoryLimit   string `json:"memoryLimit,omitempty"`
}

// Validate checks the scenario is complete and safe to turn into Kubernetes objects.
func (s Scenario) Validate() error {
	var errs []error
	add := func(format string, a ...any) { errs = append(errs, fmt.Errorf(format, a...)) }

	if !dnsLabel.MatchString(s.Slug) {
		add("slug %q must be a DNS label", s.Slug)
	}
	if s.Name == "" {
		add("name is required")
	}
	if !slices.Contains(Difficulties, s.Difficulty) {
		add("difficulty %q must be one of %v", s.Difficulty, Difficulties)
	}
	if !slices.Contains(Categories, s.Category) {
		add("category %q must be one of %v", s.Category, Categories)
	}
	if s.DurationMinutes <= 0 {
		add("durationMinutes must be positive")
	}
	for _, t := range s.MitreTechniques {
		if !techIDRef.MatchString(t) {
			add("mitre technique %q is not an ATT&CK technique ID", t)
		}
	}
	if len(s.Objectives) == 0 {
		add("at least one objective is required")
	}
	if len(s.Hosts) == 0 {
		add("at least one host is required")
	}
	seen := map[string]bool{}
	for i, h := range s.Hosts {
		if !dnsLabel.MatchString(h.Name) {
			add("hosts[%d]: name %q must be a DNS label", i, h.Name)
		}
		if h.Kind != "" && h.Kind != KindContainer && h.Kind != KindVM {
			add("hosts[%d]: kind %q must be container or vm", i, h.Kind)
		}
		if h.Kind == KindVM && (h.Readiness != "" || len(h.Env) > 0) {
			add("hosts[%d]: a vm host takes no readinessPath or env (configure the image instead)", i)
		}
		if h.Name == "attacker" {
			add("hosts[%d]: the name %q is reserved for the attacker box", i, h.Name)
		}
		if seen[h.Name] {
			add("hosts[%d]: duplicate host name %q", i, h.Name)
		}
		seen[h.Name] = true
		if h.Image == "" {
			add("hosts[%d]: image is required", i)
		}
		if len(h.Ports) == 0 {
			add("hosts[%d]: at least one port is required", i)
		}
		for _, p := range h.Ports {
			if p.Port < 1 || p.Port > 65535 {
				add("hosts[%d]: port %d out of range", i, p.Port)
			}
			if !dnsLabel.MatchString(p.Name) || len(p.Name) > 15 {
				add("hosts[%d]: port name %q must be a DNS label of at most 15 characters", i, p.Name)
			}
		}
		for _, q := range []string{h.Resources.CPURequest, h.Resources.CPULimit, h.Resources.MemoryRequest, h.Resources.MemoryLimit} {
			if q == "" {
				continue
			}
			if _, err := resource.ParseQuantity(q); err != nil {
				add("hosts[%d]: invalid resource quantity %q", i, q)
			}
		}
	}
	for i, e := range s.Egress {
		if !fqdn.MatchString(e.FQDN) {
			add("egress[%d]: %q is not a fully qualified host name", i, e.FQDN)
		}
		if len(e.Ports) == 0 {
			add("egress[%d]: at least one port is required", i)
		}
		for _, p := range e.Ports {
			if p < 1 || p > 65535 {
				add("egress[%d]: port %d out of range", i, p)
			}
		}
	}
	return errors.Join(errs...)
}

// Topology returns the network_topology document stored with the scenario.
func (s Scenario) Topology() json.RawMessage {
	type node struct {
		Name  string `json:"name"`
		Kind  string `json:"kind"`
		Image string `json:"image"`
		Ports []Port `json:"ports"`
	}
	nodes := make([]node, 0, len(s.Hosts))
	for _, h := range s.Hosts {
		nodes = append(nodes, node{Name: h.Name, Kind: h.KindOrDefault(), Image: h.Image, Ports: h.Ports})
	}
	b, _ := json.Marshal(map[string]any{"nodes": nodes, "links": []any{}, "subnets": []any{}})
	return b
}

// Parse decodes and validates one scenario document.
func Parse(data []byte) (Scenario, error) {
	var s Scenario
	if err := yaml.UnmarshalStrict(data, &s); err != nil {
		return Scenario{}, err
	}
	if err := s.Validate(); err != nil {
		return Scenario{}, err
	}
	return s, nil
}

// Catalog is the set of scenarios known to the orchestrator, keyed by slug.
type Catalog map[string]Scenario

// List returns scenarios sorted by slug.
func (c Catalog) List() []Scenario {
	out := make([]Scenario, 0, len(c))
	for _, s := range c {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Slug < out[j].Slug })
	return out
}

// LoadDir reads every <dir>/<slug>/scenario.yaml. The directory name must equal the slug.
func LoadDir(dir string) (Catalog, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*", "scenario.yaml"))
	if err != nil {
		return nil, err
	}
	cat := Catalog{}
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		s, err := Parse(data)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", p, err)
		}
		if want := filepath.Base(filepath.Dir(p)); s.Slug != want {
			return nil, fmt.Errorf("%s: slug %q must match its directory %q", p, s.Slug, want)
		}
		cat[s.Slug] = s
	}
	if len(cat) == 0 {
		return nil, fmt.Errorf("no scenarios found under %s", dir)
	}
	return cat, nil
}

// KindOrDefault is the host's kind, container when unset.
func (h Host) KindOrDefault() string {
	if h.Kind == "" {
		return KindContainer
	}
	return h.Kind
}

// IsVM reports whether the host is a KubeVirt VM.
func (h Host) IsVM() bool { return h.Kind == KindVM }
