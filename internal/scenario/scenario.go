// Package scenario loads and validates range scenario definitions from scenarios/<slug>/scenario.yaml.
//
// The format is versioned by apiVersion. Version 1 (haytham.dev/v1) is described by the JSON Schema in
// spec/scenario.v1.schema.json; Parse checks a document against that schema first, then checks what a
// schema cannot express (references between hosts, networks, objectives and flags).
package scenario

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"

	"k8s.io/apimachinery/pkg/api/resource"
	"sigs.k8s.io/yaml"
)

// APIVersionV1 is the apiVersion of scenario format v1.
const APIVersionV1 = "haytham.dev/v1"

// DefaultNetwork is the implicit segment every host sits on when a scenario declares no networks.
const DefaultNetwork = "default"

// Allowed values for difficulty and category, matching the README schema comments.
var (
	Difficulties = []string{"beginner", "intermediate", "advanced", "expert"}
	Categories   = []string{"red-team", "blue-team", "purple-team", "ctf"}
)

var (
	dnsLabel  = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$`)
	techIDRef = regexp.MustCompile(`^T[0-9]{4}(\.[0-9]{3})?$`)
	fqdn      = regexp.MustCompile(`^([a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)
	sha256Hex = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// Scenario is one exercise: the hosts to run and what trainees must achieve.
type Scenario struct {
	APIVersion      string      `json:"apiVersion"`
	Slug            string      `json:"slug"`
	Name            string      `json:"name"`
	Description     string      `json:"description,omitempty"`
	Difficulty      string      `json:"difficulty"`
	Category        string      `json:"category"`
	DurationMinutes int         `json:"durationMinutes"`
	MitreTechniques []string    `json:"mitreTechniques,omitempty"`
	Objectives      []Objective `json:"objectives"`
	// Networks are the range's segments. Empty means one implicit segment, DefaultNetwork.
	Networks []Network `json:"networks,omitempty"`
	Hosts    []Host    `json:"hosts"`
	// Links allow traffic from one segment to another; hosts on the same segment always reach each other.
	Links    []Link    `json:"links,omitempty"`
	Attacker *Attacker `json:"attacker,omitempty"`
	// Flags are secrets planted in the range, kept only as SHA-256 digests.
	Flags []Flag `json:"flags,omitempty"`
	// Traffic are background users that keep the range busy (Plan 12).
	Traffic []Traffic `json:"traffic,omitempty"`
	// Emulation runs an automated adversary against the range (Plan 15).
	Emulation *Emulation `json:"emulation,omitempty"`
	// Egress lists internet destinations the range may reach, by name. Everything else stays blocked.
	// It needs the Cilium policy engine.
	Egress []Egress `json:"egress,omitempty"`
}

// Network is one segment of the range (for example dmz, app, data).
type Network struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	// CIDR is the segment's IPv4 subnet. Container hosts ignore it; routed segments (Plan 11) use it.
	CIDR string `json:"cidr,omitempty"`
}

// Link allows TCP on Ports from hosts on network From to hosts on network To.
type Link struct {
	From        string  `json:"from"`
	To          string  `json:"to"`
	Ports       []int32 `json:"ports"`
	Description string  `json:"description,omitempty"`
}

// Attacker places the per-range attacker box. A nil Attacker, or one with no networks, sits on every
// segment.
type Attacker struct {
	Networks []string `json:"networks,omitempty"`
}

// Flag is a secret a trainee finds to prove an objective. Only its digest is kept in the scenario.
type Flag struct {
	ID        string `json:"id"`
	Objective string `json:"objective"`
	Host      string `json:"host,omitempty"`
	SHA256    string `json:"sha256"`
}

// CalderaHost is the reserved host name of a range's Caldera server.
const CalderaHost = "caldera"

// Emulation puts a Caldera server in the range and Sandcat agents on Agents.
type Emulation struct {
	Agents []string `json:"agents"`
	// Adversaries are Caldera adversary names or ids suggested for the scenario.
	Adversaries []string `json:"adversaries,omitempty"`
}

// Traffic actions, the states of a generator's Markov chain.
const (
	ActionBrowse = "browse"
	ActionSearch = "search"
	ActionLogin  = "login"
	ActionUpload = "upload"
)

// TrafficActions lists the actions in a fixed order.
var TrafficActions = []string{ActionBrowse, ActionSearch, ActionLogin, ActionUpload}

// TrafficPrefix starts the name of a traffic generator's Deployment.
const TrafficPrefix = "traffic-"

// Traffic is a group of simulated users that send requests to one host.
type Traffic struct {
	Name   string        `json:"name"`
	Target TrafficTarget `json:"target"`
	// Users is the number of independent users (cookie jars), default 1.
	Users int `json:"users,omitempty"`
	// RatePerMinute is the total request rate across users, default 30.
	RatePerMinute int `json:"ratePerMinute,omitempty"`
	// Networks are the segments the generator sits on; default the target host's.
	Networks    []string                      `json:"networks,omitempty"`
	Actions     TrafficActionSet              `json:"actions"`
	Transitions map[string]map[string]float64 `json:"transitions,omitempty"`
	Network     *NetworkConditions            `json:"network,omitempty"`
}

// TrafficTarget is the host and port a generator talks to.
type TrafficTarget struct {
	Host   string `json:"host"`
	Port   int32  `json:"port"`
	Scheme string `json:"scheme,omitempty"`
}

// TrafficActionSet configures the actions a generator's users take.
type TrafficActionSet struct {
	Browse *BrowseAction `json:"browse,omitempty"`
	Search *SearchAction `json:"search,omitempty"`
	Login  *LoginAction  `json:"login,omitempty"`
	Upload *UploadAction `json:"upload,omitempty"`
}

// Enabled lists the configured actions in TrafficActions order.
func (a TrafficActionSet) Enabled() []string {
	var out []string
	for _, name := range TrafficActions {
		if a.Has(name) {
			out = append(out, name)
		}
	}
	return out
}

// Has reports whether action name is configured.
func (a TrafficActionSet) Has(name string) bool {
	switch name {
	case ActionBrowse:
		return a.Browse != nil
	case ActionSearch:
		return a.Search != nil
	case ActionLogin:
		return a.Login != nil
	case ActionUpload:
		return a.Upload != nil
	}
	return false
}

// BrowseAction fetches one of Paths.
type BrowseAction struct {
	Paths []string `json:"paths"`
}

// SearchAction fetches Path?Param=<one of Terms>.
type SearchAction struct {
	Path  string   `json:"path"`
	Param string   `json:"param"`
	Terms []string `json:"terms"`
}

// LoginAction posts Fields as a form to Path; the user keeps the cookies it gets back.
type LoginAction struct {
	Path   string            `json:"path"`
	Fields map[string]string `json:"fields"`
}

// UploadAction posts a small generated file as multipart field Field, with Fields alongside.
type UploadAction struct {
	Path   string            `json:"path"`
	Field  string            `json:"field"`
	Fields map[string]string `json:"fields,omitempty"`
}

// NetworkConditions are the latency, jitter and loss a generator simulates on its own requests.
type NetworkConditions struct {
	LatencyMs   int     `json:"latencyMs,omitempty"`
	JitterMs    int     `json:"jitterMs,omitempty"`
	LossPercent float64 `json:"lossPercent,omitempty"`
}

// TrafficNetworks are the segments generator g sits on.
func (s Scenario) TrafficNetworks(g Traffic) []string {
	if len(g.Networks) > 0 {
		return g.Networks
	}
	for _, h := range s.Hosts {
		if h.Name == g.Target.Host {
			return s.HostNetworks(h)
		}
	}
	return s.NetworkNames()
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
	Kind  string `json:"kind,omitempty"`
	Image string `json:"image"`
	// Networks are the segments the host sits on; required when the scenario declares networks.
	Networks  []string  `json:"networks,omitempty"`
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
	if s.APIVersion != APIVersionV1 {
		add("apiVersion %q must be %s", s.APIVersion, APIVersionV1)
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
	objectives := map[string]bool{}
	for i, o := range s.Objectives {
		if !dnsLabel.MatchString(o.ID) {
			add("objectives[%d]: id %q must be a DNS label", i, o.ID)
		}
		if objectives[o.ID] {
			add("objectives[%d]: duplicate id %q", i, o.ID)
		}
		objectives[o.ID] = true
	}
	networks := map[string]bool{}
	var prefixes []netip.Prefix
	for i, n := range s.Networks {
		if !dnsLabel.MatchString(n.Name) {
			add("networks[%d]: name %q must be a DNS label", i, n.Name)
		}
		if networks[n.Name] {
			add("networks[%d]: duplicate name %q", i, n.Name)
		}
		networks[n.Name] = true
		if n.CIDR == "" {
			continue
		}
		p, err := netip.ParsePrefix(n.CIDR)
		if err != nil || !p.Addr().Is4() || p.Masked() != p {
			add("networks[%d]: cidr %q must be an IPv4 network address with a prefix length", i, n.CIDR)
			continue
		}
		for _, q := range prefixes {
			if p.Overlaps(q) {
				add("networks[%d]: cidr %s overlaps %s", i, p, q)
			}
		}
		prefixes = append(prefixes, p)
	}
	checkNetworks := func(where string, names []string) {
		for _, n := range names {
			if len(s.Networks) == 0 {
				add("%s: network %q is not declared (the scenario declares no networks)", where, n)
			} else if !networks[n] {
				add("%s: unknown network %q", where, n)
			}
		}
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
		if len(s.Networks) > 0 && len(h.Networks) == 0 {
			add("hosts[%d]: networks is required when the scenario declares networks", i)
		}
		checkNetworks(fmt.Sprintf("hosts[%d]", i), h.Networks)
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
	linkPairs := map[[2]string]bool{}
	for i, l := range s.Links {
		checkNetworks(fmt.Sprintf("links[%d]", i), []string{l.From, l.To})
		if linkPairs[[2]string{l.From, l.To}] {
			add("links[%d]: a link from %s to %s is already declared (list all its ports in one link)", i, l.From, l.To)
		}
		linkPairs[[2]string{l.From, l.To}] = true
		if l.From == l.To {
			add("links[%d]: from and to are the same network %q (hosts on one network already reach each other)", i, l.From)
		}
		if len(l.Ports) == 0 {
			add("links[%d]: at least one port is required", i)
		}
		for _, p := range l.Ports {
			if p < 1 || p > 65535 {
				add("links[%d]: port %d out of range", i, p)
			}
		}
	}
	if s.Attacker != nil {
		checkNetworks("attacker", s.Attacker.Networks)
	}
	flags := map[string]bool{}
	for i, f := range s.Flags {
		if !dnsLabel.MatchString(f.ID) {
			add("flags[%d]: id %q must be a DNS label", i, f.ID)
		}
		if flags[f.ID] {
			add("flags[%d]: duplicate id %q", i, f.ID)
		}
		flags[f.ID] = true
		if !objectives[f.Objective] {
			add("flags[%d]: unknown objective %q", i, f.Objective)
		}
		if f.Host != "" && !seen[f.Host] {
			add("flags[%d]: unknown host %q", i, f.Host)
		}
		if !sha256Hex.MatchString(f.SHA256) {
			add("flags[%d]: sha256 must be 64 lowercase hex characters", i)
		}
	}
	if e := s.Emulation; e != nil {
		if len(e.Agents) == 0 {
			add("emulation: at least one agent host is required")
		}
		if seen[CalderaHost] {
			add("emulation: the host name %q is reserved for the Caldera server", CalderaHost)
		}
		for _, a := range e.Agents {
			i := slices.IndexFunc(s.Hosts, func(h Host) bool { return h.Name == a })
			switch {
			case i < 0:
				add("emulation: unknown agent host %q", a)
			case s.Hosts[i].IsVM():
				add("emulation: agent host %q is a vm; agents go on container hosts", a)
			}
		}
	}
	generators := map[string]bool{}
	for i, g := range s.Traffic {
		where := fmt.Sprintf("traffic[%d]", i)
		if !dnsLabel.MatchString(g.Name) || len(g.Name) > 40 {
			add("%s: name %q must be a DNS label of at most 40 characters", where, g.Name)
		}
		if generators[g.Name] {
			add("%s: duplicate name %q", where, g.Name)
		}
		generators[g.Name] = true
		if seen[TrafficPrefix+g.Name] {
			add("%s: name %q clashes with host %q", where, g.Name, TrafficPrefix+g.Name)
		}
		var target *Host
		for j := range s.Hosts {
			if s.Hosts[j].Name == g.Target.Host {
				target = &s.Hosts[j]
			}
		}
		if target == nil {
			add("%s: unknown target host %q", where, g.Target.Host)
		} else if !slices.ContainsFunc(target.Ports, func(p Port) bool { return p.Port == g.Target.Port }) {
			add("%s: host %q has no port %d", where, g.Target.Host, g.Target.Port)
		}
		if g.Target.Scheme != "" && g.Target.Scheme != "http" && g.Target.Scheme != "https" {
			add("%s: scheme %q must be http or https", where, g.Target.Scheme)
		}
		if g.Users < 0 || g.Users > 50 {
			add("%s: users must be between 1 and 50", where)
		}
		if g.RatePerMinute < 0 || g.RatePerMinute > 6000 {
			add("%s: ratePerMinute must be between 1 and 6000", where)
		}
		checkNetworks(where, g.Networks)
		if len(g.Actions.Enabled()) == 0 {
			add("%s: at least one action is required", where)
		}
		for from, next := range g.Transitions {
			if !g.Actions.Has(from) {
				add("%s: transitions from %q, which is not a configured action", where, from)
			}
			var total float64
			for to, w := range next {
				if !g.Actions.Has(to) {
					add("%s: transition %s -> %s goes to an action that is not configured", where, from, to)
				}
				if w < 0 {
					add("%s: transition %s -> %s has a negative weight", where, from, to)
				}
				total += w
			}
			if total <= 0 {
				add("%s: transitions from %q have no positive weight", where, from)
			}
		}
		if n := g.Network; n != nil && (n.LatencyMs < 0 || n.JitterMs < 0 || n.LossPercent < 0 || n.LossPercent > 100) {
			add("%s: network conditions out of range", where)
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

// Topology returns the network_topology document stored with the scenario: hosts as nodes, segments as
// subnets, and the allowed links between segments. Flag digests are not part of it.
func (s Scenario) Topology() json.RawMessage {
	type node struct {
		Name     string   `json:"name"`
		Kind     string   `json:"kind"`
		Image    string   `json:"image"`
		Networks []string `json:"networks"`
		Ports    []Port   `json:"ports"`
	}
	nodes := make([]node, 0, len(s.Hosts))
	for _, h := range s.Hosts {
		nodes = append(nodes, node{Name: h.Name, Kind: h.KindOrDefault(), Image: h.Image, Networks: s.HostNetworks(h), Ports: h.Ports})
	}
	subnets := s.Networks
	if len(subnets) == 0 {
		subnets = []Network{{Name: DefaultNetwork}}
	}
	links := s.Links
	if links == nil {
		links = []Link{}
	}
	b, _ := json.Marshal(map[string]any{
		"apiVersion": s.APIVersion,
		"nodes":      nodes,
		"subnets":    subnets,
		"links":      links,
		"attacker":   map[string]any{"networks": s.AttackerNetworks()},
	})
	return b
}

// NetworkNames are the names of the scenario's segments, DefaultNetwork when none are declared.
func (s Scenario) NetworkNames() []string {
	if len(s.Networks) == 0 {
		return []string{DefaultNetwork}
	}
	names := make([]string, 0, len(s.Networks))
	for _, n := range s.Networks {
		names = append(names, n.Name)
	}
	return names
}

// HostNetworks are the segments host h sits on.
func (s Scenario) HostNetworks(h Host) []string {
	if len(s.Networks) == 0 || len(h.Networks) == 0 {
		return []string{DefaultNetwork}
	}
	return h.Networks
}

// AttackerNetworks are the segments the attacker box sits on: every segment unless the scenario says.
func (s Scenario) AttackerNetworks() []string {
	if s.Attacker == nil || len(s.Attacker.Networks) == 0 {
		return s.NetworkNames()
	}
	return s.Attacker.Networks
}

// Parse decodes and validates one scenario document (YAML or JSON).
func Parse(data []byte) (Scenario, error) {
	doc, err := yaml.YAMLToJSON(data)
	if err != nil {
		return Scenario{}, err
	}
	if err := validateSchema(doc); err != nil {
		return Scenario{}, err
	}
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
