package rangeprov

import (
	"context"
	"slices"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/forhad-h/haytham-platform/internal/scenario"
)

func TestCatalogImages(t *testing.T) {
	a := scenario.Scenario{Hosts: []scenario.Host{{Image: "b"}, {Image: "a"}}}
	b := scenario.Scenario{Hosts: []scenario.Host{{Image: "a"}, {Image: "c"}}}
	if got := CatalogImages([]scenario.Scenario{a, b}, "attacker", ""); !slices.Equal(got, []string{"a", "attacker", "b", "c"}) {
		t.Errorf("images = %v", got)
	}
}

func TestEnsurePrepull(t *testing.T) {
	ctx := context.Background()
	p, cs := newProv(t)
	if err := p.EnsurePrepull(ctx, []string{"img-a", "img-b"}, "busybox", "pause"); err != nil {
		t.Fatal(err)
	}
	ds, err := cs.AppsV1().DaemonSets(PrepullNamespace).Get(ctx, PrepullName, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	inits := ds.Spec.Template.Spec.InitContainers
	if len(inits) != 3 || inits[0].Image != "busybox" || inits[2].Image != "img-b" || inits[2].Command[0] != "/prepull/busybox" {
		t.Errorf("init containers = %+v", inits)
	}
	for _, c := range append(inits, ds.Spec.Template.Spec.Containers...) {
		if c.SecurityContext == nil || c.SecurityContext.RunAsNonRoot == nil || !*c.SecurityContext.RunAsNonRoot || c.Resources.Limits.Memory().IsZero() {
			t.Errorf("container %s is not locked down: %+v", c.Name, c.SecurityContext)
		}
	}
	ns, _ := cs.CoreV1().Namespaces().Get(ctx, PrepullNamespace, metav1.GetOptions{})
	if ns.Labels["pod-security.kubernetes.io/enforce"] != "restricted" {
		t.Errorf("namespace labels = %v", ns.Labels)
	}

	// Applying again with a new catalog updates the DaemonSet in place.
	if err := p.EnsurePrepull(ctx, []string{"img-c"}, "busybox", "pause"); err != nil {
		t.Fatal(err)
	}
	ds, _ = cs.AppsV1().DaemonSets(PrepullNamespace).Get(ctx, PrepullName, metav1.GetOptions{})
	if got := ds.Spec.Template.Spec.InitContainers; len(got) != 2 || got[1].Image != "img-c" {
		t.Errorf("after update: %+v", got)
	}
	if ok, err := p.PrepullReady(ctx); err != nil || ok {
		t.Errorf("a DaemonSet with no ready pods reported ready (%v)", err)
	}
}
