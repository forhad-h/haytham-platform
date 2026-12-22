package rangeprov

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"

	"github.com/forhad-h/haytham-platform/internal/scenario"
)

func vmScenario() scenario.Scenario {
	sc := testScenario()
	sc.Hosts = append(sc.Hosts, scenario.Host{
		Name: "target", Kind: scenario.KindVM, Image: "quay.io/kubevirt/cirros-container-disk-demo",
		Ports: []scenario.Port{{Name: "ssh", Port: 22}}, Resources: scenario.Resources{MemoryLimit: "128Mi"},
	})
	return sc
}

func TestVirtualMachineHosts(t *testing.T) {
	ctx := context.Background()
	p, cs := newProv(t)
	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), map[schema.GroupVersionResource]string{
		VirtualMachineGVR: "VirtualMachineList", VirtualMachineInstanceGVR: "VirtualMachineInstanceList",
		CiliumNetworkPolicyGVR: "CiliumNetworkPolicyList",
	})
	p.Dynamic = dyn
	ns, err := p.Provision(ctx, Target{RunID: uuid.New(), TeamID: uuid.New()}, vmScenario())
	if err != nil {
		t.Fatal(err)
	}

	vm, err := dyn.Resource(VirtualMachineGVR).Namespace(ns).Get(ctx, "target", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("vm: %v", err)
	}
	labels, _, _ := unstructured.NestedStringMap(vm.Object, "spec", "template", "metadata", "labels")
	if labels[LabelHost] != "target" || labels[LabelManagedBy] != ManagedBy {
		t.Errorf("vm pod labels = %v", labels)
	}
	if mem, _, _ := unstructured.NestedString(vm.Object, "spec", "template", "spec", "domain", "memory", "guest"); mem != "128Mi" {
		t.Errorf("guest memory = %q", mem)
	}
	// The VM gets a Service like any host, and no Deployment.
	if _, err := cs.CoreV1().Services(ns).Get(ctx, "target", metav1.GetOptions{}); err != nil {
		t.Errorf("service: %v", err)
	}
	if _, err := cs.AppsV1().Deployments(ns).Get(ctx, "target", metav1.GetOptions{}); err == nil {
		t.Error("vm host got a deployment")
	}

	// Ready only once the container hosts and the VM instance are ready.
	for _, name := range []string{"web", "db"} {
		d, _ := cs.AppsV1().Deployments(ns).Get(ctx, name, metav1.GetOptions{})
		d.Status.ReadyReplicas = 1
		_, _ = cs.AppsV1().Deployments(ns).UpdateStatus(ctx, d, metav1.UpdateOptions{})
	}
	short, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	if err := p.WaitReady(short, ns, vmScenario()); err == nil {
		t.Fatal("ready before the VM instance")
	}
	vmi := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "kubevirt.io/v1", "kind": "VirtualMachineInstance",
		"metadata": map[string]any{"name": "target", "namespace": ns},
		"status":   map[string]any{"conditions": []any{map[string]any{"type": "Ready", "status": "True"}}},
	}}
	if _, err := dyn.Resource(VirtualMachineInstanceGVR).Namespace(ns).Create(ctx, vmi, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := p.WaitReady(ctx, ns, vmScenario()); err != nil {
		t.Fatalf("WaitReady: %v", err)
	}

	// Pause halts the VM; resume starts it again.
	for replicas, want := range map[int32]string{0: "Halted", 1: "Always"} {
		if err := p.Scale(ctx, ns, replicas); err != nil {
			t.Fatal(err)
		}
		vm, _ := dyn.Resource(VirtualMachineGVR).Namespace(ns).Get(ctx, "target", metav1.GetOptions{})
		if got, _, _ := unstructured.NestedString(vm.Object, "spec", "runStrategy"); got != want {
			t.Errorf("runStrategy after scale %d = %q", replicas, got)
		}
	}
}

func TestVMHostsNeedKubeVirt(t *testing.T) {
	p, _ := newProv(t)
	_, err := p.Provision(context.Background(), Target{RunID: uuid.New(), TeamID: uuid.New()}, vmScenario())
	if !errors.Is(err, ErrNoKubeVirt) {
		t.Fatalf("err = %v", err)
	}
}
