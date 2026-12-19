package rangeprov

import (
	"fmt"
	"strings"

	"github.com/google/uuid"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"

	"github.com/forhad-h/haytham-platform/internal/scenario"
	"github.com/forhad-h/haytham-platform/internal/store"
)

// Names of the per-range gateway objects.
const (
	IngressName         = "gateway"
	PolicyGatewayPrefix = "allow-gateway-"
)

// Gateway describes the shared access gateway (deploy/access) that routes browser traffic to ranges.
// A zero Domain disables routes.
type Gateway struct {
	// Domain under which each run gets a host name, e.g. "range.localhost" gives <run>.range.localhost.
	Domain string
	// Scheme and Port are what trainees put in the browser (port 80/443 is left out of URLs).
	Scheme string
	Port   int
	// IngressClass the gateway's controller watches.
	IngressClass string
	// Namespace and PodLabels identify the gateway pods allowed into a range.
	Namespace string
	PodLabels map[string]string
}

// DefaultGateway matches deploy/access on a kind cluster made with deploy/kind/cluster.yaml.
func DefaultGateway() Gateway {
	return Gateway{
		Domain: "range.localhost", Scheme: "http", Port: 80, IngressClass: "haytham-access",
		Namespace: "haytham-access", PodLabels: map[string]string{"app.kubernetes.io/name": "haytham-gateway"},
	}
}

// Enabled reports whether runs get gateway routes.
func (g Gateway) Enabled() bool { return g.Domain != "" }

// runLabel is the DNS label that names a run under the gateway domain.
func runLabel(runID uuid.UUID) string { return strings.TrimPrefix(NamespaceFor(runID), "range-") }

type route struct {
	hostname string
	host     scenario.Host
	port     scenario.Port
}

// routes lists one host name per exposed port: <host>-<port>.<run>.<domain>, and the bare <run>.<domain>
// for the first exposed port so the common single-service case has a short address.
func (g Gateway) routes(runID uuid.UUID, sc scenario.Scenario) []route {
	if !g.Enabled() {
		return nil
	}
	base := runLabel(runID) + "." + g.Domain
	var out []route
	for _, h := range sc.Hosts {
		for _, p := range h.Ports {
			if !p.Expose {
				continue
			}
			if len(out) == 0 {
				out = append(out, route{hostname: base, host: h, port: p})
			}
			out = append(out, route{hostname: h.Name + "-" + p.Name + "." + base, host: h, port: p})
		}
	}
	return out
}

// AccessPoints are the URLs a trainee opens to reach the run's exposed services.
func (g Gateway) AccessPoints(runID uuid.UUID, sc scenario.Scenario) []store.AccessPoint {
	var out []store.AccessPoint
	for _, r := range g.routes(runID, sc) {
		url := g.Scheme + "://" + r.hostname
		if !defaultPort(g.Scheme, g.Port) {
			url += fmt.Sprintf(":%d", g.Port)
		}
		out = append(out, store.AccessPoint{Host: r.host.Name, Port: r.port.Name, URL: url + "/"})
	}
	return out
}

// BuildIngress returns the run's route on the gateway, or nil when nothing is exposed.
func (g Gateway) BuildIngress(t Target, sc scenario.Scenario) *networkingv1.Ingress {
	routes := g.routes(t.RunID, sc)
	if len(routes) == 0 {
		return nil
	}
	pathType := networkingv1.PathTypePrefix
	rules := make([]networkingv1.IngressRule, 0, len(routes))
	for _, r := range routes {
		rules = append(rules, networkingv1.IngressRule{
			Host: r.hostname,
			IngressRuleValue: networkingv1.IngressRuleValue{HTTP: &networkingv1.HTTPIngressRuleValue{
				Paths: []networkingv1.HTTPIngressPath{{
					Path: "/", PathType: &pathType,
					Backend: networkingv1.IngressBackend{Service: &networkingv1.IngressServiceBackend{
						Name: r.host.Name, Port: networkingv1.ServiceBackendPort{Name: r.port.Name},
					}},
				}},
			}},
		})
	}
	class := g.IngressClass
	return &networkingv1.Ingress{
		ObjectMeta: metav1.ObjectMeta{Name: IngressName, Namespace: NamespaceFor(t.RunID), Labels: baseLabels(t, sc)},
		Spec:       networkingv1.IngressSpec{IngressClassName: &class, Rules: rules},
	}
}

// BuildGatewayPolicies let the gateway pods, and nothing else outside the range, reach exposed ports:
// one policy per exposed host, opening only that host's exposed ports.
func (g Gateway) BuildGatewayPolicies(t Target, sc scenario.Scenario) []*networkingv1.NetworkPolicy {
	tcp := corev1.ProtocolTCP
	from := []networkingv1.NetworkPolicyPeer{{
		NamespaceSelector: &metav1.LabelSelector{MatchLabels: map[string]string{"kubernetes.io/metadata.name": g.Namespace}},
		PodSelector:       &metav1.LabelSelector{MatchLabels: g.PodLabels},
	}}
	var hosts []string
	ports := map[string][]networkingv1.NetworkPolicyPort{}
	seen := map[string]bool{}
	for _, r := range g.routes(t.RunID, sc) {
		key := r.host.Name + "/" + r.port.Name
		if seen[key] {
			continue
		}
		seen[key] = true
		if _, ok := ports[r.host.Name]; !ok {
			hosts = append(hosts, r.host.Name)
		}
		port := intstr.FromInt32(r.port.Port)
		ports[r.host.Name] = append(ports[r.host.Name], networkingv1.NetworkPolicyPort{Protocol: &tcp, Port: &port})
	}
	out := make([]*networkingv1.NetworkPolicy, 0, len(hosts))
	for _, h := range hosts {
		out = append(out, &networkingv1.NetworkPolicy{
			ObjectMeta: metav1.ObjectMeta{Name: PolicyGatewayPrefix + h, Namespace: NamespaceFor(t.RunID), Labels: baseLabels(t, sc)},
			Spec: networkingv1.NetworkPolicySpec{
				PodSelector: metav1.LabelSelector{MatchLabels: map[string]string{LabelHost: h}},
				PolicyTypes: []networkingv1.PolicyType{networkingv1.PolicyTypeIngress},
				Ingress:     []networkingv1.NetworkPolicyIngressRule{{From: from, Ports: ports[h]}},
			},
		})
	}
	return out
}

func defaultPort(scheme string, port int) bool {
	return port == 0 || (scheme == "http" && port == 80) || (scheme == "https" && port == 443)
}
