package rangeprov

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"

	"github.com/forhad-h/haytham-platform/internal/scenario"
)

func testScenario() scenario.Scenario {
	return scenario.Scenario{
		Slug: "demo", Name: "Demo", Difficulty: "beginner", Category: "ctf", DurationMinutes: 30,
		Objectives: []scenario.Objective{{ID: "a", Description: "b", Points: 1}},
		Hosts: []scenario.Host{
			{Name: "web", Image: "nginx", Ports: []scenario.Port{{Name: "http", Port: 80}}, Readiness: "/",
				Env:       []scenario.EnvVar{{Name: "DB_SERVER", Value: "db"}},
				Resources: scenario.Resources{CPULimit: "500m", MemoryLimit: "256Mi"}},
			{Name: "db", Image: "mariadb", Ports: []scenario.Port{{Name: "mysql", Port: 3306}}},
		},
	}
}

func newProv(t *testing.T) (*Provisioner, *fake.Clientset) {
	t.Helper()
	cs := fake.NewClientset()
	p := New(cs, slog.New(slog.NewTextHandler(io.Discard, nil)))
	p.PollInterval = 10 * time.Millisecond
	return p, cs
}

func TestNamespaceFor(t *testing.T) {
	id := uuid.MustParse("0123abcd-4567-89ef-0123-456789abcdef")
	if got := NamespaceFor(id); got != "range-0123abcd4567" {
		t.Fatalf("NamespaceFor = %q", got)
	}
}

func TestProvisionCreatesIsolatedRange(t *testing.T) {
	ctx := context.Background()
	p, cs := newProv(t)
	target := Target{RunID: uuid.New(), TeamID: uuid.New()}
	sc := testScenario()

	ns, err := p.Provision(ctx, target, sc)
	if err != nil {
		t.Fatalf("Provision: %v", err)
	}

	nsObj, err := cs.CoreV1().Namespaces().Get(ctx, ns, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("namespace: %v", err)
	}
	for k, want := range map[string]string{
		LabelManagedBy:                       ManagedBy,
		LabelTeam:                            target.TeamID.String(),
		LabelRun:                             target.RunID.String(),
		"pod-security.kubernetes.io/enforce": "baseline",
	} {
		if nsObj.Labels[k] != want {
			t.Errorf("namespace label %s = %q, want %q", k, nsObj.Labels[k], want)
		}
	}

	nps, _ := cs.NetworkingV1().NetworkPolicies(ns).List(ctx, metav1.ListOptions{})
	byName := map[string]networkingv1.NetworkPolicy{}
	for _, np := range nps.Items {
		byName[np.Name] = np
	}
	deny, ok := byName[PolicyDefaultDeny]
	if !ok {
		t.Fatalf("default deny policy missing; have %v", byName)
	}
	if len(deny.Spec.PodSelector.MatchLabels) != 0 || len(deny.Spec.Ingress) != 0 || len(deny.Spec.Egress) != 0 ||
		len(deny.Spec.PolicyTypes) != 2 {
		t.Errorf("default deny is not a deny-all: %+v", deny.Spec)
	}
	same := byName[PolicySameNamespace]
	if len(same.Spec.Ingress) != 1 || same.Spec.Ingress[0].From[0].NamespaceSelector != nil {
		t.Errorf("same-namespace policy must only allow pods from this namespace: %+v", same.Spec)
	}
	if _, ok := byName[PolicyDNS]; !ok {
		t.Errorf("dns policy missing")
	}

	if _, err := cs.CoreV1().ResourceQuotas(ns).Get(ctx, QuotaName, metav1.GetOptions{}); err != nil {
		t.Errorf("quota: %v", err)
	}
	if _, err := cs.CoreV1().LimitRanges(ns).Get(ctx, LimitRangeName, metav1.GetOptions{}); err != nil {
		t.Errorf("limit range: %v", err)
	}

	web, err := cs.AppsV1().Deployments(ns).Get(ctx, "web", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("web deployment: %v", err)
	}
	pod := web.Spec.Template.Spec
	if pod.AutomountServiceAccountToken == nil || *pod.AutomountServiceAccountToken {
		t.Errorf("service account token must not be mounted")
	}
	if pod.SecurityContext == nil || pod.SecurityContext.SeccompProfile == nil ||
		pod.SecurityContext.SeccompProfile.Type != corev1.SeccompProfileTypeRuntimeDefault {
		t.Errorf("pods must use the RuntimeDefault seccomp profile")
	}
	c := pod.Containers[0]
	if c.ReadinessProbe == nil || c.ReadinessProbe.HTTPGet == nil || c.ReadinessProbe.HTTPGet.Path != "/" {
		t.Errorf("web readiness probe = %+v", c.ReadinessProbe)
	}
	if c.Resources.Limits.Cpu().String() != "500m" {
		t.Errorf("cpu limit = %s", c.Resources.Limits.Cpu())
	}
	if len(c.Env) != 1 || c.Env[0].Value != "db" {
		t.Errorf("env = %+v", c.Env)
	}

	db, _ := cs.AppsV1().Deployments(ns).Get(ctx, "db", metav1.GetOptions{})
	if db.Spec.Template.Spec.Containers[0].ReadinessProbe.TCPSocket == nil {
		t.Errorf("db should use a TCP readiness probe")
	}
	svc, err := cs.CoreV1().Services(ns).Get(ctx, "db", metav1.GetOptions{})
	if err != nil || svc.Spec.Type != corev1.ServiceTypeClusterIP || svc.Spec.Ports[0].Port != 3306 {
		t.Errorf("db service = %+v, err %v", svc, err)
	}

	// A second call for the same run is a no-op, not an error.
	if _, err := p.Provision(ctx, target, sc); err != nil {
		t.Fatalf("second Provision: %v", err)
	}
}

