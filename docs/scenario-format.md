# Scenario format v1

A scenario is a directory `scenarios/<slug>/` with a `scenario.yaml` and, optionally, other files
(assets, hints, notes) that travel with it. The format is versioned by `apiVersion`; this page describes
`haytham.dev/v1`. The authoritative definition is the JSON Schema in
[`spec/scenario.v1.schema.json`](../spec/scenario.v1.schema.json) (also printed by
`haytham scenario schema`), so editors such as VS Code can validate and complete scenarios with a
`# yaml-language-server: $schema=...` comment.

## Fields

| Field | Required | Meaning |
|---|---|---|
| `apiVersion` | yes | `haytham.dev/v1` |
| `slug` | yes | DNS label; must equal the directory name |
| `name`, `description` | name | Shown in the dashboard |
| `difficulty` | yes | `beginner`, `intermediate`, `advanced`, `expert` |
| `category` | yes | `red-team`, `blue-team`, `purple-team`, `ctf` |
| `durationMinutes` | yes | Default run length |
| `mitreTechniques` | no | ATT&CK technique IDs (`T1190`, `T1059.004`) |
| `objectives` | yes | `{id, description, points}`; ids are unique DNS labels |
| `networks` | no | Segments: `{name, description, cidr}`. With none, every host sits on one segment called `default` |
| `hosts` | yes | Containers or KubeVirt VMs (`kind: vm`); each lists the `networks` it sits on when segments are declared |
| `links` | no | `{from, to, ports}`: TCP allowed from one segment to another. Hosts on the same segment always reach each other; nothing else crosses segments |
| `attacker` | no | `{networks}`: segments the attacker box sits on (default: all) |
| `flags` | no | `{id, objective, host, sha256}`: secrets planted in the range, stored only as SHA-256 digests |
| `egress` | no | Internet host names the range may reach (Cilium policy engine only) |
| `emulation` | no | `{agents, adversaries}`: a Caldera server in the range and Sandcat agents on the listed container hosts (Plan 15) |
| `traffic` | no | Background users (Plan 12): `{name, target: {host, port}, users, ratePerMinute, actions, transitions, network}` |

Each segment becomes a pod label (`segment.haytham.io/<name>: "true"`) on every host that sits on it, and
the range's policies (NetworkPolicy or CiliumNetworkPolicy) allow traffic inside each segment and along
each link, and nothing else. A host listed on two segments is a jump box between them. Scenarios that
declare no networks keep one flat segment. `scenarios/juice-shop-segments` is a worked example, checked by
`scripts/e2e-segments.sh`.

```yaml
apiVersion: haytham.dev/v1
slug: shop
name: Three-tier shop
difficulty: intermediate
category: red-team
durationMinutes: 90
objectives:
  - {id: dump-db, description: Read the orders table, points: 100}
networks:
  - {name: internet, cidr: 10.10.0.0/24}
  - {name: dmz, cidr: 10.10.1.0/24}
  - {name: app, cidr: 10.10.2.0/24}
  - {name: data, cidr: 10.10.3.0/24}
hosts:
  - {name: web, image: bkimminich/juice-shop, networks: [dmz], ports: [{name: http, port: 3000, expose: true}]}
  - {name: api, image: example/api, networks: [app], ports: [{name: http, port: 8080}]}
  - {name: db, image: postgres:16, networks: [data], ports: [{name: pg, port: 5432}]}
links:
  - {from: internet, to: dmz, ports: [3000]}
  - {from: dmz, to: app, ports: [8080]}
  - {from: app, to: data, ports: [5432]}
attacker:
  networks: [internet]   # a link admits every pod on its source segment, so keep the attacker out of the DMZ
flags:
  - {id: orders, objective: dump-db, host: db, sha256: <haytham scenario hash-flag 'FLAG{...}'>}
```

## Background traffic

Each `traffic` entry runs one small generator pod (`traffic-<name>`, image set by the orchestrator's
`--traffic-image`) that sends `ratePerMinute` requests in total from `users` simulated users, each with its
own cookies. Users move between `actions` along a Markov chain: `transitions` gives, for each action, the
weight of each next action (default: all equally likely).

| Action | Request |
|---|---|
| `browse: {paths}` | GET one of the paths |
| `search: {path, param, terms}` | GET `path?param=<term>` |
| `login: {path, fields}` | POST the fields as a form; the user keeps the cookies it gets |
| `upload: {path, field, fields}` | POST a small generated text file as multipart `field` |

`network: {latencyMs, jitterMs, lossPercent}` makes the generator delay and drop its own requests.
Requests carry the User-Agent `haytham-traffic/1 (<name>; user <n>)`. The generator sits on the target
host's segments unless `networks` says otherwise, counts against the range's quota, pauses with the
range, and is not waited for when the range starts. `scenarios/dvwa-busy` is an example.

## Checking a scenario

```sh
make build
bin/haytham scenario validate scenarios/shop     # or: make scenarios-validate
echo 'FLAG{orders-table}' | bin/haytham scenario hash-flag
```

Validation runs the JSON Schema first, then the checks a schema cannot express: references between
hosts, networks, objectives and flags, overlapping CIDRs, duplicate names. The orchestrator runs the same
checks when it loads `scenarios/`.

## Sharing scenarios through an OCI registry

`haytham scenario push` stores a scenario directory as an OCI artifact in any registry that accepts OCI
image manifests v1.1 (Harbor, GHCR, ECR, Docker Hub, `registry:2`); `pull` fetches it back into
`<dir>/<slug>`.

```sh
docker run -d -p 5000:5000 registry:2
bin/haytham scenario push --plain-http scenarios/dvwa localhost:5000/haytham/scenarios/dvwa:1.0.0
bin/haytham scenario pull --plain-http --dir /tmp/scenarios localhost:5000/haytham/scenarios/dvwa:1.0.0
```

Credentials come from the docker credential store (`docker login` or `oras login`). The artifact is:

| Part | Media type | Content |
|---|---|---|
| manifest | `application/vnd.oci.image.manifest.v1+json`, artifactType `application/vnd.haytham.scenario.v1` | annotations: title, `dev.haytham.scenario.slug` |
| config | `application/vnd.haytham.scenario.config.v1+json` | the scenario as JSON |
| layer | `application/vnd.haytham.scenario.content.v1.tar+gzip` | the directory: regular files only, sorted, fixed modes and times |

Packing is deterministic, so the same directory always has the same digest. Pull checks the artifact type,
the layer digest, every path in the tarball (no absolute paths, `..`, links or special files), size limits,
and validates `scenario.yaml` before anything lands in the target directory. It will not replace an
existing scenario without `--force`. `oras` itself can also inspect these artifacts
(`oras manifest fetch-config`). Plan 24 builds versioning and the marketplace on top of this.
