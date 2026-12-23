package rangeprov

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/forhad-h/haytham-platform/internal/scenario"
	"github.com/forhad-h/haytham-platform/internal/traffic"
)

func TestTrafficGenerator(t *testing.T) {
	ctx := context.Background()
	sc := segmentedScenario(t)
	sc.Traffic = []scenario.Traffic{{
		Name: "shoppers", Target: scenario.TrafficTarget{Host: "shop", Port: 3000},
		Actions: scenario.TrafficActionSet{Browse: &scenario.BrowseAction{Paths: []string{"/"}}},
	}}
	if err := sc.Validate(); err != nil {
		t.Fatal(err)
	}

	p, cs := newProv(t)
	ns, err := p.Provision(ctx, Target{RunID: uuid.New(), TeamID: uuid.New()}, sc)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cs.AppsV1().Deployments(ns).Get(ctx, "traffic-shoppers", metav1.GetOptions{}); err == nil {
		t.Error("generator created without a traffic image")
	}

	p, cs = newProv(t)
	p.TrafficImage = "haytham-traffic:dev"
	ns, err = p.Provision(ctx, Target{RunID: uuid.New(), TeamID: uuid.New()}, sc)
	if err != nil {
		t.Fatal(err)
	}
	d, err := cs.AppsV1().Deployments(ns).Get(ctx, "traffic-shoppers", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	pod := d.Spec.Template
	if pod.Labels[SegmentLabel("dmz")] != "true" || pod.Labels[LabelRole] != RoleTraffic {
		t.Errorf("labels = %v", pod.Labels)
	}
	c := pod.Spec.Containers[0]
	if c.Image != "haytham-traffic:dev" || c.Resources.Limits.Cpu().IsZero() || c.Resources.Limits.Memory().IsZero() {
		t.Errorf("container = %+v", c)
	}
	if pod.Spec.SecurityContext.RunAsNonRoot == nil || !*pod.Spec.SecurityContext.RunAsNonRoot {
		t.Error("generator must run as non-root")
	}
	var cfg traffic.Config
	if err := json.Unmarshal([]byte(c.Env[0].Value), &cfg); err != nil || cfg.BaseURL != "http://shop:3000" {
		t.Errorf("config = %s (%v)", c.Env[0].Value, err)
	}
	// The generator is not a host: no service, no gateway route.
	if _, err := cs.CoreV1().Services(ns).Get(ctx, "traffic-shoppers", metav1.GetOptions{}); err == nil {
		t.Error("generator got a service")
	}
}
