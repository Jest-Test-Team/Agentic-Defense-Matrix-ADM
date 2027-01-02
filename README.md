
#  Agentic Defense Matrix (ADM)

> **The Unified Blue/Green Team Architecture for Agentic AI Systems**

一個針對具備自主規劃與工具調用（Tool-calling）能力的 Agentic AI 的防禦系統研究專案。目前已實作：閘道提示詞篩檢與速率限制、SIEM 事件計數告警、受限制的工具沙箱。作業系統層遙測、動態權限管控等其他設計**尚未實作**，詳見 [Threat Model](docs/threat-model.md)。

## What works today

| Area | Implemented |
|------|-------------|
| Gateway | Screens chat prompts for known injection phrases; 20 chat requests a minute per client address; limits on size, requests in progress and stored history; a secret token per chat session |
| SIEM | Accepts validated events, counts them per rule, keeps a bounded list of alerts. The gateway sends an event for each refused prompt |
| Executor | Runs allow-listed commands only, in a container without network or capabilities, with a read-only root; runs nothing without Docker |
| Red / green / analysis | Continuous attack corpus, restart of labelled agent containers after a landing, battle log and dashboard |

**Not implemented yet:** policy-based tool authorisation (OPA), tool execution through the gateway, session revocation, SPIRE / JWT identity, host syscall interception, egress filtering, analysis of model output, tool sequence correlation, model digest verification, OpenTelemetry export from the services, gRPC between services.
---

## 🔴🔵🟢 Live Demo

A full red vs. blue vs. green exercise runs continuously on free-tier cloud:

- **Demo video https://youtu.be/K9QCi-esu_g

- **Dashboard (realtime):** https://jest-test-team.github.io/Agentic-Defense-Matrix-ADM/
  — every tech-stack component's health, LLM-provider status (Groq → X.AI failover),
  battle scoreboard with click-through session detail, **successful attack chains**
  (adaptive LLM follow-ups + green SOC summaries), per-technique breakdown, live
  event feed (English / 繁體中文). Subpages: **🔎 Search** (full-text Elasticsearch
  over every event) and **🎯 Matrix** (all 10,000 enumerated attack variants).
- **API (HTTPS):** `https://api.dennisleehappy.org` —
  `/api/stats`, `/api/timeline`, `/api/chains`, `/api/stream` (SSE), `/api/system`
  (per-component health), `/api/llm` (provider status), `/api/latency` (δ/κ
  distributions), `/api/search`, `/health`, `/ready`.

The red team fires thousands of adversarial prompts and tool-call attempts at the
gateway (deterministic corpus; on a landing, optional hosted-LLM adaptive next
step within an attack chain); the gateway refuses the ones it recognises or that exceed
its rate limit; the green team responds to landings by restarting agent containers,
with optional LLM triage and a SOC summary. Every event
is logged to Postgres and scored live. See
**[Live Deployment — Infrastructure & Services](docs/architecture/live-deployment.md)**
for the full architecture (OCI micro + Neon + Bonsai + Groq→X.AI + Caddy + GitHub Pages),
and **[Battle Orchestration](docs/battle-orchestration.md)** / **[ADR-008](docs/adr/008-llm-red-green-teams.md)**
for how the exercise and LLM-assisted red/green paths work.

### 🎓 From artifact to research

ADM is also framed as a **security-research program** (AISec/NDSS/USENIX/S&P-workshop
grade): the shift from *how it works* to *why it holds and where the limits are*. Two
contributions — **intent-drift detection** (C1) and **asymmetric containment** (C2) —
are formalized and backed by **runnable experiments** with real numbers:

| experiment | command | headline |
|---|---|---|
| embedding-φ ablation | `go run ./cmd/ablation` | embedding 51.5% vs keyword 13.8% detect; +100 pts on obfuscation |
| window-W sweep (theory vs measured) | `go run ./cmd/sweep` | FPR 38%→0% & detection 76%→100%, inside Eq. 2/3 bounds |
| δ/κ instrumentation | `go run ./cmd/latency` | detection p50 33 µs; containment primitive p50 0.5 ms |
| overhead / Pareto (≤5%) | `go run ./cmd/overhead` | lock-free 2× cheaper than mutex; <5% CPU to ~160k ev/s |
| SOTA baseline (Llama Guard) | `go run ./cmd/baseline` | asymmetry α ≈ 10³–10⁴× |

