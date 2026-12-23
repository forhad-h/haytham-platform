package rangeprov

import (
	"context"
	"errors"
	"fmt"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/forhad-h/haytham-platform/internal/scenario"
)

// KubeVirt resources (Plan 08).
var (
	VirtualMachineGVR         = schema.GroupVersionResource{Group: "kubevirt.io", Version: "v1", Resource: "virtualmachines"}
	VirtualMachineInstanceGVR = schema.GroupVersionResource{Group: "kubevirt.io", Version: "v1", Resource: "virtualmachineinstances"}
)

// ErrNoKubeVirt is returned when a scenario has VM hosts but the cluster has no KubeVirt.
var ErrNoKubeVirt = errors.New("scenario has vm hosts but KubeVirt is not installed (make kubevirt-install)")

// BuildVirtualMachine returns a KubeVirt VM for a vm host. Its pod carries the same labels as a
// container host's, so the host's Service, the range policies and the gateway apply unchanged. The VM
// uses masquerade networking, so it appears on the pod network like any other range pod.
func BuildVirtualMachine(t Target, sc scenario.Scenario, h scenario.Host) *unstructured.Unstructured {
	labels := map[string]any{}
	for k, v := range baseLabels(t, sc) {
		labels[k] = v
	}
	labels[LabelHost] = h.Name
	if segmented(sc) {
		for _, n := range sc.HostNetworks(h) {
			labels[SegmentLabel(n)] = "true"
		}
	}

	memory := h.Resources.MemoryLimit
	if memory == "" {
		memory = "256Mi"
	}
	cores := int64(1)
	if q, err := resource.ParseQuantity(h.Resources.CPULimit); err == nil && q.Value() > 1 {
		cores = q.Value()
	}
	ports := make([]any, 0, len(h.Ports))
	for _, p := range h.Ports {
		ports = append(ports, map[string]any{"name": p.Name, "port": int64(p.Port), "protocol": "TCP"})
	}
	return &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "kubevirt.io/v1",
		"kind":       "VirtualMachine",
		"metadata":   map[string]any{"name": h.Name, "namespace": NamespaceFor(t.RunID), "labels": labels},
		"spec": map[string]any{
			"runStrategy": "Always",
			"template": map[string]any{
				"metadata": map[string]any{"labels": labels},
				"spec": map[string]any{
					"terminationGracePeriodSeconds": int64(0),
					"domain": map[string]any{
						"cpu":       map[string]any{"cores": cores},
						"memory":    map[string]any{"guest": memory},
						"resources": map[string]any{"requests": map[string]any{"memory": memory}},
						"devices": map[string]any{
							"disks":      []any{map[string]any{"name": "root", "disk": map[string]any{"bus": "virtio"}}},
							"interfaces": []any{map[string]any{"name": "default", "masquerade": map[string]any{}, "ports": ports}},
						},
					},
					"networks": []any{map[string]any{"name": "default", "pod": map[string]any{}}},
					"volumes":  []any{map[string]any{"name": "root", "containerDisk": map[string]any{"image": h.Image}}},
				},
			},
		},
	}}
}

func (p *Provisioner) createVM(ctx context.Context, t Target, sc scenario.Scenario, h scenario.Host) error {
	if p.Dynamic == nil {
		return ErrNoKubeVirt
	}
	_, err := p.Dynamic.Resource(VirtualMachineGVR).Namespace(NamespaceFor(t.RunID)).Create(ctx, BuildVirtualMachine(t, sc, h), metav1.CreateOptions{})
	if apierrors.IsNotFound(err) || meta.IsNoMatchError(err) {
		return ErrNoKubeVirt
	}
	if ignoreExists(err) != nil {
		return fmt.Errorf("create virtual machine %s: %w", h.Name, err)
	}
	return nil
}

// vmReady reports whether the VM host's instance has the Ready condition.
func (p *Provisioner) vmReady(ctx context.Context, ns, name string) (bool, error) {
	vmi, err := p.Dynamic.Resource(VirtualMachineInstanceGVR).Namespace(ns).Get(ctx, name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	conds, _, _ := unstructured.NestedSlice(vmi.Object, "status", "conditions")
	for _, c := range conds {
		m, _ := c.(map[string]any)
		if m["type"] == "Ready" && m["status"] == "True" {
			return true, nil
		}
	}
	return false, nil
}

// scaleVMs halts (replicas 0) or starts (replicas 1) the range's VMs.
func (p *Provisioner) scaleVMs(ctx context.Context, ns string, replicas int32) error {
	if p.Dynamic == nil {
		return nil
	}
	strategy := "Always"
	if replicas == 0 {
		strategy = "Halted"
	}
	vms, err := p.Dynamic.Resource(VirtualMachineGVR).Namespace(ns).List(ctx, metav1.ListOptions{LabelSelector: LabelManagedBy + "=" + ManagedBy})
	if apierrors.IsNotFound(err) || meta.IsNoMatchError(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for i := range vms.Items {
		vm := &vms.Items[i]
		if cur, _, _ := unstructured.NestedString(vm.Object, "spec", "runStrategy"); cur == strategy {
			continue
		}
		if err := unstructured.SetNestedField(vm.Object, strategy, "spec", "runStrategy"); err != nil {
			return err
		}
		if _, err := p.Dynamic.Resource(VirtualMachineGVR).Namespace(ns).Update(ctx, vm, metav1.UpdateOptions{}); err != nil {
			return fmt.Errorf("set %s to %s: %w", vm.GetName(), strategy, err)
		}
	}
	return nil
}
