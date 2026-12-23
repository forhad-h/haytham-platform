package rangeprov

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/util/intstr"

	"github.com/forhad-h/haytham-platform/internal/scenario"
)

// Adversary emulation (Plan 15). A scenario with emulation gets a MITRE Caldera server of its own: a
// Deployment and Service named caldera, with API keys and passwords made for this run and kept in a
// Secret. Only the scenario's agent hosts may reach it, on the agent port; trainees on the attacker box
// cannot. Sandcat agents are installed into the agent hosts later through the exec API
// (internal/emulation), and the orchestrator talks to Caldera's REST API the same way, so neither needs
// a network path from outside the range.
const (
	CalderaPort       = 8888
	CalderaSecret     = "caldera-keys"
	PolicyCaldera     = "allow-caldera-agents"
	RoleEmulation     = "emulation"
	calderaConfigPath = "/usr/src/app/conf"
)

// calderaConfigScript writes conf/local.yml and conf/agents.yml for the run: the image's own local.yml
// (made when the image was built, so the same for everyone who pulls it) with fresh keys and passwords,
// only the plugins a range needs, and agents that beacon every few seconds so operations finish quickly.
const calderaConfigScript = `
import os, yaml
c = yaml.safe_load(open("conf/local.yml"))
e = os.environ
c["api_key_red"], c["api_key_blue"] = e["CALDERA_RED_KEY"], e["CALDERA_BLUE_KEY"]
c["encryption_key"], c["crypt_salt"] = e["CALDERA_ENCRYPTION_KEY"], e["CALDERA_SALT"]
c["users"] = {"red": {"red": e["CALDERA_RED_PASSWORD"]}, "blue": {"blue": e["CALDERA_BLUE_PASSWORD"]}}
c["plugins"] = ["access", "sandcat", "stockpile", "response"]
c["app.contact.http"] = "http://0.0.0.0:8888"
yaml.safe_dump(c, open("/conf-out/local.yml", "w"))
a = yaml.safe_load(open("conf/agents.yml"))
a["sleep_min"], a["sleep_max"], a["watchdog"] = 3, 6, 0
yaml.safe_dump(a, open("/conf-out/agents.yml", "w"))
`

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand does not fail on supported platforms
	}
	return hex.EncodeToString(b)
}

// BuildCalderaSecret returns fresh credentials for a run's Caldera server.
func BuildCalderaSecret(t Target, sc scenario.Scenario) *corev1.Secret {
	return &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: CalderaSecret, Namespace: NamespaceFor(t.RunID), Labels: baseLabels(t, sc)},
		StringData: map[string]string{
			"CALDERA_RED_KEY":        randomHex(24),
			"CALDERA_BLUE_KEY":       randomHex(24),
			"CALDERA_ENCRYPTION_KEY": randomHex(24),
			"CALDERA_SALT":           randomHex(16),
			"CALDERA_RED_PASSWORD":   randomHex(16),
			"CALDERA_BLUE_PASSWORD":  randomHex(16),
		},
	}
}

// BuildCaldera returns the Caldera Deployment and Service for a run.
func BuildCaldera(t Target, sc scenario.Scenario, image string) (*appsv1.Deployment, *corev1.Service) {
	ns := NamespaceFor(t.RunID)
	labels := baseLabels(t, sc)
	labels[LabelHost] = scenario.CalderaHost
	labels[LabelRole] = RoleEmulation
	selector := map[string]string{LabelRun: t.RunID.String(), LabelHost: scenario.CalderaHost}
	replicas := int32(1)
	noToken, noLinks := false, false
	env := []corev1.EnvFromSource{{SecretRef: &corev1.SecretEnvSource{LocalObjectReference: corev1.LocalObjectReference{Name: CalderaSecret}}}}
	conf := []corev1.VolumeMount{{Name: "conf", MountPath: "/conf-out"}}
	mounts := []corev1.VolumeMount{
		{Name: "conf", MountPath: calderaConfigPath + "/local.yml", SubPath: "local.yml"},
		{Name: "conf", MountPath: calderaConfigPath + "/agents.yml", SubPath: "agents.yml"},
	}
	dep := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: scenario.CalderaHost, Namespace: ns, Labels: labels},
		Spec: appsv1.DeploymentSpec{
			Replicas: &replicas,
			Selector: &metav1.LabelSelector{MatchLabels: selector},
			Strategy: appsv1.DeploymentStrategy{Type: appsv1.RecreateDeploymentStrategyType},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: labels},
				Spec: corev1.PodSpec{
					AutomountServiceAccountToken: &noToken,
					EnableServiceLinks:           &noLinks,
					SecurityContext:              &corev1.PodSecurityContext{SeccompProfile: &corev1.SeccompProfile{Type: corev1.SeccompProfileTypeRuntimeDefault}},
					InitContainers: []corev1.Container{{
						Name: "config", Image: image, Command: []string{"python3", "-c", calderaConfigScript},
						WorkingDir: "/usr/src/app", EnvFrom: env, VolumeMounts: conf,
					}},
					Containers: []corev1.Container{{
						Name:         scenario.CalderaHost,
						Image:        image,
						Args:         []string{"--environment", "local", "--log", "INFO"},
						EnvFrom:      env,
						Ports:        []corev1.ContainerPort{{Name: "http", ContainerPort: CalderaPort}},
						VolumeMounts: mounts,
						ReadinessProbe: &corev1.Probe{
							ProbeHandler:  corev1.ProbeHandler{TCPSocket: &corev1.TCPSocketAction{Port: intstr.FromInt32(CalderaPort)}},
							PeriodSeconds: 5, FailureThreshold: 3,
						},
						Resources: corev1.ResourceRequirements{
							Requests: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("200m"), corev1.ResourceMemory: resource.MustParse("512Mi")},
							Limits:   corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("1"), corev1.ResourceMemory: resource.MustParse("1536Mi")},
						},
					}},
					Volumes: []corev1.Volume{{Name: "conf", VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}}}},
				},
			},
		},
	}
	svc := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: scenario.CalderaHost, Namespace: ns, Labels: labels},
		Spec: corev1.ServiceSpec{
			Selector: selector,
			Ports:    []corev1.ServicePort{{Name: "http", Port: CalderaPort, TargetPort: intstr.FromInt32(CalderaPort)}},
		},
	}
	return dep, svc
}