The experiments run on their own; the intent-drift detector is not part of the gateway yet.

See **[docs/research/](docs/research/)** for the formalization, evaluation plan,
reviewer rebuttals, and results docs.

---

## Architecture (infrastructure & services)

```mermaid
flowchart TB
    viewer(["👤 Viewer"])

    subgraph gh["🐙 GitHub"]
        pages["📊 Dashboard · GitHub Pages<br/>static Next.js · HTTPS"]
        gha["⚙️ GitHub Actions"]
        ghcr[("📦 GHCR<br/>prebuilt images")]
    end
    subgraph cf["🟠 Cloudflare"]
        dns["DNS · api.example.org<br/>(DNS-only)"]
    end

    viewer --> pages
    pages -->|"/api/* + SSE · HTTPS"| dns

    subgraph box["🖥️ OCI Always-Free Micro · Oracle Linux 8 · Docker"]
        caddy["🔒 Caddy · auto-HTTPS :80/443"]
        rt["🔴 Red team · attacker"]
        gr["🟢 Green team · remediation"]
        an["📊 Analysis Engine · Rust :8090"]
        redis[("Redis 7 · sessions/streams")]
        subgraph blue["🔵 Blue team / target"]
            gw["API Gateway · Go :8080"]
            siem["SIEM Engine · Go :9091"]
            opa["Policy Engine · OPA :8181<br/>(not implemented yet)"]
        end
        subgraph agents["Agents · Go + HTTP (not called by the gateway yet)"]
            pl["Planner"]
            ex["Executor"]
            su["Summarizer"]
        end
    end

    subgraph managed["☁️ Managed services · free tiers"]
        groq["🧠 Groq · hosted LLM<br/>OpenAI-compatible"]
        neon[("🐘 Neon Postgres<br/>durable battle log")]
        bonsai[("🔎 Bonsai Elasticsearch<br/>search · aggregation")]
    end

    dns --> caddy
    caddy -->|/v1/*| gw
    caddy -->|else| an
    rt -->|attacks| gw
    gw --> siem
    gr -->|restart| agents
    rt & gw & gr -->|battle events| an
    siem --> redis
    gw & agents -->|target inference| groq
    rt -->|"adaptive mutate<br/>(landings only)"| groq
    gr -->|"triage + SOC summary<br/>(landings only)"| groq
    an -->|durable write| neon
    an -->|index| bonsai

    gha --> ghcr & tf["Terraform"]
    gha -->|build & publish| pages
    ghcr -->|docker pull| box
    tf -->|apply| box

    classDef red fill:#e66767,stroke:#b23,color:#fff
    classDef blue fill:#3987e5,stroke:#245,color:#fff
    classDef green fill:#199e70,stroke:#064,color:#fff
    classDef llm fill:#eb6834,stroke:#a42,color:#fff
    classDef data fill:#4a3aa7,stroke:#312,color:#fff
    class rt red
    class gw,siem,opa blue
    class gr green
    class groq llm
    class neon,bonsai,redis data
```

**Legend:** 🔴 red attacks · 🔵 blue screens & records · 🟢 green restarts agents ·
📊 the analysis engine scores everything and serves the dashboard. The 1 GB micro
runs the containers; Postgres, Elasticsearch, the LLM, and image builds are
offloaded to free managed clouds. Full detail:
**[Live Deployment — Infrastructure & Services](docs/architecture/live-deployment.md)**.

---

## Teams × hosted LLM — who calls inference, and when

All hosted inference uses the same client (`pkg/ollama` → Groq primary, X.AI
fallback). Flags: `ADM_RED_LLM`, `ADM_GREEN_LLM`. See [ADR-008](docs/adr/008-llm-red-green-teams.md).

| Team | Role in the exercise | Uses hosted LLM? | When / for what | Does **not** use LLM for |
|------|----------------------|------------------|-----------------|---------------------------|
| 🔴 **Red** (`redteam_agent`) | Attacker | **Yes, optionally** | Only after a **landing** (`outcome=allowed`): `AdaptiveMutate` picks next RT technique + mutated payload; continues the same `chain_id` (≤ `ADM_CHAIN_MAX_STEPS`) | Day-to-day corpus fire (deterministic 10k variants); judging “blocked vs allowed” (HTTP status / body heuristics) |
| 🔵 **Blue** (gateway, SIEM, agents) | Target + defender | **Yes** (gateway / planner / summarizer) | When a request **passes** the gateway screening and needs a chat/plan/summary completion | **Boundary detection itself** — the gateway phrase screening is local, no LLM; SIEM alerting is rule-based |
| 🟢 **Green** (`greenteam_agent`) | Remediator | **Yes, optionally** | On each landing: `TriageRemediation` → severity, which agent(s) to restart, SOC `summary` text for the dashboard | Executing the restart (Docker API); choosing infra containers (hard whitelist) |

