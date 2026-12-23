package rangeprov

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/forhad-h/haytham-platform/internal/scenario"
)

func segmentedScenario(t *testing.T) scenario.Scenario {
	t.Helper()
	data, err := os.ReadFile("../../scenarios/juice-shop-segments/scenario.yaml")
	if err != nil {
		t.Fatal(err)
	}
	sc, err := scenario.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	return sc
}

func TestSegmentNetworkPolicies(t *testing.T) {
	ctx := context.Background()
	p, cs := newProv(t)
	p.AttackerImage = "netshoot"
	sc := segmentedScenario(t)
	ns, err := p.Provision(ctx, Target{RunID: uuid.New(), TeamID: uuid.New()}, sc)
	if err != nil {
		t.Fatal(err)
	}

	for host, want := range map[string]string{"shop": "dmz", "api": "app", "db": "data", AttackerHost: "internet"} {
		d, err := cs.AppsV1().Deployments(ns).Get(ctx, host, metav1.GetOptions{})
		if err != nil {
			t.Fatal(err)
		}
		labels := d.Spec.Template.Labels
		if labels[SegmentLabel(want)] != "true" {
			t.Errorf("%s pod labels %v lack segment %s", host, labels, want)
		}
		for _, other := range []string{"internet", "dmz", "app", "data"} {
			if other != want && labels[SegmentLabel(other)] != "" {
				t.Errorf("%s is also on %s", host, other)
			}
		}
	}

	nps, _ := cs.NetworkingV1().NetworkPolicies(ns).List(ctx, metav1.ListOptions{})
	names := map[string]bool{}
	for _, np := range nps.Items {
		names[np.Name] = true
		if np.Name == PolicySameNamespace {
			t.Error("segmented range still allows all pods to talk to each other")
		}
		for _, r := range np.Spec.Ingress {
			for _, f := range r.From {
				if f.NamespaceSelector != nil {
					t.Errorf("%s admits other namespaces", np.Name)
				}
			}
		}
	}
	for _, want := range []string{
		PolicyDefaultDeny, PolicyDNS, "segment-internet", "segment-dmz", "segment-app", "segment-data",
		"link-internet-to-dmz-egress", "link-internet-to-dmz-ingress",
		"link-dmz-to-app-egress", "link-dmz-to-app-ingress", "link-app-to-data-egress", "link-app-to-data-ingress",
	} {
		if !names[want] {
			t.Errorf("missing policy %s; have %v", want, names)
		}
	}
	if names["link-dmz-to-data-egress"] || names["link-internet-to-app-egress"] {
		t.Error("only adjacent segments are linked")
	}

	in, _ := cs.NetworkingV1().NetworkPolicies(ns).Get(ctx, "link-dmz-to-app-ingress", metav1.GetOptions{})
	rule := in.Spec.Ingress[0]
	if in.Spec.PodSelector.MatchLabels[SegmentLabel("app")] != "true" ||
		rule.From[0].PodSelector.MatchLabels[SegmentLabel("dmz")] != "true" ||
		len(rule.Ports) != 1 || rule.Ports[0].Port.IntValue() != 5000 {
		t.Errorf("dmz -> app ingress = %+v", in.Spec)
	}
}

func TestUnsegmentedKeepsSameNamespacePolicy(t *testing.T) {
	sc := testScenario()
	got := map[string]bool{}
	for _, np := range BuildNetworkPolicies(Target{RunID: uuid.New(), TeamID: uuid.New()}, sc) {
		got[np.Name] = true
	}
	if !got[PolicySameNamespace] || len(got) != 3 {
		t.Errorf("policies = %v", got)
	}
	d, err := BuildDeployment(Target{RunID: uuid.New()}, sc, sc.Hosts[0])
	if err != nil {
		t.Fatal(err)
	}
	for k := range d.Spec.Template.Labels {
		if len(k) > len(SegmentLabelPrefix) && k[:len(SegmentLabelPrefix)] == SegmentLabelPrefix {
			t.Errorf("unsegmented host got segment label %s", k)
		}
	}
}

func TestSegmentCiliumPolicies(t *testing.T) {
	sc := segmentedScenario(t)
	byName := map[string]*unstructured.Unstructured{}
	for _, cnp := range BuildCiliumPolicies(Target{RunID: uuid.New(), TeamID: uuid.New()}, sc, DefaultGateway()) {
		byName[cnp.GetName()] = cnp
	}
	if _, ok := byName[PolicySameNamespace]; ok {
		t.Error("segmented range still has allow-same-namespace")
	}
	for _, want := range []string{PolicyDNS, "segment-dmz", "link-app-to-data-egress", "link-app-to-data-ingress", PolicyGatewayPrefix + "shop"} {
		if _, ok := byName[want]; !ok {
			t.Errorf("missing %s; have %v", want, keys2(byName))
		}
	}
	eg := byName["link-dmz-to-app-egress"]
	sel, _, _ := unstructured.NestedStringMap(eg.Object, "spec", "endpointSelector", "matchLabels")
	rules, _, _ := unstructured.NestedSlice(eg.Object, "spec", "egress")
	to := rules[0].(map[string]any)["toEndpoints"].([]any)[0].(map[string]any)["matchLabels"].(map[string]any)
	ports := rules[0].(map[string]any)["toPorts"].([]any)[0].(map[string]any)["ports"].([]any)
	if sel[SegmentLabel("dmz")] != "true" || to[SegmentLabel("app")] != "true" || ports[0].(map[string]any)["port"] != "5000" {
		t.Errorf("dmz -> app egress = %v", eg.Object["spec"])
	}
}

func keys2(m map[string]*unstructured.Unstructured) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