func agentSelector(sc scenario.Scenario) metav1.LabelSelector {
	return metav1.LabelSelector{MatchExpressions: []metav1.LabelSelectorRequirement{{
		Key: LabelHost, Operator: metav1.LabelSelectorOpIn, Values: sc.Emulation.Agents,
	}}}
}

// buildCalderaNetworkPolicies let the agent hosts reach Caldera's port, and nothing else reach it.
func buildCalderaNetworkPolicies(t Target, sc scenario.Scenario) []*networkingv1.NetworkPolicy {
	ns := NamespaceFor(t.RunID)
	caldera := metav1.LabelSelector{MatchLabels: map[string]string{LabelHost: scenario.CalderaHost}}
	agents := agentSelector(sc)
	tcp := corev1.ProtocolTCP
	port := intstr.FromInt32(CalderaPort)
	ports := []networkingv1.NetworkPolicyPort{{Protocol: &tcp, Port: &port}}
	meta := func(name string) metav1.ObjectMeta {
		return metav1.ObjectMeta{Name: name, Namespace: ns, Labels: baseLabels(t, sc)}
	}
	return []*networkingv1.NetworkPolicy{
		{
			ObjectMeta: meta(PolicyCaldera + "-ingress"),
			Spec: networkingv1.NetworkPolicySpec{
				PodSelector: caldera,
				PolicyTypes: []networkingv1.PolicyType{networkingv1.PolicyTypeIngress},
				Ingress:     []networkingv1.NetworkPolicyIngressRule{{From: []networkingv1.NetworkPolicyPeer{{PodSelector: &agents}}, Ports: ports}},
			},
		},
		{
			ObjectMeta: meta(PolicyCaldera + "-egress"),
			Spec: networkingv1.NetworkPolicySpec{
				PodSelector: agents,
				PolicyTypes: []networkingv1.PolicyType{networkingv1.PolicyTypeEgress},
				Egress:      []networkingv1.NetworkPolicyEgressRule{{To: []networkingv1.NetworkPolicyPeer{{PodSelector: &caldera}}, Ports: ports}},
			},
		},
	}
}

// buildCalderaCiliumPolicies is buildCalderaNetworkPolicies as CiliumNetworkPolicies.
func buildCalderaCiliumPolicies(t Target, sc scenario.Scenario) []*unstructured.Unstructured {
	caldera := map[string]any{"matchLabels": map[string]any{LabelHost: scenario.CalderaHost}}
	values := make([]any, 0, len(sc.Emulation.Agents))
	for _, a := range sc.Emulation.Agents {
		values = append(values, a)
	}
	agents := map[string]any{"matchExpressions": []any{map[string]any{"key": LabelHost, "operator": "In", "values": values}}}
	ports := []any{map[string]any{"ports": toPorts("TCP", CalderaPort)}}
	return []*unstructured.Unstructured{
		ciliumPolicy(t, sc, PolicyCaldera+"-ingress", map[string]any{
			"endpointSelector": caldera,
			"ingress":          []any{map[string]any{"fromEndpoints": []any{agents}, "toPorts": ports}},
		}),
		ciliumPolicy(t, sc, PolicyCaldera+"-egress", map[string]any{
			"endpointSelector": agents,
			"egress":           []any{map[string]any{"toEndpoints": []any{caldera}, "toPorts": ports}},
		}),
	}
}

// emulated reports whether this provisioner runs the scenario's Caldera server.
func (p *Provisioner) emulated(sc scenario.Scenario) bool {
	return sc.Emulation != nil && p.CalderaImage != ""
}

func (p *Provisioner) createCaldera(ctx context.Context, t Target, sc scenario.Scenario) error {
	ns := NamespaceFor(t.RunID)
	cs := p.Client
	if _, err := cs.CoreV1().Secrets(ns).Create(ctx, BuildCalderaSecret(t, sc), metav1.CreateOptions{}); ignoreExists(err) != nil {
		return fmt.Errorf("create caldera secret: %w", err)
	}
	dep, svc := BuildCaldera(t, sc, p.CalderaImage)
	if _, err := cs.CoreV1().Services(ns).Create(ctx, svc, metav1.CreateOptions{}); ignoreExists(err) != nil {
		return fmt.Errorf("create caldera service: %w", err)
	}
	if _, err := cs.AppsV1().Deployments(ns).Create(ctx, dep, metav1.CreateOptions{}); ignoreExists(err) != nil {
		return fmt.Errorf("create caldera: %w", err)
	}
	return nil
}