func TestWaitReady(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	p, cs := newProv(t)
	sc := testScenario()
	ns, err := p.Provision(ctx, Target{RunID: uuid.New(), TeamID: uuid.New()}, sc)
	if err != nil {
		t.Fatal(err)
	}

	go func() {
		time.Sleep(50 * time.Millisecond)
		for _, h := range sc.Hosts {
			d, _ := cs.AppsV1().Deployments(ns).Get(ctx, h.Name, metav1.GetOptions{})
			d.Status.ReadyReplicas = 1
			_, _ = cs.AppsV1().Deployments(ns).UpdateStatus(ctx, d, metav1.UpdateOptions{})
		}
	}()
	if err := p.WaitReady(ctx, ns, sc); err != nil {
		t.Fatalf("WaitReady: %v", err)
	}
}

func TestWaitReadyTimesOut(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	p, _ := newProv(t)
	sc := testScenario()
	ns, _ := p.Provision(context.Background(), Target{RunID: uuid.New(), TeamID: uuid.New()}, sc)
	if err := p.WaitReady(ctx, ns, sc); err == nil {
		t.Fatal("expected timeout")
	}
}

func TestTeardown(t *testing.T) {
	ctx := context.Background()
	p, cs := newProv(t)
	ns, _ := p.Provision(ctx, Target{RunID: uuid.New(), TeamID: uuid.New()}, testScenario())

	if err := p.Teardown(ctx, ns); err != nil {
		t.Fatalf("Teardown: %v", err)
	}
	if _, err := cs.CoreV1().Namespaces().Get(ctx, ns, metav1.GetOptions{}); err == nil {
		t.Fatal("namespace still exists")
	}
	if err := p.Teardown(ctx, ns); err != nil {
		t.Fatalf("Teardown of a gone namespace should succeed: %v", err)
	}
}

func TestTeardownRefusesUnmanagedNamespace(t *testing.T) {
	ctx := context.Background()
	p, cs := newProv(t)
	_, _ = cs.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "kube-public"}}, metav1.CreateOptions{})
	if err := p.Teardown(ctx, "kube-public"); !errors.Is(err, ErrNotManaged) {
		t.Fatalf("err = %v, want ErrNotManaged", err)
	}
}

func TestScale(t *testing.T) {
	ctx := context.Background()
	p, cs := newProv(t)
	ns, err := p.Provision(ctx, Target{RunID: uuid.New(), TeamID: uuid.New()}, testScenario())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []int32{0, 1} {
		if err := p.Scale(ctx, ns, want); err != nil {
			t.Fatal(err)
		}
		list, _ := cs.AppsV1().Deployments(ns).List(ctx, metav1.ListOptions{})
		for _, d := range list.Items {
			if *d.Spec.Replicas != want {
				t.Errorf("%s replicas = %d, want %d", d.Name, *d.Spec.Replicas, want)
			}
		}
	}
}

func TestAttackerBox(t *testing.T) {
	ctx := context.Background()
	p, cs := newProv(t)
	p.AttackerImage = "example.org/tools:1"
	ns, err := p.Provision(ctx, Target{RunID: uuid.New(), TeamID: uuid.New()}, testScenario())
	if err != nil {
		t.Fatal(err)
	}
	d, err := cs.AppsV1().Deployments(ns).Get(ctx, AttackerHost, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	c := d.Spec.Template.Spec.Containers[0]
	if c.Image != "example.org/tools:1" || d.Spec.Template.Labels[LabelHost] != AttackerHost || *d.Spec.Template.Spec.AutomountServiceAccountToken {
		t.Fatalf("attacker = %+v", d.Spec.Template)
	}
	// WaitReady waits for the attacker too.
	wctx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	for _, name := range []string{"web", "db"} {
		dep, _ := cs.AppsV1().Deployments(ns).Get(ctx, name, metav1.GetOptions{})
		dep.Status.ReadyReplicas = 1
		_, _ = cs.AppsV1().Deployments(ns).UpdateStatus(ctx, dep, metav1.UpdateOptions{})
	}
	if err := p.WaitReady(wctx, ns, testScenario()); err == nil {
		t.Fatal("WaitReady returned before the attacker box was ready")
	}
}
