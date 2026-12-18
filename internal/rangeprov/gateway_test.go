package rangeprov

import (
	"context"
	"testing"

	"github.com/google/uuid"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/forhad-h/haytham-platform/internal/scenario"
)

func exposedScenario() scenario.Scenario {
	sc := testScenario()
	sc.Hosts[0].Ports = []scenario.Port{{Name: "http", Port: 80, Expose: true}, {Name: "admin", Port: 8080, Expose: true}}
	return sc
}

func TestAccessPoints(t *testing.T) {
	id := uuid.MustParse("0123abcd-4567-89ef-0123-456789abcdef")
	gw := DefaultGateway()
	got := gw.AccessPoints(id, exposedScenario())
	want := []string{
		"http://0123abcd4567.range.localhost/",
		"http://web-http.0123abcd4567.range.localhost/",
		"http://web-admin.0123abcd4567.range.localhost/",
	}
	if len(got) != len(want) {
		t.Fatalf("access points = %+v", got)
	}
	for i := range want {
		if got[i].URL != want[i] || got[i].Host != "web" {
			t.Errorf("access[%d] = %+v, want %s", i, got[i], want[i])
		}
	}

	gw.Port = 8443
	gw.Scheme = "https"
	if u := gw.AccessPoints(id, exposedScenario())[0].URL; u != "https://0123abcd4567.range.localhost:8443/" {
		t.Errorf("non-default port URL = %s", u)
	}
	if pts := (Gateway{}).AccessPoints(id, exposedScenario()); len(pts) != 0 {
		t.Errorf("disabled gateway gave %v", pts)
	}
	if pts := DefaultGateway().AccessPoints(id, testScenario()); len(pts) != 0 {
		t.Errorf("scenario without exposed ports gave %v", pts)
	}
}

func TestProvisionCreatesGatewayRoute(t *testing.T) {
	ctx := context.Background()
	p, cs := newProv(t)
	p.Gateway = DefaultGateway()
	target := Target{RunID: uuid.New(), TeamID: uuid.New()}

	ns, err := p.Provision(ctx, target, exposedScenario())
	if err != nil {
		t.Fatal(err)
	}
	ing, err := cs.NetworkingV1().Ingresses(ns).Get(ctx, IngressName, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("ingress: %v", err)
	}
	if *ing.Spec.IngressClassName != "haytham-access" || len(ing.Spec.Rules) != 3 {
		t.Fatalf("ingress spec = %+v", ing.Spec)
	}
	for _, r := range ing.Spec.Rules {
		if b := r.HTTP.Paths[0].Backend.Service; b.Name != "web" {
			t.Errorf("rule %s points at %s", r.Host, b.Name)
		}
	}

	np, err := cs.NetworkingV1().NetworkPolicies(ns).Get(ctx, PolicyGatewayPrefix+"web", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("gateway policy: %v", err)
	}
	if np.Spec.PodSelector.MatchLabels[LabelHost] != "web" {
		t.Errorf("gateway policy selects %v", np.Spec.PodSelector)
	}
	rule := np.Spec.Ingress[0]
	if rule.From[0].NamespaceSelector.MatchLabels["kubernetes.io/metadata.name"] != "haytham-access" ||
		rule.From[0].PodSelector.MatchLabels["app.kubernetes.io/name"] != "haytham-gateway" {
		t.Errorf("gateway policy peer = %+v", rule.From)
	}
	if len(rule.Ports) != 2 || rule.Ports[0].Port.IntValue() != 80 || rule.Ports[1].Port.IntValue() != 8080 {
		t.Errorf("gateway policy ports = %+v", rule.Ports)
	}
	// The database exposes nothing, so nothing outside the range may reach it.
	if _, err := cs.NetworkingV1().NetworkPolicies(ns).Get(ctx, PolicyGatewayPrefix+"db", metav1.GetOptions{}); err == nil {
		t.Error("db got a gateway policy")
	}
}

func TestProvisionWithoutGatewayCreatesNoRoute(t *testing.T) {
	ctx := context.Background()
	p, cs := newProv(t)
	ns, err := p.Provision(ctx, Target{RunID: uuid.New(), TeamID: uuid.New()}, exposedScenario())
	if err != nil {
		t.Fatal(err)
	}
	if list, _ := cs.NetworkingV1().Ingresses(ns).List(ctx, metav1.ListOptions{}); len(list.Items) != 0 {
		t.Errorf("ingresses = %d", len(list.Items))
	}
}
