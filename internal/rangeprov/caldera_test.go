package rangeprov

import (
	"context"
	"testing"

	"github.com/google/uuid"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/forhad-h/haytham-platform/internal/scenario"
)

func emulatedScenario() scenario.Scenario {
	sc := testScenario()
	sc.Emulation = &scenario.Emulation{Agents: []string{"web"}}
	return sc
}

func TestCalderaProvisioning(t *testing.T) {
	ctx := context.Background()
	sc := emulatedScenario()

	p, cs := newProv(t)
	ns, err := p.Provision(ctx, Target{RunID: uuid.New(), TeamID: uuid.New()}, sc)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cs.AppsV1().Deployments(ns).Get(ctx, "caldera", metav1.GetOptions{}); err == nil {
		t.Error("caldera created without --caldera-image")
	}

	p, cs = newProv(t)
	p.CalderaImage = "ghcr.io/mitre/caldera:5.2.0"
	ns, err = p.Provision(ctx, Target{RunID: uuid.New(), TeamID: uuid.New()}, sc)
	if err != nil {
		t.Fatal(err)
	}
	d, err := cs.AppsV1().Deployments(ns).Get(ctx, "caldera", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if d.Spec.Template.Spec.Containers[0].EnvFrom[0].SecretRef.Name != CalderaSecret || len(d.Spec.Template.Spec.InitContainers) != 1 {
		t.Errorf("caldera pod = %+v", d.Spec.Template.Spec)
	}
	sec, err := cs.CoreV1().Secrets(ns).Get(ctx, CalderaSecret, metav1.GetOptions{})
	if err != nil || len(sec.StringData["CALDERA_RED_KEY"]) != 48 {
		t.Fatalf("secret: %v %v", err, sec)
	}
	// Two runs never share keys.
	if BuildCalderaSecret(Target{RunID: uuid.New()}, sc).StringData["CALDERA_RED_KEY"] == sec.StringData["CALDERA_RED_KEY"] {
		t.Error("keys repeat across runs")
	}
	if _, err := cs.CoreV1().Services(ns).Get(ctx, "caldera", metav1.GetOptions{}); err != nil {
		t.Error(err)
	}

	in, err := cs.NetworkingV1().NetworkPolicies(ns).Get(ctx, PolicyCaldera+"-ingress", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	from := in.Spec.Ingress[0].From[0].PodSelector.MatchExpressions[0]
	if from.Key != LabelHost || len(from.Values) != 1 || from.Values[0] != "web" || in.Spec.Ingress[0].Ports[0].Port.IntValue() != CalderaPort {
		t.Errorf("caldera ingress = %+v", in.Spec)
	}
	if _, err := cs.NetworkingV1().NetworkPolicies(ns).Get(ctx, PolicyCaldera+"-egress", metav1.GetOptions{}); err != nil {
		t.Error(err)
	}
}

func TestCalderaCiliumPolicies(t *testing.T) {
	ctx := context.Background()
	p, dyn := ciliumProv(t)
	p.CalderaImage = "caldera"
	ns, err := p.Provision(ctx, Target{RunID: uuid.New(), TeamID: uuid.New()}, emulatedScenario())
	if err != nil {
		t.Fatal(err)
	}
	cnp, err := dyn.Resource(CiliumNetworkPolicyGVR).Namespace(ns).Get(ctx, PolicyCaldera+"-egress", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	exprs, _, _ := unstructured.NestedSlice(cnp.Object, "spec", "endpointSelector", "matchExpressions")
	if len(exprs) != 1 || exprs[0].(map[string]any)["values"].([]any)[0] != "web" {
		t.Errorf("egress selector = %v", exprs)
	}
}

func TestCalderaExcludedFromRangeWideAllow(t *testing.T) {
	t.Run("kubernetes", func(t *testing.T) {
		for _, np := range BuildNetworkPolicies(Target{RunID: uuid.New(), TeamID: uuid.New()}, emulatedScenario()) {
			if np.Name == PolicySameNamespace {
				exprs := np.Spec.PodSelector.MatchExpressions
				if len(exprs) != 1 || exprs[0].Key != LabelRole || exprs[0].Operator != "NotIn" || exprs[0].Values[0] != RoleEmulation {
					t.Errorf("same-namespace policy still covers the caldera pod: %+v", np.Spec.PodSelector)
				}
			}
		}
	})
	t.Run("cilium", func(t *testing.T) {
		for _, cnp := range BuildCiliumPolicies(Target{RunID: uuid.New(), TeamID: uuid.New()}, emulatedScenario(), DefaultGateway()) {
			if cnp.GetName() == PolicySameNamespace {
				sel, _, _ := unstructured.NestedMap(cnp.Object, "spec", "endpointSelector")
				if _, ok := sel["matchExpressions"]; !ok {
					t.Errorf("cilium same-namespace still selects all endpoints: %v", sel)
				}
			}
		}
	})
}
