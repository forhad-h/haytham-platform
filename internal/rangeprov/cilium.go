package rangeprov

import (
	"fmt"
	"strconv"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/forhad-h/haytham-platform/internal/scenario"
)

// PolicyEngine selects which policy objects isolate a range.
type PolicyEngine string

// Policy engines.
const (
	// PolicyKubernetes uses networking.k8s.io NetworkPolicy: portable, but no FQDN or L7 rules.
	PolicyKubernetes PolicyEngine = "kubernetes"
	// PolicyCilium uses CiliumNetworkPolicy: the same isolation, plus FQDN egress rules and a DNS proxy
	// whose lookups Hubble can see. Needs Cilium as the CNI.
	PolicyCilium PolicyEngine = "cilium"
)

// CiliumNetworkPolicyGVR names the CiliumNetworkPolicy resource.
var CiliumNetworkPolicyGVR = schema.GroupVersionResource{Group: "cilium.io", Version: "v2", Resource: "ciliumnetworkpolicies"}

func ciliumPolicy(t Target, sc scenario.Scenario, name string, spec map[string]any) *unstructured.Unstructured {
	labels := map[string]any{}
	for k, v := range baseLabels(t, sc) {
		labels[k] = v
	}
	return &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "cilium.io/v2",
		"kind":       "CiliumNetworkPolicy",
		"metadata":   map[string]any{"name": name, "namespace": NamespaceFor(t.RunID), "labels": labels},
		"spec":       spec,
	}}
}

func toPorts(protocol string, ports ...int32) []any {
	list := make([]any, 0, len(ports))
	for _, p := range ports {
		list = append(list, map[string]any{"port": strconv.Itoa(int(p)), "protocol": protocol})
	}
	return list
}

// BuildCiliumPolicies isolates a range with CiliumNetworkPolicies equivalent to BuildNetworkPolicies and
// the gateway policies. Any policy that selects an endpoint makes Cilium deny every other flow in that
// direction, so selecting all endpoints in both directions is the default deny.
//
//   - allow-same-namespace: ingress and egress between the range's own pods, or, when the scenario
//     declares networks, segment-<net> and link-<from>-to-<to>-* policies (see segments.go).
//   - allow-dns-egress: lookups to kube-dns, through Cilium's DNS proxy (needed for FQDN rules and visible
//     in Hubble).
//   - allow-gateway-<host>: the access gateway may reach a host's exposed ports.
//   - allow-egress-fqdn: the scenario's allowed internet destinations, by name.
func BuildCiliumPolicies(t Target, sc scenario.Scenario, gw Gateway) []*unstructured.Unstructured {
	all := map[string]any{}
	// The emulation server (Caldera) is left out of the range-wide allow; its agent hosts reach it
	// through its own policies (caldera.go), and nothing else does.
	notEmulation := map[string]any{"matchExpressions": []any{map[string]any{"key": LabelRole, "operator": "NotIn", "values": []any{RoleEmulation}}}}
	sameNS := []any{notEmulation} // same namespace, minus the emulation server
	var out []*unstructured.Unstructured
	if segmented(sc) {
		// Any policy that selects an endpoint turns on default deny for it, so pods on no segment
		// still need a policy that selects them; the DNS policy below selects every endpoint.
		out = append(out, buildSegmentCiliumPolicies(t, sc)...)
	} else {
		out = append(out, ciliumPolicy(t, sc, PolicySameNamespace, map[string]any{
			"endpointSelector": notEmulation,
			"ingress":          []any{map[string]any{"fromEndpoints": sameNS}},
			"egress":           []any{map[string]any{"toEndpoints": sameNS}},
		}))
	}
	out = append(out,
		ciliumPolicy(t, sc, PolicyDNS, map[string]any{
			"endpointSelector": all,
			"egress": []any{map[string]any{
				"toEndpoints": []any{map[string]any{"matchLabels": map[string]any{
					"k8s:io.kubernetes.pod.namespace": "kube-system",
					"k8s:k8s-app":                     "kube-dns",
				}}},
				"toPorts": []any{map[string]any{
					"ports": append(toPorts("UDP", 53), toPorts("TCP", 53)...),
					"rules": map[string]any{"dns": []any{map[string]any{"matchPattern": "*"}}},
				}},
			}},
		}),
	)

	if gw.Enabled() {
		from := map[string]any{"matchLabels": map[string]any{"k8s:io.kubernetes.pod.namespace": gw.Namespace}}
		for k, v := range gw.PodLabels {
			from["matchLabels"].(map[string]any)["k8s:"+k] = v
		}
		hosts, ports := gw.exposedPorts(t, sc)
		for _, h := range hosts {
			out = append(out, ciliumPolicy(t, sc, PolicyGatewayPrefix+h, map[string]any{
				"endpointSelector": map[string]any{"matchLabels": map[string]any{LabelHost: h}},
				"ingress": []any{map[string]any{
					"fromEndpoints": []any{from},
					"toPorts":       []any{map[string]any{"ports": toPorts("TCP", ports[h]...)}},
				}},
			}))
		}
	}

	if len(sc.Egress) > 0 {
		rules := make([]any, 0, len(sc.Egress))
		for _, e := range sc.Egress {
			rules = append(rules, map[string]any{
				"toFQDNs": []any{map[string]any{"matchName": e.FQDN}},
				"toPorts": []any{map[string]any{"ports": toPorts("TCP", e.Ports...)}},
			})
		}
		out = append(out, ciliumPolicy(t, sc, PolicyEgressFQDN, map[string]any{"endpointSelector": all, "egress": rules}))
	}
	return out
}

// PolicyEgressFQDN names the policy holding a scenario's allowed internet destinations.
const PolicyEgressFQDN = "allow-egress-fqdn"

// exposedPorts lists the hosts with exposed ports and those ports, in scenario order.
func (g Gateway) exposedPorts(t Target, sc scenario.Scenario) ([]string, map[string][]int32) {
	var hosts []string
	ports := map[string][]int32{}
	seen := map[string]bool{}
	for _, r := range g.routes(t.RunID, sc) {
		key := r.host.Name + "/" + r.port.Name
		if seen[key] {
			continue
		}
		seen[key] = true
		if _, ok := ports[r.host.Name]; !ok {
			hosts = append(hosts, r.host.Name)
		}
		ports[r.host.Name] = append(ports[r.host.Name], r.port.Port)
	}
	return hosts, ports
}

// errNeedsCilium is returned when a scenario asks for what only Cilium policies can express.
func errNeedsCilium(sc scenario.Scenario) error {
	return fmt.Errorf("scenario %s allows egress by name (egress:), which needs --policy-engine=cilium", sc.Slug)
}
