# Range start-up speed and the scale benchmark

Plan 13 makes ranges start faster and measures it.

- **Parallel provisioning.** A range's hosts (Services, Deployments, KubeVirt VMs) are created eight at
  a time, and the orchestrator's Kubernetes client may send 50 requests a second (burst 100) instead of
  client-go's default 5, which had serialised large ranges.
- **Image pre-pull.** `haytham-orchestrator serve --prepull` (or `HAYTHAM_PREPULL=true`) keeps every image
  the catalog uses, plus the attacker box and traffic agent, on every node. A DaemonSet in the
  `haytham-prepull` namespace (Pod Security "restricted") runs each image once as an init container that
  executes a static busybox copied in from a shared volume, so it works for distroless images and KubeVirt
  containerDisks too. It is updated in place when the catalog changes.
- **Benchmark.** `haytham-orchestrator bench --hosts 50` provisions enough ranges of
  `test/bench/scenario.yaml` (five small nginx hosts per range) to reach the host count, all at once,
  straight through the provisioner (no API, database or Temporal), reports how long until every host was
  ready, tears the ranges down, and fails if that took longer than `--max` (default 10 minutes).

```sh
make kind-bench-up     # 3-node kind cluster with Cilium
make bench             # cold run, then a run with images pre-pulled; JSON in bench-*.json
```

CI runs the same on `main`, by hand, and on pull requests labelled `scale-bench` (job "Scale benchmark").

## Measured

| Where | Hosts | Images | All hosts ready |
|---|---|---|---|
| kind, 3 nodes, GitHub runner (4 vCPU, 16 GB), PR #13, Dec 23 | 50 (10 ranges) | cold | 18 s (p50 range 14 s) |
| same, second run | 50 (10 ranges) | pre-pulled (8 s to pre-pull) | 24 s (p50 range 17 s) |

The benchmark image is small, so "cold" here is mostly scheduling and readiness; the second run was
slower because the first run's namespaces were still terminating. Pre-pull matters for heavy images
(Caldera is about 930 MB compressed); the kind e2e job now starts the orchestrator with `--prepull`.
| Cloud (target: 200 hosts in under 10 minutes) | 200 | pre-pulled | not measured yet: needs the first cloud environment |

To measure the cloud target: point `--kubeconfig` at the cluster and run
`haytham-orchestrator bench --hosts 200 --prepull --policy-engine cilium`, then record the number here.

## Not yet built

Warm pools of idle, pre-provisioned hosts are left for a follow-up (Plan 13b): claiming a pooled range
means re-labelling a running namespace for a new run and team, which touches the run lifecycle and the
isolation suite, and pre-pull plus parallel creation already bring a range up in seconds once images are
on the nodes.