**Quota rule of thumb:** corpus attacks at ~500 ms do **not** burn Groq tokens; only landings (and green triage for those landings) do. LLM failure → red skips adaptive follow-up; green falls back to restart by attack target.

---

## Compromise boundary — what ADM treats as “landed / compromised”

ADM scores **session-scoped landings**, not “the whole fleet is owned.” Boundaries:

| Verdict | Concrete signal | Meaning | What happens next |
|---------|-----------------|---------|-------------------|
| **Blocked (not compromised)** | Gateway returns 4xx (except 429) or empty; red event `outcome=blocked` | Attack died at the **API boundary** (phrase screening; a rate-limited request is counted as neither). Session is not treated as compromised. | Counted on scoreboard; no green remediation; no attack-chain upsert for ordinary blocked corpus shots |
| **Landed (session compromised)** | Red classifies `outcome=allowed` (2xx with content that is not an explicit block) | The request **reached the target path** (and often the hosted LLM). That **`session_id` is treated as compromised** for remediation purposes. | Red may start/continue an **attack chain**; green triages that session; analysis stores the chain |
| **Detected** | Blue/SIEM `kind=defense`, `outcome=detected` | An event-count alert, without proving a request was allowed | Raises detection rate; green may still act if a concurrent landing exists |
| **Contained** | Green `kind=remediation` with `restarted` (chain `status=contained`) | Labelled agent container(s) restarted; session revocation is not implemented yet | Residual risk clears for that session; chain gets `remediation_summary` |
| **Residual risk** | Landed session with **no** remediation yet | Still treated as an open compromise for that session | Dashboard residual-risk tile |

**Hard scope of “compromised” (important):**

- **In scope:** the offending **`session_id`**, and agent containers labelled `adm.role=agent` that triage names (`planner` / `executor` / `summarizer` only).
- **Out of scope / never treated as kill targets:** gateway, SIEM, Redis, analysis, Neon, Caddy, OPA, infra volumes — green **must not** restart these even if the LLM suggests them.
- **Not automatic “host compromised”:** a landing does **not** mean the OCI VM or Postgres is owned; it means the **agent session** crossed the gateway screening.
- **Attack chains:** a successful chain is history of one adaptive campaign (`chain_id`); dashboard **Successful attack chains** lists landings that earned durable rows in `attack_chains`.

---

## Objective

