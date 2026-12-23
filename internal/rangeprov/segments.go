package rangeprov

import (
	"fmt"

	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/util/intstr"

	"github.com/forhad-h/haytham-platform/internal/scenario"
)

// Network segments (Plan 10). A scenario that declares networks gets one label per segment on every pod
// that sits on it, and the policy that lets a range's pods talk to each other is replaced by:
//
//   - segment-<net>: pods on a segment reach each other on any port.
//   - link-<from>-to-<to>-egress / -ingress: pods on <from> reach pods on <to> on the link's ports.
//
// Everything else between segments stays blocked by the range's default deny. A host on two segments
// (a jump box) carries both labels. Scenarios without networks keep the single allow-same-namespace
// policy, which is the same thing for one segment.

// SegmentLabelPrefix starts the label that marks a pod as sitting on a segment.
const SegmentLabelPrefix = "segment.haytham.io/"

// Names of the segment policies.
const (
	PolicySegmentPrefix = "segment-"
	PolicyLinkPrefix    = "link-"
)

// SegmentLabel is the label key for segment net.
func SegmentLabel(net string) string { return SegmentLabelPrefix + net }

// segmented reports whether the scenario's ranges are split into segments.
func segmented(sc scenario.Scenario) bool { return len(sc.Networks) > 0 }

// addSegmentLabels marks labels with the given segments, when the scenario is segmented.
func addSegmentLabels(labels map[string]string, sc scenario.Scenario, nets []string) {
	if !segmented(sc) {
		return
	}
	for _, n := range nets {
		labels[SegmentLabel(n)] = "true"
	}
}

func linkName(l scenario.Link, dir string) string {
	return fmt.Sprintf("%s%s-to-%s-%s", PolicyLinkPrefix, l.From, l.To, dir)
}

func segmentSelector(net string) metav1.LabelSelector {
	return metav1.LabelSelector{MatchLabels: map[string]string{SegmentLabel(net): "true"}}
}

// buildSegmentNetworkPolicies returns the NetworkPolicies for a segmented scenario.
func buildSegmentNetworkPolicies(t Target, sc scenario.Scenario) []*networkingv1.NetworkPolicy {
	ns := NamespaceFor(t.RunID)
	meta := func(name string) metav1.ObjectMeta {
		return metav1.ObjectMeta{Name: name, Namespace: ns, Labels: baseLabels(t, sc)}
	}
	both := []networkingv1.PolicyType{networkingv1.PolicyTypeIngress, networkingv1.PolicyTypeEgress}
	var out []*networkingv1.NetworkPolicy
	for _, n := range sc.NetworkNames() {
		sel := segmentSelector(n)
		peers := []networkingv1.NetworkPolicyPeer{{PodSelector: &sel}}
		out = append(out, &networkingv1.NetworkPolicy{
			ObjectMeta: meta(PolicySegmentPrefix + n),
			Spec: networkingv1.NetworkPolicySpec{
				PodSelector: sel,
				PolicyTypes: both,
				Ingress:     []networkingv1.NetworkPolicyIngressRule{{From: peers}},
				Egress:      []networkingv1.NetworkPolicyEgressRule{{To: peers}},
			},
		})
	}
	for _, l := range sc.Links {
		from, to := segmentSelector(l.From), segmentSelector(l.To)
		tcp := corev1.ProtocolTCP
		ports := make([]networkingv1.NetworkPolicyPort, 0, len(l.Ports))
		for _, p := range l.Ports {
			port := intstr.FromInt32(p)
			ports = append(ports, networkingv1.NetworkPolicyPort{Protocol: &tcp, Port: &port})
		}
		out = append(out,
			&networkingv1.NetworkPolicy{
				ObjectMeta: meta(linkName(l, "egress")),
				Spec: networkingv1.NetworkPolicySpec{
					PodSelector: from,
					PolicyTypes: []networkingv1.PolicyType{networkingv1.PolicyTypeEgress},
					Egress:      []networkingv1.NetworkPolicyEgressRule{{To: []networkingv1.NetworkPolicyPeer{{PodSelector: &to}}, Ports: ports}},
				},
			},
			&networkingv1.NetworkPolicy{
				ObjectMeta: meta(linkName(l, "ingress")),
				Spec: networkingv1.NetworkPolicySpec{
					PodSelector: to,
					PolicyTypes: []networkingv1.PolicyType{networkingv1.PolicyTypeIngress},
					Ingress:     []networkingv1.NetworkPolicyIngressRule{{From: []networkingv1.NetworkPolicyPeer{{PodSelector: &from}}, Ports: ports}},
				},
			},
		)
	}
	return out
}

// buildSegmentCiliumPolicies is buildSegmentNetworkPolicies as CiliumNetworkPolicies. Endpoint selectors
// in a namespaced CiliumNetworkPolicy only match the policy's own namespace, so nothing here reaches
// another range.
func buildSegmentCiliumPolicies(t Target, sc scenario.Scenario) []*unstructured.Unstructured {
	sel := func(net string) map[string]any {
		return map[string]any{"matchLabels": map[string]any{SegmentLabel(net): "true"}}
	}
	var out []*unstructured.Unstructured
	for _, n := range sc.NetworkNames() {
		out = append(out, ciliumPolicy(t, sc, PolicySegmentPrefix+n, map[string]any{
			"endpointSelector": sel(n),
			"ingress":          []any{map[string]any{"fromEndpoints": []any{sel(n)}}},
			"egress":           []any{map[string]any{"toEndpoints": []any{sel(n)}}},
		}))
	}
	for _, l := range sc.Links {
		ports := []any{map[string]any{"ports": toPorts("TCP", l.Ports...)}}
		out = append(out,
			ciliumPolicy(t, sc, linkName(l, "egress"), map[string]any{
				"endpointSelector": sel(l.From),
				"egress":           []any{map[string]any{"toEndpoints": []any{sel(l.To)}, "toPorts": ports}},
			}),
			ciliumPolicy(t, sc, linkName(l, "ingress"), map[string]any{
				"endpointSelector": sel(l.To),
				"ingress":          []any{map[string]any{"fromEndpoints": []any{sel(l.From)}, "toPorts": ports}},
			}),
		)
	}
	return out
}
