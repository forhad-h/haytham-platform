// Package rangeprov turns a scenario into an isolated per-team range on Kubernetes and removes it again.
package rangeprov

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/uuid"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"

	"github.com/forhad-h/haytham-platform/internal/scenario"
	"github.com/forhad-h/haytham-platform/internal/traffic"
)

// Labels applied to everything the orchestrator creates.
const (
	LabelManagedBy = "app.kubernetes.io/managed-by"
	LabelRun       = "haytham.io/run-id"
	LabelTeam      = "haytham.io/team-id"
	LabelScenario  = "haytham.io/scenario"
	LabelHost      = "haytham.io/host"
	ManagedBy      = "haytham-orchestrator"
)

// Names of the per-range policy objects.
const (
	PolicyDefaultDeny   = "default-deny-all"
	PolicySameNamespace = "allow-same-namespace"
	PolicyDNS           = "allow-dns-egress"
	QuotaName           = "range-quota"
	LimitRangeName      = "range-limits"
)

// Target identifies the run a range belongs to.
type Target struct {
	RunID  uuid.UUID
	TeamID uuid.UUID
}

// NamespaceFor returns the namespace that holds a run's range.
func NamespaceFor(runID uuid.UUID) string {
	return "range-" + strings.ReplaceAll(runID.String(), "-", "")[:12]
}

func baseLabels(t Target, sc scenario.Scenario) map[string]string {
	return map[string]string{
		LabelManagedBy: ManagedBy,
		LabelRun:       t.RunID.String(),
		LabelTeam:      t.TeamID.String(),
		LabelScenario:  sc.Slug,
	}
}

// BuildNamespace returns the run's namespace, with Pod Security "baseline" enforced.
func BuildNamespace(t Target, sc scenario.Scenario) *corev1.Namespace {
	labels := baseLabels(t, sc)
	labels["pod-security.kubernetes.io/enforce"] = "baseline"
	return &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: NamespaceFor(t.RunID), Labels: labels}}
}

// BuildResourceQuota caps what one range may consume.
func BuildResourceQuota(t Target, sc scenario.Scenario) *corev1.ResourceQuota {
	return &corev1.ResourceQuota{
		ObjectMeta: metav1.ObjectMeta{Name: QuotaName, Namespace: NamespaceFor(t.RunID), Labels: baseLabels(t, sc)},
		Spec: corev1.ResourceQuotaSpec{Hard: corev1.ResourceList{
			corev1.ResourcePods:           resource.MustParse("20"),
			corev1.ResourceRequestsCPU:    resource.MustParse("4"),
			corev1.ResourceRequestsMemory: resource.MustParse("8Gi"),
			corev1.ResourceLimitsCPU:      resource.MustParse("8"),
			corev1.ResourceLimitsMemory:   resource.MustParse("16Gi"),
			corev1.ResourceServices:       resource.MustParse("20"),
			"services.nodeports":          resource.MustParse("0"),
			"services.loadbalancers":      resource.MustParse("0"),
		}},
	}
}

// BuildLimitRange gives containers without explicit resources sane defaults, so the quota can apply.
func BuildLimitRange(t Target, sc scenario.Scenario) *corev1.LimitRange {
	return &corev1.LimitRange{
		ObjectMeta: metav1.ObjectMeta{Name: LimitRangeName, Namespace: NamespaceFor(t.RunID), Labels: baseLabels(t, sc)},
		Spec: corev1.LimitRangeSpec{Limits: []corev1.LimitRangeItem{{
			Type: corev1.LimitTypeContainer,
			Default: corev1.ResourceList{
				corev1.ResourceCPU:    resource.MustParse("500m"),
				corev1.ResourceMemory: resource.MustParse("512Mi"),
			},
			DefaultRequest: corev1.ResourceList{
				corev1.ResourceCPU:    resource.MustParse("100m"),
				corev1.ResourceMemory: resource.MustParse("128Mi"),
			},
		}}},
	}
}

