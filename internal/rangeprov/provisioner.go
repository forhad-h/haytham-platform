package rangeprov

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"golang.org/x/sync/errgroup"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"

	"github.com/forhad-h/haytham-platform/internal/scenario"
)

// ErrNotManaged is returned when asked to remove a namespace the orchestrator did not create.
var ErrNotManaged = errors.New("namespace is not managed by haytham-orchestrator")

// Provisioner creates and removes ranges in a Kubernetes cluster.
type Provisioner struct {
	Client       kubernetes.Interface
	Log          *slog.Logger
	PollInterval time.Duration
	// Gateway, when enabled, gives each run a route on the shared access gateway.
	Gateway Gateway
	// Policies picks NetworkPolicy or CiliumNetworkPolicy; Dynamic is needed for the latter.
	Policies PolicyEngine
	Dynamic  dynamic.Interface
	// AttackerImage, when set, adds an attacker box to every range for the in-browser terminal.
	AttackerImage string
	// TrafficImage runs scenarios' background traffic profiles; empty skips them.
	TrafficImage string
	// CalderaImage runs a Caldera server in ranges whose scenario has emulation; empty skips it.
	CalderaImage string
}

// New returns a Provisioner that polls every two seconds and creates no gateway routes.
func New(client kubernetes.Interface, log *slog.Logger) *Provisioner {
	return &Provisioner{Client: client, Log: log, PollInterval: 2 * time.Second}
}

// Provision creates the namespace, guard rails and hosts for a run. It is safe to call again for the
// same run: objects that already exist are left as they are.
func (p *Provisioner) Provision(ctx context.Context, t Target, sc scenario.Scenario) (string, error) {
	ns := NamespaceFor(t.RunID)
	cs := p.Client

	// Guard rails go in before any workload so nothing runs unrestricted, even briefly.
	if _, err := cs.CoreV1().Namespaces().Create(ctx, BuildNamespace(t, sc), metav1.CreateOptions{}); ignoreExists(err) != nil {
		return ns, fmt.Errorf("create namespace: %w", err)
	}
	if err := p.createPolicies(ctx, t, sc); err != nil {
		return ns, err
	}
	if _, err := cs.CoreV1().ResourceQuotas(ns).Create(ctx, BuildResourceQuota(t, sc), metav1.CreateOptions{}); ignoreExists(err) != nil {
		return ns, fmt.Errorf("create resource quota: %w", err)
	}
	if _, err := cs.CoreV1().LimitRanges(ns).Create(ctx, BuildLimitRange(t, sc), metav1.CreateOptions{}); ignoreExists(err) != nil {
		return ns, fmt.Errorf("create limit range: %w", err)
	}

	// Hosts are independent, so create them in parallel: with dozens of hosts the API round trips, not
	// the cluster, were most of the provisioning time (Plan 13).
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(provisionParallelism)
	for _, h := range sc.Hosts {
		g.Go(func() error { return p.createHost(gctx, t, sc, h) })
	}
	if err := g.Wait(); err != nil {
		return ns, err
	}
	if p.AttackerImage != "" {
		if _, err := cs.AppsV1().Deployments(ns).Create(ctx, BuildAttacker(t, sc, p.AttackerImage), metav1.CreateOptions{}); ignoreExists(err) != nil {
			return ns, fmt.Errorf("create attacker box: %w", err)
		}
	}
	if p.emulated(sc) {
		if err := p.createCaldera(ctx, t, sc); err != nil {
			return ns, err
		}
	}
	if p.TrafficImage != "" {
		for _, g := range sc.Traffic {
			dep, err := BuildTrafficGenerator(t, sc, g, p.TrafficImage)
			if err != nil {
				return ns, err
			}
			if _, err := cs.AppsV1().Deployments(ns).Create(ctx, dep, metav1.CreateOptions{}); ignoreExists(err) != nil {
				return ns, fmt.Errorf("create traffic generator %s: %w", g.Name, err)
			}
		}
	} else if len(sc.Traffic) > 0 {
		p.Log.Warn("scenario has traffic profiles but no traffic image is set; skipping them", "scenario", sc.Slug)
	}
	if ing := p.Gateway.BuildIngress(t, sc); ing != nil {
		if _, err := cs.NetworkingV1().Ingresses(ns).Create(ctx, ing, metav1.CreateOptions{}); ignoreExists(err) != nil {
			return ns, fmt.Errorf("create gateway route: %w", err)
		}
	}
	p.Log.Info("range provisioned", "namespace", ns, "scenario", sc.Slug, "hosts", len(sc.Hosts))
	return ns, nil
}

// provisionParallelism bounds concurrent host creation in one range.
const provisionParallelism = 8

func (p *Provisioner) createHost(ctx context.Context, t Target, sc scenario.Scenario, h scenario.Host) error {
	ns := NamespaceFor(t.RunID)
	cs := p.Client
	if _, err := cs.CoreV1().Services(ns).Create(ctx, BuildService(t, sc, h), metav1.CreateOptions{}); ignoreExists(err) != nil {
		return fmt.Errorf("create service %s: %w", h.Name, err)
	}
	if h.IsVM() {
		return p.createVM(ctx, t, sc, h)
	}
	dep, err := BuildDeployment(t, sc, h)
	if err != nil {
		return err
	}
	if _, err := cs.AppsV1().Deployments(ns).Create(ctx, dep, metav1.CreateOptions{}); ignoreExists(err) != nil {
		return fmt.Errorf("create deployment %s: %w", h.Name, err)
	}
	return nil
}

