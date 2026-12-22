package rangeprov

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"

	"github.com/forhad-h/haytham-platform/internal/scenario"
)

func ciliumProv(t *testing.T) (*Provisioner, *dynamicfake.FakeDynamicClient) {
	t.Helper()
	p, _ := newProv(t)
	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(),
		map[schema.GroupVersionResource]string{CiliumNetworkPolicyGVR: "CiliumNetworkPolicyList"})
	p.Dynamic, p.Policies, p.Gateway = dyn, PolicyCilium, DefaultGateway()
	return p, dyn
}

func TestCiliumPolicies(t *testing.T) {
	ctx := context.Background()
	p, dyn := ciliumProv(t)
	sc := exposedScenario()
	sc.Egress = []scenario.Egress{{FQDN: "updates.example.org", Ports: []int32{443}}}

	ns, err := p.Provision(ctx, Target{RunID: uuid.New(), TeamID: uuid.New()}, sc)
	if err != nil {
		t.Fatal(err)
	}
	list, err := dyn.Resource(CiliumNetworkPolicyGVR).Namespace(ns).List(ctx, metav1.ListOptions{})
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]unstructured.Unstructured{}
	for _, item := range list.Items {
		byName[item.GetName()] = item
	}
	for _, want := range []string{PolicySameNamespace, PolicyDNS, PolicyGatewayPrefix + "web", PolicyEgressFQDN} {
		if _, ok := byName[want]; !ok {
			t.Errorf("missing %s; have %v", want, keys(byName))
		}
	}
	if _, ok := byName[PolicyGatewayPrefix+"db"]; ok {
		t.Error("unexposed db got a gateway policy")
	}

	gw := byName[PolicyGatewayPrefix+"web"]
	from, _, _ := unstructured.NestedSlice(gw.Object, "spec", "ingress")
	rule := from[0].(map[string]any)
	sel := rule["fromEndpoints"].([]any)[0].(map[string]any)["matchLabels"].(map[string]any)
	if sel["k8s:io.kubernetes.pod.namespace"] != "haytham-access" || sel["k8s:app.kubernetes.io/name"] != "haytham-gateway" {
		t.Errorf("gateway peer = %v", sel)
	}
	ports := rule["toPorts"].([]any)[0].(map[string]any)["ports"].([]any)
	if len(ports) != 2 || ports[0].(map[string]any)["port"] != "80" || ports[1].(map[string]any)["port"] != "8080" {
		t.Errorf("gateway ports = %v", ports)
	}

	fq := byName[PolicyEgressFQDN]
	egress, _, _ := unstructured.NestedSlice(fq.Object, "spec", "egress")
	name := egress[0].(map[string]any)["toFQDNs"].([]any)[0].(map[string]any)["matchName"]
	if name != "updates.example.org" {
		t.Errorf("fqdn rule = %v", egress)
	}

	dns := byName[PolicyDNS]
	dnsRules, _, _ := unstructured.NestedSlice(dns.Object, "spec", "egress")
	if !strings.Contains(stringify(dnsRules), "matchPattern") {
		t.Errorf("dns policy has no DNS proxy rule: %v", dnsRules)
	}

	// No Kubernetes NetworkPolicies when Cilium does the isolation.
	if nps, _ := p.Client.NetworkingV1().NetworkPolicies(ns).List(ctx, metav1.ListOptions{}); len(nps.Items) != 0 {
		t.Errorf("network policies = %d", len(nps.Items))
	}
}

func TestKubernetesEngineRefusesFQDNEgress(t *testing.T) {
	p, _ := newProv(t)
	sc := testScenario()
	sc.Egress = []scenario.Egress{{FQDN: "updates.example.org", Ports: []int32{443}}}
	_, err := p.Provision(context.Background(), Target{RunID: uuid.New(), TeamID: uuid.New()}, sc)
	if err == nil || !strings.Contains(err.Error(), "policy-engine=cilium") {
		t.Fatalf("err = %v", err)
	}
}

func keys(m map[string]unstructured.Unstructured) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func stringify(v any) string {
	var b strings.Builder
	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, y := range x {
				b.WriteString(k + " ")
				walk(y)
			}
		case []any:
			for _, y := range x {
				walk(y)
			}
		default:
			b.WriteString(" ")
		}
	}
	walk(v)
	return b.String()
}