// BuildNetworkPolicies isolates the range: deny everything, then allow traffic between the range's own
// pods (per segment when the scenario declares networks) and DNS lookups to the cluster DNS service.
func BuildNetworkPolicies(t Target, sc scenario.Scenario) []*networkingv1.NetworkPolicy {
	ns := NamespaceFor(t.RunID)
	meta := func(name string) metav1.ObjectMeta {
		return metav1.ObjectMeta{Name: name, Namespace: ns, Labels: baseLabels(t, sc)}
	}
	both := []networkingv1.PolicyType{networkingv1.PolicyTypeIngress, networkingv1.PolicyTypeEgress}
	samePods := []networkingv1.NetworkPolicyPeer{{PodSelector: &metav1.LabelSelector{}}}
	// The emulation server (Caldera) is left out of the range-wide allow, so only its agent hosts
	// reach it (caldera.go); the attacker box and other hosts cannot.
	notEmulation := metav1.LabelSelector{MatchExpressions: []metav1.LabelSelectorRequirement{{
		Key: LabelRole, Operator: metav1.LabelSelectorOpNotIn, Values: []string{RoleEmulation},
	}}}
	udp, tcp := corev1.ProtocolUDP, corev1.ProtocolTCP
	dnsPort := intstr.FromInt32(53)

	sameNamespace := &networkingv1.NetworkPolicy{
		ObjectMeta: meta(PolicySameNamespace),
		Spec: networkingv1.NetworkPolicySpec{
			PodSelector: notEmulation,
			PolicyTypes: both,
			Ingress:     []networkingv1.NetworkPolicyIngressRule{{From: samePods}},
			Egress:      []networkingv1.NetworkPolicyEgressRule{{To: samePods}},
		},
	}
	dns := &networkingv1.NetworkPolicy{
		ObjectMeta: meta(PolicyDNS),
		Spec: networkingv1.NetworkPolicySpec{
			PodSelector: metav1.LabelSelector{},
			PolicyTypes: []networkingv1.PolicyType{networkingv1.PolicyTypeEgress},
			Egress: []networkingv1.NetworkPolicyEgressRule{{
				To: []networkingv1.NetworkPolicyPeer{{
					NamespaceSelector: &metav1.LabelSelector{MatchLabels: map[string]string{"kubernetes.io/metadata.name": "kube-system"}},
					PodSelector:       &metav1.LabelSelector{MatchLabels: map[string]string{"k8s-app": "kube-dns"}},
				}},
				Ports: []networkingv1.NetworkPolicyPort{{Protocol: &udp, Port: &dnsPort}, {Protocol: &tcp, Port: &dnsPort}},
			}},
		},
	}
	out := []*networkingv1.NetworkPolicy{{
		ObjectMeta: meta(PolicyDefaultDeny),
		Spec:       networkingv1.NetworkPolicySpec{PodSelector: metav1.LabelSelector{}, PolicyTypes: both},
	}}
	if segmented(sc) {
		out = append(out, buildSegmentNetworkPolicies(t, sc)...)
	} else {
		out = append(out, sameNamespace)
	}
	return append(out, dns)
}

