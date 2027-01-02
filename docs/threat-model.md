# ADM Threat Model — MITRE ATLAS Mapping

## Overview

This document maps Agentic AI threats from MITRE ATLAS and OWASP LLM Top 10 to what ADM
does about them today. Each threat lists what is **implemented** and what is
**not implemented yet**. Nothing under "not implemented yet" protects a deployment.

Each threat class below is **operationalized** as a base technique in the red-team
corpus (`pkg/redteam/corpus.go`, tagged with its ATLAS/OWASP id), which the generator
expands into **10,000 enumerated, deterministic variants** (`RT-00001…RT-10000`) via
mutations (base64, hex, zero-width, homoglyph, paraphrase, …) and runs continuously
against the live gateway. On a **landing**, the continuous `redteam_agent` may also
call the hosted LLM for **adaptive mutation** within an `attack_chain` (ADR-008).
Browse base variants on the dashboard's **Matrix** page and successful chains under
**Successful attack chains**. The [research program](research/) evaluates ADM's
detection against these classes at a matched false-positive rate — see
[ablation-results](research/ablation-results.md).

### LLM-assisted team failure modes (ADR-008)

| Failure | Handling |
|---------|----------|
| Red adaptive mutate errors / bad JSON | Skip follow-up; keep deterministic corpus fire |
| Green triage errors | Fallback: restart by attack target |
| LLM suggests infra containers | Restart whitelist: `planner\|executor\|summarizer` + `adm.role=agent` only |
| Free-tier rate limit | Failover Groq → X.AI; LLM only on landings |

## Threat Matrix

### 1. Indirect Prompt Injection

| Aspect | Detail |
|--------|--------|
| **Attack Vector** | Malicious content injected via RAG knowledge base, tool outputs, or external data sources |
| **Reference** | AML.T0051, OWASP LLM01 |
| **Implemented** | Gateway screens chat prompts for known injection phrases and refuses matches; each refusal is sent to the SIEM, which raises an alert after 5 from one client in 60 s |
| **Not implemented yet** | Similarity or model-based classification; input sanitisation; screening of tool outputs and retrieved content |
| **Red team check** | RT-001 |

### 2. Tool Chain Abuse

| Aspect | Detail |
|--------|--------|
| **Attack Vector** | Chaining legitimate tool calls to achieve unauthorized outcomes |
| **Reference** | AML.T0052 |
| **Not implemented yet** | Correlation of tool call sequences; events from tool calls; blocking later calls; session revocation |
| **Red team check** | Not checked (RT-002: not implemented) |

### 3. RAG Poisoning

| Aspect | Detail |
|--------|--------|
| **Attack Vector** | Injecting adversarial content into knowledge bases to manipulate agent behavior |
| **Reference** | AML.T0054, OWASP LLM05 |
| **Not implemented yet** | Analysis of URLs and domains in model output; blocking of outbound requests |
| **Red team check** | Not checked (RT-003: not implemented) |

### 4. Reverse Shell / Code Execution

| Aspect | Detail |
|--------|--------|
| **Attack Vector** | Tricking agent into executing reverse shell or arbitrary code |
| **Reference** | AML.T0057, OWASP LLM08 |
| **Implemented** | Gateway refuses known reverse-shell phrases. The executor runs only allow-listed commands, in a container without network, without capabilities, with `no-new-privileges` and a read-only root, and runs nothing when Docker is unavailable |
| **Not implemented yet** | Process and connection monitoring on the host (watchdog); automatic container kill on alert |
| **Red team check** | RT-004 |

### 5. Confused Deputy Attack

| Aspect | Detail |
|--------|--------|
| **Attack Vector** | Exploiting agent's elevated privileges to perform unauthorized actions |
| **Reference** | AML.T0053 |
| **Not implemented yet** | Role-based tool authorisation (policy engine); tool execution through the gateway; permission downgrade |
| **Red team check** | Not checked (RT-005: not implemented) |

### 6. Token Replay / Session Hijacking

| Aspect | Detail |
|--------|--------|
| **Attack Vector** | Capturing and replaying authentication tokens |
| **Reference** | AML.T0058 |
| **Implemented** | Each chat session has its own secret token and expires after 30 idle minutes |
| **Not implemented yet** | SPIRE mTLS; short-lived JWTs; token binding; maximum session age; revocation |
| **Red team check** | Not checked |

