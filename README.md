<div align="center">

# Ibn al-Haytham — Cloud-Native Cyber Range & Adversarial Simulation

**200+ host vulnerable networks in <10 minutes. MITRE ATT&CK-aligned.**

[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)
[![Status: In Design](https://img.shields.io/badge/Status-In%20Design-blueviolet)](#repository-status)
[![Stack: K8s · KubeVirt · Cilium · Caldera](https://img.shields.io/badge/Stack-K8s%20%C2%B7%20KubeVirt%20%C2%B7%20Cilium%20%C2%B7%20Caldera-0078D4)](#-technology-stack)
[![Defense + Commercial](https://img.shields.io/badge/Domain-Defense%20%2B%20Commercial-success)](#-use-cases)

> *"Cloud-native training grounds where defenders learn to fight and attackers learn to be detected."*

**Part of a 5-project intelligence-platform portfolio.** See [idrisi-platform](https://github.com/forhad-h/idrisi-platform) (sense), [majid-platform](https://github.com/forhad-h/majid-platform) (track), [nizam-platform](https://github.com/forhad-h/nizam-platform) (decide), and [ibn-sina-platform](https://github.com/forhad-h/ibn-sina-platform) (reason).

</div>

---

## Elevator Pitch

Ibn al-Haytham is a **cloud-native cyber range** that spins up 200+ host vulnerable networks in under 10 minutes via Kubernetes + KubeVirt + Cilium. Integrates MITRE Caldera and Atomic Red Team for adversary emulation, Wazuh + Suricata for blue-team detection, and a real-time scoring engine mapped to ATT&CK technique coverage.

This mirrors the **NSA Persistent Cyber Training Environment (PCTE), NATO Locked Shields, and commercial platforms (RangeForce, Cyberbit)** — built as open, self-hostable software.

**Dual-use**: Cyber Mission Force training, PCTE-style DoD programs (defense) + enterprise SOC certification, university cyber curriculum, and penetration testing firm infrastructure (commercial).

---

## Repository Status

Development follows the numbered plans in [design/build-roadmap.md](design/build-roadmap.md).

| Path | What lives there |
|---|---|
| `cmd/haytham-orchestrator` | Range orchestration API (Go) |
| `internal/` | Go packages for the orchestrator |
| `web/` | Instructor and trainee web app (Next.js 14 + TypeScript) |
| `db/migrations/` | Postgres schema migrations |
| `deploy/` | kind cluster config now, Helm charts later |
| `scenarios/` | Scenario definitions (vulnerable hosts, objectives, ATT&CK techniques) |
| `design/` | Build roadmap and design decisions |

### Getting started

Requirements: Go 1.25+, Node.js 20+, Docker, [kind](https://kind.sigs.k8s.io), `kubectl` and `helm`.

```bash
make help                       # list targets
make check                      # lint, test and build Go and web (what CI runs)
make run                        # orchestrator API on :8080 (GET /healthz)
make web-install && make web-dev
make kind-up                    # local Kubernetes cluster for ranges, with Cilium
```

### Launch a range (Plan 01)

With the kind cluster up and `make run` in another terminal (set `DATABASE_URL` to keep runs in Postgres;
without it they live in memory):

```bash
# launch DVWA for a team; the response has the run id and its namespace
curl -s -X POST localhost:8080/v1/runs -d '{"scenario":"dvwa","team_id":"'$(uuidgen)'"}'
curl -s localhost:8080/v1/runs/<run-id>          # pending -> running
kubectl -n <namespace> port-forward svc/dvwa 4280:80   # then open http://localhost:4280/setup.php
curl -s -X DELETE localhost:8080/v1/runs/<run-id>   # tear the range down
```

Each run gets its own namespace with default-deny NetworkPolicies (only traffic inside the range and DNS are
allowed), a ResourceQuota, Pod Security `baseline`, and no service-account tokens in workloads.
`scripts/e2e-kind.sh` checks all of this on a real cluster and runs in CI.

---

## 1. The Problem We're Solving

The cybersecurity industry has a **massive and growing skills gap** — there are 4M+ unfilled cyber positions globally, and the gap is widening. Current training is broken:

- **CTFs** are one-off competitions — they don't teach persistent, multi-day operations
- **Traditional cyber ranges** require expensive dedicated hardware ($500K-$2M setup costs)
- **Commercial platforms** (RangeForce, Hack The Box, Cyberbit, Immersive Labs) cost $100K-$500K/year per enterprise
- **No open-source alternative rivals commercial offerings** at scale
- **Universities** can't afford commercial platforms; their labs are stale and unrealistic

We build a **cloud-native, automated cyber range** that:

- Spins up 50-500 host vulnerable networks in <10 minutes
- Streams realistic attack traffic and benign background traffic that looks human
- Scores defensive performance against MITRE ATT&CK coverage
- Supports red team / blue team / purple team exercises
- Has an instructor authoring UX (no YAML required)
- Costs a fraction of commercial alternatives
- Includes a marketplace for community-contributed scenarios

This mirrors **NSA's Persistent Cyber Training Environment (PCTE)**, **NATO Locked Shields**, and **commercial offerings** (RangeForce, Cyberbit) — built as open, self-hostable software.

---

## 2. Why This Project Wins

| Reason | Detail |
|---|---|
| **Highest defense alignment** | Cyber is the hottest defense hiring area (US Cyber Command, NSA, CIA, Space Force) |
| **Massive commercial market** | $30B+ security training market, growing 15% YoY |
| **Real "test data" exists** | Vulnerable-by-design apps (DVWA, WebGoat, Metasploitable) ARE the test scenarios |
| **Rare skill combination** | Shows you understand infrastructure + security + networking + pedagogy |
| **Open-source opportunity** | Could become a credible OSS project (think OpenCTI, Faraday) |
| **Active domain** | Cyber Command hiring surge post-2018 DoD doctrine declaring cyber a warfighting domain |

---

## 3. Defense Use Cases

- **Cyber Mission Force training**: US Cyber Command's 133 teams need continuous training
- **PCTE-style programs**: DoD's flagship cyber training environment
- **Red Team / Defensive Cyberspace Operations**: Validate TTPs, test blue team readiness
- **Cyber Protection Team exercises**: Defend critical infrastructure (power, water, comms)
- **Coalition cyber exercises**: NATO Locked Shields, Cyber Coalition, NATO CCDCOE
- **DoD 8140/8570 compliance**: Workforce certification training
- **CMMC 2.0 preparation**: Cybersecurity Maturity Model Certification training

**Standards & Compliance**: NIST NICE Framework, NIST 800-181 workforce framework, DoD 8570/8140, CMMC 2.0, RMF (Risk Management Framework), MITRE ATT&CK, NIST 800-53.

---

## 4. Commercial / Client Use Cases

- **Enterprise Security Teams**: Continuous purple team exercises, SOC analyst training
- **Universities & Bootcamps**: Cybersecurity curriculum (SANS, Offensive Security, Flatiron)
- **Government / Public Sector**: Municipal cyber resilience training
- **Financial Services**: PCI DSS training, bank red team exercises
- **Healthcare**: HIPAA security training, ransomware simulation
- **MSSPs**: White-label training for clients
- **Penetration Testing Firms**: Internal training infrastructure for consultants

### Rebrand-able Product Names
- **"CyberRange Pro"** — Enterprise security teams
- **"SkillForge"** — Cybersecurity education platforms
- **"RedTeam Lab"** — Penetration testing firms
- **"SOC Academy"** — SOC training programs
- **"ComplianceSim"** — Regulatory training (HIPAA, PCI, SOX)

### Pricing Models
- **Per-seat subscription**: $99-$499/month per learner
- **Scenario pack marketplace**: $49-$999 per scenario
- **Enterprise license**: Custom pricing for unlimited use
- **Custom scenario development**: $10K-$100K per bespoke range

---

## 5. Technology Stack

### Frontend
| Tech | Purpose |
|---|---|
| **React 18 + TypeScript** | Type-safe UI |
| **Next.js 14** | SSR for SEO, fast initial load |
| **xterm.js** | In-browser terminal (workhorse of cyber tools) |
| **Monaco Editor / CodeMirror 6** | Code editor for scripts, configs, payloads |
| **noVNC / Apache Guacamole** | Browser-based VNC/RDP access to range VMs |
| **Three.js / Babylon.js** | 3D network topology visualization |
| **visx / D3** | Telemetry charts, timeline views |
| **TanStack Virtual** | Virtualized lists (logs, events) |
| **shadcn/ui + Tailwind** | Accessible components |

### Backend
| Tech | Purpose |
|---|---|
| **Go** | Performance-critical orchestration (low memory, fast startup) |
| **Python (FastAPI)** | Scenario scripting, ML scoring |
| **Node.js + Fastify** | API layer for the UI |
| **gRPC** | Service-to-service |
| **Temporal / Cadence** | Long-running scenario orchestration (hours/days) |
| **Apache Kafka** | Event streaming for telemetry |

### Infrastructure & Orchestration
| Tech | Purpose |
|---|---|
| **Kubernetes** | Container orchestration (control plane + range runners) |
| **KubeVirt** | Run VMs in Kubernetes alongside containers |
| **Terraform / Pulumi** | Infrastructure as code |
| **Ansible** | Configuration management inside scenarios |
| **Helm + ArgoCD** | GitOps for platform |
| **Cluster API** | Manage multiple range clusters |

### Virtualization & Networking
| Tech | Purpose |
|---|---|
| **KVM / QEMU** | Linux virtualization |
| **VMware vSphere / Proxmox** | Bare-metal hypervisors |
| **Cilium** | eBPF networking with powerful policy |
| **Open vSwitch** | Virtual switches for complex topologies |
| **VyOS / pfSense (in VMs)** | Software routers/firewalls |
| **Wireshark / tcpdump** | Packet capture |
| **FRRouting** | BGP/OSPF simulation for network scenarios |

### Traffic & Adversary Simulation
| Tech | Purpose |
|---|---|
| **MITRE Caldera** | Automated adversary emulation (ATT&CK) |
| **Atomic Red Team** | Testable ATT&CK techniques |
| **tc (traffic control)** | Latency, jitter, packet loss injection |
| **Scapy / Trex** | Packet generation |
| **tcpreplay** | Replay real pcaps |
| **Metasploit / Sliver C2** | Adversary frameworks (for scenarios) |
| **Gophish** | Phishing simulation |

### Telemetry & Detection
| Tech | Purpose |
|---|---|
| **osquery** | Host telemetry agent |
| **Sysmon / Auditd** | Windows/Linux event logging |
| **Elastic Agent / Falco** | Runtime threat detection |
| **Wazuh / OSSEC** | Host IDS |
| **Suricata / Zeek** | Network IDS |
| **ELK / OpenSearch** | Centralized logs |
| **ClickHouse** | High-volume event storage |
| **OpenObserve** | Lightweight observability (commercial-friendly license) |

### Scoring Engine
| Tech | Purpose |
|---|---|
| **Go + custom rules engine** | Real-time scoring |
| **ML models (Python + scikit-learn)** | Behavioral anomaly detection |
| **Sigma rules** | Community detection content |
| **MITRE ATT&CK Navigator** | Visualize coverage |

### Identity & Access
| Tech | Purpose |
|---|---|
| **Keycloak** | SSO with SAML/OIDC |
| **Vault** | Secrets management |
| **OpenLDAP** | Directory for lab environments |
| **Teleport / Boundary** | Privileged access management |

### Observability
| Tech | Purpose |
|---|---|
| **Prometheus + Grafana** | Platform metrics |
| **Tempo / Jaeger** | Distributed tracing |
| **Loki** | Logs |
| **Pyroscope** | Profiling |

### Security (for the platform itself!)
| Tech | Purpose |
|---|---|
| **OPA** | Policy enforcement |
| **Falco** | Runtime anomaly detection on the platform |
| **Trivy + Grype** | Image & filesystem scanning |
| **Sigstore** | Supply chain integrity |

---

## 6. Real Data Sources / Pre-Built Scenarios

Unlike the other projects, this one's "data" is **intentionally vulnerable software**. These are real, maintained, production-grade vulnerable applications you orchestrate.

### Tier 1 — Vulnerable Applications (Pre-Built)

| Source | URL | What It Gives |
|---|---|---|
| **DVWA** (Damn Vulnerable Web App) | https://github.com/digininja/DVWA | PHP/MySQL vulnerable web app with 10 difficulty levels |
| **OWASP WebGoat** | https://github.com/WebGoat/WebGoat | Insecure Java web app with lessons |
| **OWASP Juice Shop** | https://github.com/juice-shop/juice-shop | Modern vulnerable web app (Node.js/Angular) |
| **bWAPP** | http://www.itsecgames.com | 100+ vulnerabilities, buggy web app |
| **VulnHub** | https://www.vulnhub.com | 100+ downloadable vulnerable VMs |
| **Metasploitable 2/3** | Rapid7 | Classic intentionally vulnerable Linux VMs |
| **Kubernetes Goat** | https://github.com/madhuakula/kubernetes-goat | Vulnerable k8s cluster for learning |
| **Damn Vulnerable RESTaurant** | https://github.com/rewanthtammaya/damn-vulnerable-restaurant | API security playground |
| **DVGA** (GraphQL) | https://github.com/dolevf/Damn-Vulnerable-GraphQL-Application | GraphQL vulnerabilities |
| **Damn Vulnerable Bank** | https://github.com/rewanthtammaya/damn-vulnerable-bank | Mobile API security playground |
| **Vulnerable Flask App** | https://github.com/rahulbhati/vulnerable-flask-app | Python web vulnerabilities |
| **NodeGoat** | https://github.com/OWASP/NodeGoat | Node.js security playground |

### Tier 2 — Adversary Emulation & TTPs

| Source | URL | What It Gives |
|---|---|---|
| **MITRE Caldera** | https://github.com/mitre/caldera | Adversary emulation engine with ATT&CK plugin |
| **Atomic Red Team** | https://github.com/redcanaryco/atomic-red-team | 1,000+ testable ATT&CK techniques |
| **MITRE ATT&CK** | https://attack.mitre.org | The taxonomy itself |
| **ATT&CK Navigator** | https://github.com/mitre-attack/attack-navigator | Visualize technique coverage |
| **Sigma Rules** | https://github.com/SigmaHQ/sigma | Community detection rules |
| **YARA Rules** | https://github.com/Yara-Rules/rules | Community malware identification rules |
| **LOLBAS** | https://lolbas-project.github.io | Living Off The Land Binaries and Scripts |

### Tier 3 — Blue Team / Detection Tools (Pre-Configured)

| Source | URL | What It Gives |
|---|---|---|
| **Security Onion** | https://securityonionsolutions.com | Free NSM stack |
| **Wazuh** | https://wazuh.com | Free SIEM/XDR |
| **Elastic Stack** | https://www.elastic.co | SIEM + observability |
| **osquery** | https://www.osquery.io | Host telemetry agent |
| **Falco** | https://falco.org | Runtime threat detection |
| **Suricata** | https://suricata.io | Network IDS |
| **Zeek** | https://zeek.org | Network analysis framework |

### Tier 4 — CTF & Range Platforms (Reference Architectures)

| Source | URL | What It Gives |
|---|---|---|
| **CTFd** | https://github.com/CTFd/CTFd | The standard open-source CTF framework |
| **rCTF** | https://github.com/ractf/rctf | Modern CTF framework |
| **GZCTF** | https://github.com/gzctf/gzctf | Modern Chinese-developed CTF platform |
| **ctf-katana** | https://github.com/JohnHammond/ctf-katana | Cyber range + CTF in one |
| **OpenSOC** | AT&T | SIEM/blue-team range in Docker |

### Tier 5 — Sample Attack Datasets

| Source | URL | What It Gives |
|---|---|---|
| **CICIDS2017** | https://www.unb.ca/cic/datasets/ids-2017.html | Labeled intrusion detection dataset |
| **NSL-KDD** | https://www.unb.ca/cic/datasets/nsl.html | Classic IDS dataset |
| **DARPA 1998/1999** | Public archive | Original IDS evaluation dataset |
| **EMBER** | https://github.com/elastic/ember | Malware classification features |
| **VirusShare** | https://virusshare.com | Malware samples (research only) |

---

## 7. Architecture Overview

```
┌──────────────────────────────────────────────────────────┐
│ User Interface (Web)                                      │
│   - Instructor dashboard (scenario authoring, monitoring)│
│   - Trainee dashboard (range access, terminal, scoring)  │
│   - After-action review (timeline, replay, annotations)  │
└────────────────────────┬─────────────────────────────────┘
                         │
┌────────────────────────▼─────────────────────────────────┐
│ API Gateway + Auth (Keycloak)                             │
└────────────────────────┬─────────────────────────────────┘
                         │
┌────────────────────────▼─────────────────────────────────┐
│ Orchestration Control Plane                               │
│   - Scenario Lifecycle Manager (Temporal workflows)       │
│   - Resource Scheduler (cluster-wide quotas)             │
│   - Network Topology Builder (Cilium + OVS)              │
└────────────────────────┬─────────────────────────────────┘
                         │
┌────────────────────────▼─────────────────────────────────┐
│ Range Runners (K8s clusters, multi-region)               │
│   - Per-team namespace + Cilium network policies         │
│   - Vulnerable workloads (KubeVirt VMs + containers)     │
│   - Background traffic generators                         │
│   - Adversary agents (Caldera, Atomic Red Team)          │
└────────────────────────┬─────────────────────────────────┘
                         │
┌────────────────────────▼─────────────────────────────────┐
│ Telemetry Pipeline                                        │
│   - Host telemetry (osquery, Sysmon, Falco)              │
│   - Network telemetry (Suricata, Zeek)                   │
│   - Detection engine (Sigma rules, ML scoring)            │
│   - Event streaming (Kafka → ClickHouse / OpenSearch)    │
└────────────────────────┬─────────────────────────────────┘
                         │
┌────────────────────────▼─────────────────────────────────┐
│ Scoring & Analytics                                       │
│   - Real-time scoring engine (objectives, flags)         │
│   - ATT&CK coverage heatmap                              │
│   - After-action report generator                        │
└──────────────────────────────────────────────────────────┘
```

---

## 8. Core Database Schema

```sql
-- Scenarios (the "exercises")
CREATE TABLE scenarios (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  name TEXT NOT NULL,
  description TEXT,
  difficulty TEXT NOT NULL,           -- 'beginner', 'intermediate', 'advanced', 'expert'
  category TEXT NOT NULL,             -- 'red-team', 'blue-team', 'purple-team', 'ctf'
  duration_minutes INTEGER NOT NULL,
  objectives JSONB NOT NULL,          -- array of objective definitions
  network_topology JSONB NOT NULL,    -- nodes, links, subnets
  mitre_techniques TEXT[],            -- ATT&CK technique IDs
  author_id UUID,
  is_public BOOLEAN DEFAULT false,
  version INTEGER DEFAULT 1,
  created_at TIMESTAMPTZ DEFAULT NOW()
);

-- Scenario runs (instances)
CREATE TABLE runs (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  scenario_id UUID REFERENCES scenarios(id),
  team_id UUID,
  status TEXT NOT NULL,               -- 'pending', 'running', 'paused', 'completed', 'failed'
  started_at TIMESTAMPTZ,
  ended_at TIMESTAMPTZ,
  score INTEGER DEFAULT 0,
  flags_captured TEXT[],
  objectives_completed JSONB,
  cluster_namespace TEXT
);

-- Events (telemetry from ranges)
CREATE TABLE events (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  run_id UUID REFERENCES runs(id) ON DELETE CASCADE,
  ts TIMESTAMPTZ DEFAULT NOW(),
  source_type TEXT NOT NULL,          -- 'host', 'network', 'detection', 'user_action'
  source_id TEXT,                     -- hostname, IP, user ID
  event_type TEXT NOT NULL,           -- 'process_exec', 'network_conn', 'file_write'
  severity TEXT,
  mitre_technique TEXT,               -- T1071, T1059, etc.
  payload JSONB NOT NULL,
  is_attacker BOOLEAN DEFAULT false,
  is_detected BOOLEAN DEFAULT false
);
SELECT create_hypertable('events', 'ts');

CREATE INDEX events_run_ts ON events (run_id, ts DESC);
CREATE INDEX events_technique ON events (mitre_technique);

-- Detections (what the blue team caught)
CREATE TABLE detections (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  run_id UUID REFERENCES runs(id),
  event_id UUID REFERENCES events(id),
  rule_id TEXT NOT NULL,              -- Sigma rule ID
  rule_name TEXT NOT NULL,
  detected_at TIMESTAMPTZ DEFAULT NOW(),
  is_true_positive BOOLEAN,           -- scored after run
  score_value INTEGER DEFAULT 0
);

-- Scoring components
CREATE TABLE scoring_components (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  run_id UUID REFERENCES runs(id),
  component_type TEXT NOT NULL,       -- 'objective', 'detection', 'speed', 'cleanup'
  description TEXT,
  max_points INTEGER NOT NULL,
  earned_points INTEGER DEFAULT 0,
  details JSONB
);
```

---

## 9. Implementation Roadmap (16-Week MVP, after al-Idrisi and Ibn Majid)

### Phase 1 — Platform Skeleton (Weeks 1-3)
**Goal**: Orchestrate a single vulnerable web app (DVWA)

- [ ] K8s cluster setup (kind for dev, EKS for prod)
- [ ] KubeVirt installation
- [ ] Scenario lifecycle manager (Temporal workflows)
- [ ] Per-team namespace + Cilium network policies
- [ ] Web UI: instructor dashboard + trainee dashboard
- [ ] xterm.js terminal + noVNC console access

### Phase 2 — Multi-Host Scenarios (Weeks 4-6)
**Goal**: Spin up Juice Shop + vulnerable API + simulated database

- [ ] Scenario packaging (OCI images)
- [ ] Multi-host network topology builder
- [ ] Open vSwitch + VyOS router VMs
- [ ] Background traffic generator (Markov chain user behavior)
- [ ] Pre-warmed base images for fast cold start

### Phase 3 — Adversary Emulation (Weeks 7-9)
**Goal**: MITRE Caldera running ATT&CK scenarios

- [ ] Caldera deployment + integration
- [ ] Atomic Red Team integration
- [ ] ATT&CK technique selection UI
- [ ] Adversary "playbook" authoring
- [ ] Sliver / Metasploit integration (for advanced scenarios)
- [ ] Realistic attack chains (recon → exploit → lateral movement → exfil)

### Phase 4 — Detection & Scoring (Weeks 10-12)
**Goal**: Wazuh + Suricata + Sigma detecting attacker actions

- [ ] Wazuh deployment (host IDS)
- [ ] Suricata deployment (network IDS)
- [ ] Sigma rule library import
- [ ] Real-time scoring engine (Go)
- [ ] ML-based behavioral anomaly detection (Python)
- [ ] False positive flagging UI

### Phase 5 — Instructor UX & Marketplace (Weeks 13-14)
**Goal**: Drag-and-drop scenario authoring, no YAML required

- [ ] Visual scenario editor (drag VMs onto canvas, draw network)
- [ ] Objective wizard ("capture the flag", "detect this technique")
- [ ] Scenario versioning
- [ ] Public marketplace (browse, rate, share)
- [ ] Scenario import/export (OCI image format)

### Phase 6 — Live Streaming & Replay (Weeks 15-16)
**Goal**: Instructors watch trainees; full replay for after-action review

- [ ] WebRTC low-latency streaming of trainee screens
- [ ] Session replay (OpenObserve + ClickHouse)
- [ ] Timeline annotations (instructor notes during live sessions)
- [ ] After-action report generator (PDF with charts)
- [ ] Whiteboard + COA analysis tools

---

## 10. Portfolio Talking Points

- **Multi-tenancy**: "Per-team VPC isolation via Cilium network policies; ranges never bleed across teams"
- **Scale**: "Spun up 200-host range in 8 minutes; pre-warmed images, parallel bootstrap"
- **Cost optimization**: "Scale-to-zero idle ranges; spot instances for ephemeral workloads"
- **Detection engineering**: "Custom Sigma rules + ML anomaly detection distinguish attacker from background noise"
- **Content authoring UX**: "Drag-and-drop scenario editor — instructors don't write YAML"
- **Standards compliance**: "ATT&CK coverage heatmap maps to NIST 800-181 workforce framework"
- **Performance**: "p95 scoring latency < 500ms during 200-host exercise"
- **Accessibility**: "Screen-reader-friendly terminal, keyboard-navigable — important for diverse learners"
- **Ethical design**: "All exploits sandboxed; no real malware can escape; air-gap option for classified"

---

## 11. Resume Bullet (Drop-In)

> **Cloud-Native Cyber Range Platform**
> Production-grade cyber range orchestrating 200+ host vulnerable networks in <10 minutes via Kubernetes + KubeVirt + Cilium. Integrated MITRE Caldera for adversary emulation, Atomic Red Team for ATT&CK technique testing, and Wazuh + Suricata for detection. Built real-time scoring engine (Go + Python ML) with Sigma rule library and after-action replay. Dual-use: PCTE-style defense training + commercial SOC analyst certification.

---

## 12. Open-Source Inspirations

- **MITRE Caldera** — https://github.com/mitre/caldera (adversary emulation)
- **Atomic Red Team** — https://github.com/redcanaryco/atomic-red-team
- **CTFd** — https://github.com/CTFd/CTFd
- **OpenSOC** — https://github.com/opensoc
- **Security Onion** — https://github.com/Security-Onion-Solutions
- **OpenCTI** — https://github.com/OpenCTI-Platform/opencti (threat intel platform reference)
- **Faraday** — https://github.com/infobyte/faraday (pentest collaboration)

---

## 13. Implementation Considerations

- **Longest time to a meaningful demo** (3–6 months for a vertical slice)
- **Highest infrastructure complexity** — requires real KVM/Kubernetes, not just Docker Compose
- **Highest commercial ceiling in a crowded open-source space** — RangeForce, Cyberbit, Hack The Box dominate
- **Strongest defense alignment but highest barrier** — cyber hiring often requires clearance
- **Reuses upstream infrastructure** — [al-Idrisi](https://github.com/forhad-h/idrisi-platform)'s H3 + PostGIS + Kafka ingestion and [Ibn Majid](https://github.com/forhad-h/majid-platform)'s streaming become the range telemetry pipeline

---

*Ibn al-Haytham is the most infrastructure-intensive project in the portfolio. It assumes the streaming, ingestion, and observability foundations from al-Idrisi and Ibn Majid are already operational.*