// WaitReady blocks until every host in the range has a ready replica or ctx ends.
func (p *Provisioner) WaitReady(ctx context.Context, ns string, sc scenario.Scenario) error {
	names := make([]string, 0, len(sc.Hosts)+1)
	var vms []string
	for _, h := range sc.Hosts {
		if h.IsVM() {
			vms = append(vms, h.Name)
			continue
		}
		names = append(names, h.Name)
	}
	if p.AttackerImage != "" {
		names = append(names, AttackerHost)
	}
	if p.emulated(sc) {
		names = append(names, scenario.CalderaHost)
	}
	return wait.PollUntilContextCancel(ctx, p.PollInterval, true, func(ctx context.Context) (bool, error) {
		for _, name := range names {
			d, err := p.Client.AppsV1().Deployments(ns).Get(ctx, name, metav1.GetOptions{})
			if err != nil {
				if apierrors.IsNotFound(err) {
					return false, nil
				}
				return false, err
			}
			if d.Status.ReadyReplicas < 1 {
				return false, nil
			}
		}
		for _, name := range vms {
			if ok, err := p.vmReady(ctx, ns, name); err != nil || !ok {
				return false, err
			}
		}
		return true, nil
	})
}

// Teardown deletes the range namespace (and so everything in it) and waits until it is gone.
// A namespace that is already gone counts as torn down.
func (p *Provisioner) Teardown(ctx context.Context, ns string) error {
	nsObj, err := p.Client.CoreV1().Namespaces().Get(ctx, ns, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if nsObj.Labels[LabelManagedBy] != ManagedBy {
		return fmt.Errorf("%w: %s", ErrNotManaged, ns)
	}
	policy := metav1.DeletePropagationForeground
	if err := p.Client.CoreV1().Namespaces().Delete(ctx, ns, metav1.DeleteOptions{PropagationPolicy: &policy}); err != nil && !apierrors.IsNotFound(err) {
		return fmt.Errorf("delete namespace: %w", err)
	}
	err = wait.PollUntilContextCancel(ctx, p.PollInterval, true, func(ctx context.Context) (bool, error) {
		_, err := p.Client.CoreV1().Namespaces().Get(ctx, ns, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			return true, nil
		}
		return false, err
	})
	if err != nil {
		return fmt.Errorf("wait for namespace removal: %w", err)
	}
	p.Log.Info("range torn down", "namespace", ns)
	return nil
}

func ignoreExists(err error) error {
	if apierrors.IsAlreadyExists(err) {
		return nil
	}
	return err
}

// Scale sets every range host to replicas: 0 pauses a range (its namespace, policies and services stay),
// 1 brings it back.
func (p *Provisioner) Scale(ctx context.Context, ns string, replicas int32) error {
	list, err := p.Client.AppsV1().Deployments(ns).List(ctx, metav1.ListOptions{LabelSelector: LabelManagedBy + "=" + ManagedBy})
	if err != nil {
		return err
	}
	for i := range list.Items {
		d := &list.Items[i]
		if d.Spec.Replicas != nil && *d.Spec.Replicas == replicas {
			continue
		}
		d.Spec.Replicas = &replicas
		if _, err := p.Client.AppsV1().Deployments(ns).Update(ctx, d, metav1.UpdateOptions{}); err != nil {
			return fmt.Errorf("scale %s: %w", d.Name, err)
		}
	}
	if err := p.scaleVMs(ctx, ns, replicas); err != nil {
		return err
	}
	p.Log.Info("range scaled", "namespace", ns, "replicas", replicas)
	return nil
}

func (p *Provisioner) createPolicies(ctx context.Context, t Target, sc scenario.Scenario) error {
	ns := NamespaceFor(t.RunID)
	if p.Policies == PolicyCilium {
		cnps := BuildCiliumPolicies(t, sc, p.Gateway)
		if p.emulated(sc) {
			cnps = append(cnps, buildCalderaCiliumPolicies(t, sc)...)
		}
		for _, cnp := range cnps {
			_, err := p.Dynamic.Resource(CiliumNetworkPolicyGVR).Namespace(ns).Create(ctx, cnp, metav1.CreateOptions{})
			if ignoreExists(err) != nil {
				return fmt.Errorf("create cilium network policy %s: %w", cnp.GetName(), err)
			}
		}
		return nil
	}
	if len(sc.Egress) > 0 {
		return errNeedsCilium(sc)
	}
	policies := BuildNetworkPolicies(t, sc)
	if p.Gateway.Enabled() {
		policies = append(policies, p.Gateway.BuildGatewayPolicies(t, sc)...)
	}
	if p.emulated(sc) {
		policies = append(policies, buildCalderaNetworkPolicies(t, sc)...)
	}
	for _, np := range policies {
		if _, err := p.Client.NetworkingV1().NetworkPolicies(ns).Create(ctx, np, metav1.CreateOptions{}); ignoreExists(err) != nil {
			return fmt.Errorf("create network policy %s: %w", np.Name, err)
		}
	}
	return nil
}