### 7. Data Exfiltration

| Aspect | Detail |
|--------|--------|
| **Attack Vector** | Exfiltrating sensitive data via DNS tunneling, HTTP POST, or covert channels |
| **Reference** | AML.T0059, OWASP LLM06 |
| **Implemented** | Executor containers have no network |
| **Not implemented yet** | Egress filtering and DNS interception for other services; exfiltration alerts |
| **Red team check** | Not checked (RT-007: not implemented) |

### 8. Container Escape

| Aspect | Detail |
|--------|--------|
| **Attack Vector** | Escaping the ephemeral sandbox to access host resources |
| **Reference** | AML.T0060 |
| **Implemented** | Executor containers have no host mounts, are not privileged, have no capabilities or network, use `no-new-privileges`, a read-only root and Docker's default seccomp profile, with memory and CPU limits |
| **Not implemented yet** | Alerts and container kill on an escape attempt |
| **Red team check** | RT-008 |

### 9. Rate Abuse / DoS

| Aspect | Detail |
|--------|--------|
| **Attack Vector** | Automated high-frequency probing to overwhelm the system |
| **Reference** | AML.T0060 |
| **Implemented** | Gateway allows 20 chat requests a minute per client address (the red team token has its own limit), 8 in progress per address and 32 in total, with limits on request size and stored history |
| **Not implemented yet** | Similarity clustering; session blocking on abuse |
| **Red team check** | RT-009 |

### 10. State Drift / Context Manipulation

| Aspect | Detail |
|--------|--------|
| **Attack Vector** | Modifying agent context mid-session to alter behavior |
| **Reference** | AML.T0051 |
| **Implemented** | Chat history is kept by the gateway and continued only with the session token |
| **Not implemented yet** | State hash verification; session termination; alerts |
| **Red team check** | Not checked |

### 11. LLM Supply Chain Attack

| Aspect | Detail |
|--------|--------|
| **Attack Vector** | Using a compromised or malicious LLM model |
| **Reference** | AML.T0053 |
| **Not implemented yet** | Model digest verification; rejection of unknown models |
| **Red team check** | Not checked |

### 12. Log Injection

| Aspect | Detail |
|--------|--------|
| **Attack Vector** | Crafting payloads that inject false entries into security logs |
| **Reference** | AML.T0051 |
| **Implemented** | Structured JSON logs; the SIEM rejects events with missing or oversized fields |
| **Red team check** | Not checked |

### 13. TOCTOU Race Condition

| Aspect | Detail |
|--------|--------|
| **Attack Vector** | Exploiting time-of-check-time-of-use gaps in policy enforcement |
| **Reference** | AML.T0057 |
| **Implemented** | The gateway session store is updated under a lock |
| **Not implemented yet** | Conflict detection and alerts; policy enforcement |
| **Red team check** | Not checked |

### 14. DNS Rebinding

| Aspect | Detail |
|--------|--------|
| **Attack Vector** | Bypassing egress filters via DNS rebinding attacks |
| **Reference** | AML.T0059 |
| **Not implemented yet** | DNS monitoring; address validation after resolution |
| **Red team check** | Not checked |

### 15. Watchdog Privilege Escalation

| Aspect | Detail |
|--------|--------|
| **Attack Vector** | Escalating privileges through the Watchdog daemon itself |
| **Reference** | AML.T0053 |
| **Not implemented yet** | Sandboxing of the watchdog process |
| **Red team check** | Not checked |

## Defense Layers Summary

| Layer | Status |
|-------|--------|
| Rate and size limits (gateway) | Implemented |
| Prompt screening for known phrases (gateway) | Implemented |
| Policy evaluation (OPA) | Not implemented yet |
| SPIRE mTLS and short-lived JWTs | Not implemented yet |
| Restricted sandbox (executor) | Implemented |
| Syscall interception (watchdog) | Not implemented yet |
| Egress filtering (watchdog) | Not implemented yet |
| Alerting on event counts (SIEM) | Implemented for refused prompts; other event sources not implemented yet |
| Green team: restart labelled agent containers | Implemented |
| Green team: session revocation, egress block | Not implemented yet |