// BuildDeployment runs one scenario host as a single-replica Deployment.
func BuildDeployment(t Target, sc scenario.Scenario, h scenario.Host) (*appsv1.Deployment, error) {
	labels := baseLabels(t, sc)
	labels[LabelHost] = h.Name
	addSegmentLabels(labels, sc, sc.HostNetworks(h))
	selector := map[string]string{LabelRun: t.RunID.String(), LabelHost: h.Name}

	res, err := resources(h.Resources)
	if err != nil {
		return nil, fmt.Errorf("host %s: %w", h.Name, err)
	}
	ports := make([]corev1.ContainerPort, 0, len(h.Ports))
	for _, p := range h.Ports {
		ports = append(ports, corev1.ContainerPort{Name: p.Name, ContainerPort: p.Port, Protocol: corev1.ProtocolTCP})
	}
	env := make([]corev1.EnvVar, 0, len(h.Env))
	for _, e := range h.Env {
		env = append(env, corev1.EnvVar{Name: e.Name, Value: e.Value})
	}

	probe := &corev1.Probe{PeriodSeconds: 5, FailureThreshold: 3, TimeoutSeconds: 3}
	if h.Readiness != "" {
		probe.HTTPGet = &corev1.HTTPGetAction{Path: h.Readiness, Port: intstr.FromInt32(h.Ports[0].Port)}
	} else {
		probe.TCPSocket = &corev1.TCPSocketAction{Port: intstr.FromInt32(h.Ports[0].Port)}
	}

	replicas := int32(1)
	noToken, noLinks := false, false
	return &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: h.Name, Namespace: NamespaceFor(t.RunID), Labels: labels},
		Spec: appsv1.DeploymentSpec{
			Replicas: &replicas,
			Selector: &metav1.LabelSelector{MatchLabels: selector},
			Strategy: appsv1.DeploymentStrategy{Type: appsv1.RecreateDeploymentStrategyType},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: labels},
				Spec: corev1.PodSpec{
					Hostname: h.Name,
					SecurityContext: &corev1.PodSecurityContext{
						SeccompProfile: &corev1.SeccompProfile{Type: corev1.SeccompProfileTypeRuntimeDefault},
					},
					AutomountServiceAccountToken: &noToken,
					EnableServiceLinks:           &noLinks,
					Containers: []corev1.Container{{
						Name:           h.Name,
						Image:          h.Image,
						Ports:          ports,
						Env:            env,
						Resources:      res,
						ReadinessProbe: probe,
					}},
				},
			},
		},
	}, nil
}

// BuildService gives a host a stable DNS name (its host name) inside the range.
func BuildService(t Target, sc scenario.Scenario, h scenario.Host) *corev1.Service {
	labels := baseLabels(t, sc)
	labels[LabelHost] = h.Name
	ports := make([]corev1.ServicePort, 0, len(h.Ports))
	for _, p := range h.Ports {
		ports = append(ports, corev1.ServicePort{Name: p.Name, Port: p.Port, TargetPort: intstr.FromInt32(p.Port), Protocol: corev1.ProtocolTCP})
	}
	return &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: h.Name, Namespace: NamespaceFor(t.RunID), Labels: labels},
		Spec: corev1.ServiceSpec{
			Type:     corev1.ServiceTypeClusterIP,
			Selector: map[string]string{LabelRun: t.RunID.String(), LabelHost: h.Name},
			Ports:    ports,
		},
	}
}

func resources(r scenario.Resources) (corev1.ResourceRequirements, error) {
	out := corev1.ResourceRequirements{Requests: corev1.ResourceList{}, Limits: corev1.ResourceList{}}
	set := func(list corev1.ResourceList, name corev1.ResourceName, v string) error {
		if v == "" {
			return nil
		}
		q, err := resource.ParseQuantity(v)
		if err != nil {
			return err
		}
		list[name] = q
		return nil
	}
	for _, f := range []func() error{
		func() error { return set(out.Requests, corev1.ResourceCPU, r.CPURequest) },
		func() error { return set(out.Limits, corev1.ResourceCPU, r.CPULimit) },
		func() error { return set(out.Requests, corev1.ResourceMemory, r.MemoryRequest) },
		func() error { return set(out.Limits, corev1.ResourceMemory, r.MemoryLimit) },
	} {
		if err := f(); err != nil {
			return out, err
		}
	}
	return out, nil
}

// AttackerHost is the name (and DNS name inside the range) of the trainee's attacker box.
const AttackerHost = "attacker"