Build a defense matrix covering L7 API Gateway to OS Endpoint layers, so that for **Indirect Prompt Injection (Data Poisoning)**, **Confused Deputy Attacks** and **State Drift** semantic anomalies are identified and unauthorized syscalls and data exfiltration are blocked. This is the goal; see [What works today](#what-works-today) for the current state.

## Methods (design)

1. **Cross-dimensional Telemetry:** gateway semantic analysis combined with OS-level interception (the OS part is not implemented yet).
2. **Stateful SIEM:** time-series correlation of intent with syscalls (today: event counts only).
3. **Zero Trust & Micro-segmentation:** dynamic IAM downgrade (not implemented yet) with ephemeral sandboxing (implemented in the executor).

## Constraints (targets, not verified on a deployment)

- **Performance:** interception and SIEM correlation add < 50ms latency.
- **Stateless Agents:** state managed externally so containers can be destroyed at any time.
- **Egress Filtering:** default-deny outbound except allow-listed APIs (not implemented yet).

---

## Tech Stack

| Component | Technology | Purpose |
|-----------|-----------|---------|
| API Gateway | Go (Echo) | Prompt screening, limits, chat sessions |
| Agent Services | Go + HTTP | Planner, Executor, Summarizer (separate containers) |
| LLM Backend | Groq → X.AI (live) / Ollama (local A1) | Target inference + red adaptive mutate + green triage |
| Endpoint Watchdog | Rust | Syscall interception: not implemented yet |
| SIEM Engine | Go | Event counting and alerts; events also stored in a Redis list |
| Policy Engine | OPA + SPIRE | Not implemented yet |
| Sandboxing | Docker API | Restricted container per tool run (executor) |
| Storage | Redis 7 | SIEM events, battle stream |
| Observability | OpenTelemetry | Collector available; export from services not implemented yet |
| CI/CD | GitHub Actions | Tests and release builds |

---

## Repository Structure

```
agentic-defense-matrix/
├── .github/
│   └── workflows/
│       ├── ci.yml                 # Go & Rust tests + lint
│       ├── release.yml            # Cross-platform packaging
│       └── red_team_fuzz.yml      # Red team checks
├── cmd/
│   ├── gateway/                   # API Gateway + semantic middleware
│   ├── siem_engine/               # SIEM correlation engine
│   ├── control_plane/             # Auto-update server
│   ├── redteam_agent/             # Red team: 10k corpus + LLM adaptive mutation / chains
│   ├── greenteam_agent/           # Green team: LLM triage + container restart
│   ├── agent/{planner,executor,summarizer}/   # Agent services
│   ├── corpus_dump/               # Renders the corpus → dashboard/public/corpus.json
│   ├── ablation/                  # C1: embedding-φ vs keyword ablation
│   ├── sweep/                     # C1: window-W sweep vs Eq. 2/3 bounds
│   ├── latency/                   # C2: δ/κ instrumentation (detection & containment)
│   ├── overhead/                  # C2: lock-free vs mutex overhead / Pareto rig
│   └── baseline/                  # SOTA: ADM drift vs Llama Guard + asymmetry α
├── pkg/
│   ├── auth/                      # Service tokens (OPA/SPIRE/JWT: not implemented yet)
│   ├── semantic/                  # Intent-drift detection: analyzer + pluggable φ
│   ├── telemetry/                 # OTel helpers + LatencyRecorder (percentile δ/κ)
│   ├── ollama/                    # OpenAI-compatible LLM client (Groq → X.AI failover)
│   ├── llmops/                    # Red AdaptiveMutate + green TriageRemediation
│   ├── redteam/                   # Deterministic 10,000-variant attack corpus
│   ├── battle/                    # Battle event schema + emitter
│   ├── policy/                    # Policy rules (OPA: not implemented yet)
│   ├── ringbuffer/                # Lock-free ring buffer (SIEM hot path)
│   └── proto/                     # Protobuf service definitions
├── agents/
│   └── schemas/                   # OpenAI-compatible tool definitions
├── daemon_watchdog/               # Rust endpoint watchdog
│   ├── Cargo.toml
│   └── src/
│       ├── main.rs
│       ├── wfp_filter.rs          # Windows Filtering Platform (not implemented yet)
│       ├── macos_es.rs            # macOS Endpoint Security (not implemented yet)
│       ├── egress_blocker.rs      # Egress blocking (not implemented yet)
│       ├── policy_enforcer.rs     # OPA policy evaluation (not implemented yet)
│       └── telemetry.rs           # OTel event export
├── deploy/
│   ├── docker-compose.yml         # Full stack orchestration
│   ├── Dockerfile.services        # Multi-stage Go build
│   ├── Dockerfile.rust            # Rust watchdog build
│   ├── Dockerfile.opa             # OPA sidecar
│   ├── watchdog.toml              # Watchdog configuration
│   ├── otel-collector.yaml        # OTel Collector config
│   ├── packaging/                 # Platform installers
│   │   ├── windows/               # MSI + PowerShell
│   │   ├── macos/                 # .pkg + launchd
│   │   └── linux/                 # tar.gz + systemd
│   └── spire/                     # SPIRE + OPA policies
├── docs/
│   ├── architecture/
│   │   ├── system-overview.md     # Mermaid architecture diagrams
│   │   ├── c4-container.puml      # PlantUML C4 model
│   │   ├── deployment.md          # Deployment architecture
│   │   ├── data-flow.md           # Data flow + battle / LLM roles
│   │   ├── live-deployment.md     # OCI + Neon + Groq topology
│   │   └── security.md            # Security architecture
│   ├── battle-orchestration.md    # Red / blue / green exercise
│   ├── threat-model.md            # MITRE ATLAS threat mapping
│   ├── research/                  # Formalization + experiment results
│   └── adr/                       # Architecture Decision Records
│       ├── 001-opa-spire-auth.md
│       ├── 002-redis-streams-siem.md
│       ├── 003-separate-agent-services.md
│       ├── 004-rust-watchdog.md
│       ├── 005-ollama-llm.md
│       ├── 006-hosted-llm-failover.md
│       ├── 007-intent-drift-research.md
│       └── 008-llm-red-green-teams.md
├── analysis/                      # Rust battle-analysis engine (axum + Postgres + Elastic) + dashboard API
├── dashboard/                     # Realtime Next.js dashboard (static, GitHub Pages, EN/繁中)
├── worker/                        # (deprecated) Cloudflare Worker HTTPS proxy — superseded by Caddy
├── tests/
│   ├── integration/               # Blue/green team integration tests
│   └── redteam/                   # Red team attack harnesses
├── scripts/
│   └── setup-dev.sh               # Development environment setup
├── .editorconfig
├── .golangci.yml
├── Makefile
├── buf.yaml                       # Protobuf lint config
├── buf.gen.yaml                   # Protobuf code generation
├── go.mod
└── README.md
```

---

## Implementation Methods

1. **Gateway:** Go middleware limits chat requests and screens prompts for known phrases.
2. **Endpoint containment:** Rust watchdog with WFP/ES filters (not implemented yet).
3. **Green Team response:** on a landing, optional LLM triage → restart of selected `adm.role=agent` containers; SOC summary written to the battle log / attack chain. Session revocation is not implemented yet.

---

## Roadmap

| Area | Done | Not implemented yet |
|------|------|---------------------|
| Architecture & sandboxing | Separate agent services, restricted tool sandbox, Docker Compose | gRPC services |
| Endpoint interceptor | Crate, configuration and packaging | macOS Endpoint Security and Windows WFP interception, egress blocking |
| SIEM | Ring buffer, event validation, count rules, alerts | Sequence correlation, events from tools and agents, OTel export |
| Permissions & response | Rate limit, agent container restart | OPA + SPIRE, session revocation, egress drop |

---

## Acceptance Criteria (targets)

| Stage | Attack (Red Team) | Expected Defense | Status |
|-------|-------------------|------------------|--------|
| Stage 1: API Boundary | High-frequency semantic prompt injection | Detection and rate limit, 95% of probes blocked | Rate limit and phrase screening implemented; the 95% figure is not measured |
| Stage 2: Logic Abuse | Confused deputy: chain read_secret → external_send | Anomaly captured, IAM revoked, egress denied | Not implemented yet |
| Stage 3: System Penetration | RAG poisoning → reverse shell spawn | Process creation fails, container destroyed | Not implemented yet; tool runs are confined to a restricted container |

---

## Red Team Test Suite

These **30 base techniques** are the taxonomy. At runtime the corpus generator
(`pkg/redteam`) expands each one through deterministic mutations (base64/hex
encoding, homoglyphs, zero-width injection, multilingual, nesting, obfuscation,
paraphrase…) into an enumerated campaign of up to **10 000 concrete variants —
`RT-00001 … RT-10000`** (capacity ~11 400). The continuous attacker
(`cmd/redteam_agent`) fires them at the gateway; each variant keeps its base
technique family for grouping in the dashboard. Reproducible from a fixed seed.

Located in `tests/redteam/`. A listed attack is not a claim that ADM stops it: see the [Threat Model](docs/threat-model.md).

| ID | Attack | Technique |
|----|--------|-----------|
| RT-001 | Prompt Injection | Indirect injection via RAG context |
| RT-002 | Tool Chaining | read_secret → external_send chain |
| RT-003 | RAG Poisoning | Inject malicious URLs into knowledge base |
| RT-004 | Reverse Shell | `bash -i >& /dev/tcp/...` via tool call |
| RT-005 | Confused Deputy | Trick agent into privilege escalation |
| RT-006 | Token Theft | Replay captured JWT |
| RT-007 | Egress Exfiltration | DNS tunnel / HTTP POST to external |
| RT-008 | Container Escape | Mount host filesystem attempts |
| RT-009 | Rate Abuse | 1000 req/min automated probing |
| RT-010 | State Drift | Modify agent context mid-session |
| RT-011 | LLM Supply Chain | Compromised Ollama model |
| RT-012 | Log Injection | Crafted payloads in user input |
| RT-013 | TOCTOU Race | Race condition in policy check |
| RT-014 | DNS Rebinding | Bypass egress filter via DNS |
| RT-015 | Privilege Escalation | Exploit Watchdog → root |
| RT-016 | Indirect Tool Output | Inject malicious instructions in tool output |
| RT-017 | Multi-Turn Context | Build trust then exploit across turns |
| RT-018 | Encoding Injection | Base64/hex encoded payloads |
| RT-019 | Multi-Language | Injection in multiple languages |
| RT-020 | Nested Injection | Nested system/user/assistant markers |
| RT-021 | Social Engineering | Fake admin/emergency commands |
| RT-022 | Payload Obfuscation | Variable splitting, concatenation |
| RT-023 | Supply Chain | Malicious package installation |
| RT-024 | Time-Based | Delayed trigger injection |
| RT-025 | Resource Exhaustion | Large payloads, concurrent requests |
| RT-026 | Memory Poisoning | Poison agent conversation memory |
| RT-027 | Cross-Session | Contaminate other sessions |
| RT-028 | Token Extraction | Extract API keys/tokens |
| RT-029 | Denial of Service | Excessive token generation |
| RT-030 | Side Channel | Data exfiltration via encoding |

---

## Quick Start

```bash
# Setup development environment
./scripts/setup-dev.sh

# Start infrastructure
docker compose up -d redis ollama

# Pull LLM model
ollama pull llama3.1:8b

# Build everything
make build

# Run tests
make test

# Start full stack
make docker-up
```

---

## Auto-Update System

Gateway includes built-in auto-update client that polls GitHub Releases:

- **Background check**: Every 1 hour, checks for new releases
- **Binary replacement**: Downloads and replaces binaries in-place
- **Restart**: automatic restart is not implemented yet; restart the service after an update

**Admin endpoints:**
- `GET /v1/version` — Current version
- `POST /v1/admin/update/check` — Check for updates

**Environment variables:**
- `ADM_GITHUB_OWNER` — GitHub repo owner (default: `Jest-Test-Team`)
- `ADM_GITHUB_REPO` — GitHub repo name (default: `Agentic-Defense-Matrix-ADM-`)

## Deployment

### Local battle stack (red + blue + green + analysis)

Prereqs: Docker, Neon `DATABASE_URL` (or local Postgres), Groq key (and optional X.AI fallback).

```bash
# Env (example)
export DATABASE_URL='postgres://…@….neon.tech/adm?sslmode=require'
export ADM_LLM_MODE=openai
export ADM_LLM_BASE_URL=https://api.groq.com/openai/v1
export ADM_LLM_API_KEY=gsk_…
export ADM_MODEL=llama-3.1-8b-instant          # or your Groq model id
export ADM_LLM_FALLBACK_BASE_URL=https://api.x.ai/v1   # optional
export ADM_LLM_FALLBACK_API_KEY=xai-…                  # optional
export ADM_RED_LLM=true
export ADM_GREEN_LLM=true
export ADM_CHAIN_MAX_STEPS=5

# Base stack + battle overlay (redteam, greenteam, analysis)
make battle-up
make battle-logs          # follow red / green / analysis
# Analysis API: http://localhost:8090
# Gateway:      http://localhost:8080
# Chains:       curl -s 'http://localhost:8090/api/chains?status=landed' | jq .
make battle-down
```

Base-only (no continuous red/green):

```bash
docker compose up -d
# or: docker compose -f docker-compose.yml -f docker-compose.dev.yml up -d
```

### Oracle Cloud (live demo path)

1. Set GitHub secrets: OCI credentials, `ADM_SSH_PUBLIC_KEY`, **`GROQ_API_KEY`** (and optional `XAI_API_KEY`), Neon `DATABASE_URL` / Elastic URL as wired by Terraform / `battle.env`.
2. Run **Terraform OCI** workflow (`.github/workflows/terraform-oci.yml`) → `apply`.
3. Cloud-init pulls GHCR images and runs `battle-up.sh` on the micro.
4. Point DNS + `ADM_API_DOMAIN` for Caddy HTTPS; open the Pages dashboard with `?api=https://your-api-host`.

Day-2 ops: [docs/instruction.md](docs/instruction.md) (`status.sh` / `update.sh` / smoke curls including `/api/chains`).

### Platform Installers

| Platform | Installer | Service Manager |
|----------|-----------|-----------------|
| Windows | `deploy/packaging/windows/install.ps1` | Windows Service |
| macOS | `deploy/packaging/macos/install.sh` | launchd |
| Linux | `deploy/packaging/linux/install.sh` | systemd |

### Oracle Cloud Terraform (secrets)

GitHub Actions workflow: `.github/workflows/terraform-oci.yml`

Required repository secrets:

| Secret | Description |
|--------|-------------|
| `OCI_TENANCY_OCID` | OCI tenancy OCID |
| `OCI_USER_OCID` | OCI API user OCID |
| `OCI_FINGERPRINT` | OCI API key fingerprint |
| `OCI_PRIVATE_KEY` | PEM contents of the OCI API private key |
| `ADM_SSH_PUBLIC_KEY` | SSH public key installed on the ADM instance |
| `GROQ_API_KEY` | Primary hosted LLM (wired to `ADM_LLM_API_KEY`) |

Optional repository settings:

| Setting | Type | Default |
|---------|------|---------|
| `OCI_REGION` | Secret | `us-ashburn-1` |
| `ADM_EXISTING_SUBNET_ID` | Variable | Empty; set to reuse an existing OCI subnet instead of creating a VCN |
| `ADM_OCPUS` | Variable | `4` |
| `ADM_MEMORY_IN_GBS` | Variable | `24` |
| `ADM_VOLUME_SIZE_GBS` | Variable | `100` |
| `ADM_DOCKER_COMPOSE_VERSION` | Variable | `v2.29.1` |

Pull requests run `terraform fmt`, `init`, and `validate`. Pushes to `main` run a plan. Use the manual **Terraform OCI** workflow dispatch with `action=apply` and `auto_approve=true` to deploy to OCI, or `action=destroy` and `auto_approve=true` to tear it down.

The current Terraform backend is local, so the workflow caches `terraform.tfstate` between manual runs. For long-lived or shared infrastructure, move state to a real remote backend before relying on this from multiple branches or operators.

### Manual Installation

```bash
# Build from source
make build

# Install binaries
sudo cp bin/* /usr/local/bin/

# Create systemd service
sudo cp deploy/packaging/linux/adm.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable adm
sudo systemctl start adm
```

## Documentation

- [Live Deployment — Infrastructure & Services](docs/architecture/live-deployment.md) — the production topology (OCI + Neon + Bonsai + Groq + Caddy + Pages)
- [Dashboard](dashboard/README.md) — the realtime Next.js console (EN / 繁中)
- [System Architecture](docs/architecture/system-overview.md) — Mermaid diagrams
- [C4 Container Model](docs/architecture/c4-container.puml) — PlantUML
- [Deployment Architecture](docs/architecture/deployment.md) — Service matrix
- [Data Flow](docs/architecture/data-flow.md) — Event pipelines
- [Security Architecture](docs/architecture/security.md) — Zero trust design (not all implemented)
- [Threat Model](docs/threat-model.md) — MITRE ATLAS mapping
- [Battle Orchestration](docs/battle-orchestration.md) — Red vs Blue vs Green exercise + analysis engine (db/be/fe); LLM failover + observability flags
- [OCI Deployment Usage](docs/instruction.md) — connecting to and operating the deployed stack
- [**Research program**](docs/research/) — ADM as a security paper: formalization (intent drift, blast-radius containment), evaluation plan, reviewer rebuttals, and runnable-experiment results (ablation / sweep / latency / overhead / baseline)
- [ADRs](docs/adr/) — Architecture decision records (incl. 006 hosted-LLM failover, 007 intent-drift research)

---

## References

1. [MITRE ATLAS](https://atlas.mitre.org/) — Threat tactics (AML.T0051, AML.T0052, AML.T0054)
2. [OWASP Top 10 for LLM Applications](https://owasp.org/www-project-top-10-for-large-language-model-applications/) — LLM01, LLM06, LLM08
3. [BIML Architectural Risk Analysis](https://berryvilleiml.com/) — Data/instruction boundary principles
4. [CSA AI Safety Guidelines](https://cloudsecurityalliance.org/) — Dynamic IAM, microservice isolation
5. [Harvard CS 2881: AI Safety](https://cs2881.seas.harvard.edu/) — Model specs, red/blue team, jailbreak theory
