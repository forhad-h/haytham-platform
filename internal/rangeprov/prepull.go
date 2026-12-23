package rangeprov

import (
	"context"
	"fmt"
	"slices"
	"strconv"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/forhad-h/haytham-platform/internal/scenario"
)

// Image pre-pull (Plan 13). A DaemonSet in its own namespace puts every image the catalog uses on every
// node ahead of time, so a range's start is not spent pulling. Each image becomes an init container that
// runs a static busybox copied in from a shared volume, so it works for any image, even distroless images
// and KubeVirt containerDisks that contain no shell; a pause container then keeps the pod alive.
const (
	PrepullNamespace = "haytham-prepull"
	PrepullName      = "image-prepull"

	DefaultPrepullBusybox = "docker.io/library/busybox:1.37-musl"
	DefaultPrepullPause   = "registry.k8s.io/pause:3.10"
)

// CatalogImages lists the images ranges of these scenarios use, sorted and without duplicates, plus any
// extra images (the attacker box and traffic agent).
func CatalogImages(scenarios []scenario.Scenario, extra ...string) []string {
	var out []string
	for _, sc := range scenarios {
		for _, h := range sc.Hosts {
			out = append(out, h.Image)
		}
	}
	for _, e := range extra {
		if e != "" {
			out = append(out, e)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// BuildPrepull returns the pre-pull namespace and DaemonSet for images.
func BuildPrepull(images []string, busybox, pause string) (*corev1.Namespace, *appsv1.DaemonSet) {
	labels := map[string]string{LabelManagedBy: ManagedBy, "app.kubernetes.io/name": PrepullName}
	ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: PrepullNamespace, Labels: map[string]string{
		LabelManagedBy:                       ManagedBy,
		"pod-security.kubernetes.io/enforce": "restricted",
	}}}
	uid := int64(65534)
	nonRoot, noEscalation, noToken := true, false, false
	sc := &corev1.SecurityContext{
		AllowPrivilegeEscalation: &noEscalation,
		RunAsNonRoot:             &nonRoot,
		RunAsUser:                &uid,
		Capabilities:             &corev1.Capabilities{Drop: []corev1.Capability{"ALL"}},
	}
	small := corev1.ResourceRequirements{
		Requests: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("1m"), corev1.ResourceMemory: resource.MustParse("4Mi")},
		Limits:   corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("50m"), corev1.ResourceMemory: resource.MustParse("16Mi")},
	}
	mount := []corev1.VolumeMount{{Name: "bin", MountPath: "/prepull"}}
	inits := []corev1.Container{{
		Name: "copy-busybox", Image: busybox, Command: []string{"cp", "/bin/busybox", "/prepull/busybox"},
		VolumeMounts: mount, SecurityContext: sc, Resources: small,
	}}
	for i, img := range images {
		inits = append(inits, corev1.Container{
			Name: "image-" + strconv.Itoa(i), Image: img, Command: []string{"/prepull/busybox", "true"},
			VolumeMounts: mount, SecurityContext: sc, Resources: small,
			// IfNotPresent: pull once per node and image; a moving tag is refreshed by changing the catalog.
			ImagePullPolicy: corev1.PullIfNotPresent,
		})
	}
	ds := &appsv1.DaemonSet{
		ObjectMeta: metav1.ObjectMeta{Name: PrepullName, Namespace: PrepullNamespace, Labels: labels},
		Spec: appsv1.DaemonSetSpec{
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app.kubernetes.io/name": PrepullName}},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: labels},
				Spec: corev1.PodSpec{
					AutomountServiceAccountToken: &noToken,
					SecurityContext:              &corev1.PodSecurityContext{SeccompProfile: &corev1.SeccompProfile{Type: corev1.SeccompProfileTypeRuntimeDefault}},
					InitContainers:               inits,
					Containers:                   []corev1.Container{{Name: "pause", Image: pause, SecurityContext: sc, Resources: small}},
					Volumes:                      []corev1.Volume{{Name: "bin", VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}}}},
					Tolerations:                  []corev1.Toleration{{Operator: corev1.TolerationOpExists}},
				},
			},
		},
	}
	return ns, ds
}

// EnsurePrepull creates or updates the pre-pull DaemonSet for images.
func (p *Provisioner) EnsurePrepull(ctx context.Context, images []string, busybox, pause string) error {
	ns, ds := BuildPrepull(images, busybox, pause)
	if _, err := p.Client.CoreV1().Namespaces().Create(ctx, ns, metav1.CreateOptions{}); ignoreExists(err) != nil {
		return fmt.Errorf("create %s namespace: %w", PrepullNamespace, err)
	}
	dsc := p.Client.AppsV1().DaemonSets(PrepullNamespace)
	cur, err := dsc.Get(ctx, PrepullName, metav1.GetOptions{})
	switch {
	case apierrors.IsNotFound(err):
		_, err = dsc.Create(ctx, ds, metav1.CreateOptions{})
	case err == nil:
		cur.Spec = ds.Spec
		cur.Labels = ds.Labels
		_, err = dsc.Update(ctx, cur, metav1.UpdateOptions{})
	}
	if err != nil {
		return fmt.Errorf("apply image pre-pull: %w", err)
	}
	p.Log.Info("image pre-pull applied", "images", len(images))
	return nil
}

// PrepullReady reports whether the pre-pull pod runs on every node, which means every image is on every
// node.
func (p *Provisioner) PrepullReady(ctx context.Context) (bool, error) {
	ds, err := p.Client.AppsV1().DaemonSets(PrepullNamespace).Get(ctx, PrepullName, metav1.GetOptions{})
	if err != nil {
		return false, err
	}
	st := ds.Status
	return st.ObservedGeneration >= ds.Generation && st.DesiredNumberScheduled > 0 &&
		st.NumberReady == st.DesiredNumberScheduled && st.UpdatedNumberScheduled == st.DesiredNumberScheduled, nil
}