// BuildAttacker returns the attacker box: a tools container (curl, nmap, netcat, ...) that idles until a
// trainee opens a terminal into it (Plan 07). It is an ordinary range pod, so it reaches the range's
// hosts and nothing else; in a segmented scenario it sits on the scenario's attacker networks.
func BuildAttacker(t Target, sc scenario.Scenario, image string) *appsv1.Deployment {
	labels := baseLabels(t, sc)
	labels[LabelHost] = AttackerHost
	addSegmentLabels(labels, sc, sc.AttackerNetworks())
	selector := map[string]string{LabelRun: t.RunID.String(), LabelHost: AttackerHost}
	replicas := int32(1)
	noToken, noLinks := false, false
	grace := int64(1)
	return &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: AttackerHost, Namespace: NamespaceFor(t.RunID), Labels: labels},
		Spec: appsv1.DeploymentSpec{
			Replicas: &replicas,
			Selector: &metav1.LabelSelector{MatchLabels: selector},
			Strategy: appsv1.DeploymentStrategy{Type: appsv1.RecreateDeploymentStrategyType},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: labels},
				Spec: corev1.PodSpec{
					Hostname:                      AttackerHost,
					AutomountServiceAccountToken:  &noToken,
					EnableServiceLinks:            &noLinks,
					TerminationGracePeriodSeconds: &grace,
					SecurityContext: &corev1.PodSecurityContext{
						SeccompProfile: &corev1.SeccompProfile{Type: corev1.SeccompProfileTypeRuntimeDefault},
					},
					Containers: []corev1.Container{{
						Name:    AttackerHost,
						Image:   image,
						Command: []string{"sleep", "infinity"},
						Resources: corev1.ResourceRequirements{
							Requests: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("50m"), corev1.ResourceMemory: resource.MustParse("64Mi")},
							Limits:   corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("1"), corev1.ResourceMemory: resource.MustParse("512Mi")},
						},
					}},
				},
			},
		},
	}
}

// LabelRole marks pods that are part of the range but not scenario hosts.
const LabelRole = "haytham.io/role"

// RoleTraffic is the LabelRole value of background traffic generators.
const RoleTraffic = "traffic"

// BuildTrafficGenerator runs one traffic profile (Plan 12) as a small Deployment in the range. It counts
// against the range's quota like any other pod, sits on the profile's segments, and is not a host:
// nothing routes to it and the range does not wait for it to be ready.
func BuildTrafficGenerator(t Target, sc scenario.Scenario, g scenario.Traffic, image string) (*appsv1.Deployment, error) {
	cfg, err := json.Marshal(traffic.ConfigFor(g))
	if err != nil {
		return nil, err
	}
	name := scenario.TrafficPrefix + g.Name
	labels := baseLabels(t, sc)
	labels[LabelHost] = name
	labels[LabelRole] = RoleTraffic
	addSegmentLabels(labels, sc, sc.TrafficNetworks(g))
	selector := map[string]string{LabelRun: t.RunID.String(), LabelHost: name}
	replicas := int32(1)
	noToken, noLinks, nonRoot, noEscalation := false, false, true, false
	uid := int64(65532)
	grace := int64(2)
	return &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: NamespaceFor(t.RunID), Labels: labels},
		Spec: appsv1.DeploymentSpec{
			Replicas: &replicas,
			Selector: &metav1.LabelSelector{MatchLabels: selector},
			Strategy: appsv1.DeploymentStrategy{Type: appsv1.RecreateDeploymentStrategyType},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: labels},
				Spec: corev1.PodSpec{
					AutomountServiceAccountToken:  &noToken,
					EnableServiceLinks:            &noLinks,
					TerminationGracePeriodSeconds: &grace,
					SecurityContext: &corev1.PodSecurityContext{
						RunAsNonRoot:   &nonRoot,
						RunAsUser:      &uid,
						SeccompProfile: &corev1.SeccompProfile{Type: corev1.SeccompProfileTypeRuntimeDefault},
					},
					Containers: []corev1.Container{{
						Name:  "traffic",
						Image: image,
						Env:   []corev1.EnvVar{{Name: traffic.ConfigEnv, Value: string(cfg)}},
						SecurityContext: &corev1.SecurityContext{
							AllowPrivilegeEscalation: &noEscalation,
							Capabilities:             &corev1.Capabilities{Drop: []corev1.Capability{"ALL"}},
						},
						Resources: corev1.ResourceRequirements{
							Requests: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("10m"), corev1.ResourceMemory: resource.MustParse("16Mi")},
							Limits:   corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("200m"), corev1.ResourceMemory: resource.MustParse("64Mi")},
						},
					}},
				},
			},
		},
	}, nil
}
