# Roady Core – Product Requirements Document

## Product Mission

Enable developers and AI agents to **plan once, execute many times, and detect drift continuously**.

---

## Target Users

### Primary
- Individual developers
- Senior engineers using AI tools
- Open-source maintainers

### Secondary
- Tech leads
- Consultants hopping between repos

---

## Key Jobs To Be Done

### JTBD 1 – Planning
“When I start a project, I want a clear plan derived from intent, not a blank slate.”

### JTBD 2 – Continuity
“When I come back later (or someone else does), I want to know exactly where we are.”

### JTBD 3 – Drift Awareness
“When reality changes, I want to know *what* drifted and *why*.”

### JTBD 4 – AI Efficiency
“When using AI, I don’t want to keep re-explaining context.”

---

## Core Functional Areas

---

### 1. Spec Lifecycle

#### Inputs
- Existing PRDs
- Markdown docs
- README files
- Guided prompts
- AI-assisted inference (optional)

#### Capabilities
- Generate initial ProductSpec
- Normalize & validate
- Version and hash features
- Explain spec back to user

#### Non-goals
- No speculative requirements
- No silent mutation

---

### 2. Plan Lifecycle

#### Plan Definition
- DAG of tasks
- Each task:
  - references a feature
  - pins a feature hash
  - declares dependencies
  - declares skill + model hint

#### Capabilities
- Deterministic generation
- AI-assisted suggestion
- Human approval required
- Diffable plans

---

### 3. Drift Detection

#### Drift Types
- Spec drift
- Plan drift
- Code drift
- Policy drift

#### Output
- Structured findings
- SARIF output
- Human-readable summaries

#### Philosophy
Drift ≠ failure  
Undetected drift = failure

---

### 4. Status & Querying

Roady must answer instantly:
- What phase are we in?
- What tasks are active?
- What’s blocked?
- What drift exists?
- What changed recently?

---

### 5. CLI & MCP

#### CLI
- Scriptable
- Explicit verbs
- No magic defaults

#### MCP
- Enables AI tools to:
  - read spec
  - read plan
  - ask status
  - propose changes

---

## Collaboration Model (Core)

- Git-based async
- `.roady/` committed optionally
- No real-time locking
- Conflicts resolved like code

---

## Out of Scope (Core)

- Ownership tracking
- Real-time presence
- Team dashboards
- Forecasting
- Billing
- Compliance

---

## Success Metrics

- Reduced AI token usage
- Reduced replanning frequency
- Faster onboarding
- Earlier drift detection# Roady – Technical Design Document

## Architectural Style

- Domain Driven Design (DDD)
- Event-oriented
- Deterministic artifacts
- MCP-first agent interface

---

## Core Domains

### Spec Domain
Entities:
- **ProductSpec**: The root of intent.
- **Feature**: Functional blocks.
- **Requirement**: Atomic conditions (structured).

Invariants:
- Feature hashes must be stable.
- Full validation before persistence.

---

### Plan Domain
Entities:
- **Plan**: The logical execution graph.
- **Task**: Units of work derived from Requirements.

Invariants:
- Strictly Directed Acyclic Graph (DAG).
- Each task pins a feature/requirement hash.
- No forward-looking dependencies.

---

### Drift Domain
Entities:
- **Finding**: A single discrepancy.
- **Report**: Aggregated state of alignment.

Rules:
- Drift detection is additive.
- No "auto-fix" without explicit user approval.

---

### Policy Domain
Purpose:
- Constrain behavior (e.g., WIP limits).
- Govern AI usage (provider/model routing).
- Prevent prohibited transitions.

Policy never:
- Mutates user intent silently.
- Hides violations from the audit trail.

---

## State Management

Uses **statekit** to model:
- **Spec**: `draft` → `approved` → `locked`
- **Plan**: `proposed` → `approved`
- **Task**: Triage → Backlog or Todo → In Progress → Done, or Canceled ([capture.md](capture.md#triage))
- **Drift**: `detected` → `acknowledged` → `accepted`

---

## Resilience

Uses **fortify** to handle:
- AI provider transient failures.
- Execution timeouts (30s default).
- Fallback to guided/manual flows.
- Deterministic exponential backoff retries.

---

## AI Routing

- **Provider Abstraction**: Decoupled via `ai.Provider` interface.
- **Factory Pattern**: Centralized instantiation of Ollama, OpenAI, Anthropic, Gemini, or Mock.
- **Policy Control**: `policy.yaml` controls AI usage and limits; `.roady/ai.yaml` sets provider/model defaults.

---

## CLI Design

Command groups:
- `roady init`: Initialize planning in a repository.
- `roady spec *`: `import`, `validate/lint`, `explain`.
- `roady plan *`: `generate`, `approve`, `reject`, `prune`.
- `roady drift *`: `detect`, `explain`.
- `roady project add NAME --status STATUS [--json]`, `roady project edit ID`,
  `roady project list` and `roady project show ID` manage projects.
- `roady project update ID --health on-track|at-risk|off-track -m TEXT [--json]`
  says how a project is going. The text is written into the repository.
  [Project updates](advanced.md#project-updates)
- `roady project milestone add PROJECT-ID NAME [--json]`,
  `roady project milestone edit ID` and `roady project milestone remove ID`
  manage milestones. Both add commands return the generated id.
- `roady initiative add`, `edit`, `list`, `show` and `update` collect projects
  across repositories, in the user's data directory. [Initiatives](advanced.md#initiatives)
- `roady add`, `roady edit` and `roady task list` take `--project ID` and
  `--milestone ID`. A milestone id works on its own.
  [Project commands](advanced.md#projects-and-milestones)
- `roady status`: High-level summary.
- `roady project adopt [NAME ...] --dry-run` previews moving separate plans
  into the repository plan.
- `roady status --figures --json` reports recorded dates, task counts and
  pace. Use `--project ID`, `--label` and `--status` to filter and
  `--since YYYY-MM-DD --by day|week` to set the period.
  [Status figures](advanced.md#status-figures)

Flags:
- `--validate`: Strict check.
- `--explain`: AI analysis.
- `--diff`: Structural comparison.
- `--json`: Machine-readable output.

---

## Audit

### Event Log (`events.jsonl`)
- **Format**: JSON-Lines for high performance and grep-ability.
- **Content**: Every state transition, plan change, and AI operation is recorded.
- **Actor**: Tracks whether an action was performed by a `human` or an `ai`.

---

## Guard-based Enforcement

Roady utilizes **statekit guards** to bridge the gap between "State Integrity" and "Business Policy."

1. **State Integrity**: Handled by the FSM (e.g., "Cannot complete a task that hasn't started").
2. **Policy Enforcement**: Injected as a runtime guard function into the FSM.
   - **WIP Limit**: Count `in_progress` tasks in `state.json` before allowing `start`.
   - **Dependencies**: Check that all `depends_on` tasks are marked as `done` before allowing `start`.
   - **Approval**: Verify `plan.json` is in `approved` status before allowing any execution events.

---

## Drift Classification Details

Roady classifies discrepancies into four logical categories:

1. **Structural Drift (Plan vs. Spec)**:
   - Missing tasks for defined requirements.
   - Tasks existing without a corresponding requirement (Orphans).
2. **Implementation Drift (Code vs. State)**:
   - A task is marked `done` but its implementation file is missing or empty.
3. **Policy Drift (State vs. Policy)**:
   - Current execution violates global rules (e.g., WIP limit exceeded by direct manual edit of state).
4. **Intent Drift (Spec vs. Reality)**:
   - The specification no longer reflects the current project North Star (usually detected via AI analysis of recent conversations/docs).

---

## MCP Interface

The Model Context Protocol (MCP) server exposes Roady's deterministic state to AI agents:

Note: `pkg/mcp` currently forwards to `internal/infrastructure/mcp` for compatibility. New code should import the infrastructure package directly.

- **`roady_init`**: Allow agents to scaffold new projects.
- **`roady_spec_get` / `roady_spec_explain`**: Provide structural and architectural context.
- **`roady_plan_generate` / `roady_plan_approve`**: Orchestrate the planning lifecycle.
- **`roady_task`**: Enable agents to "check out" and "check in" work.
- **`roady_drift`** (`detect`, `explain`): Empower agents to self-correct and identify misalignments.

---



## Storage: `.roady/`



Roady uses a local-first, git-friendly storage strategy. `.roady` may be a link
to a folder elsewhere, and roady then keeps its files there. In a repository from
somebody else, look where it leads before you use roady in it.



- **`spec.yaml`**: The source of truth for features and requirements.

- **`spec.lock.json`**: The pinned state of the specification (hash-verified).

- **`plan.json`**: The logical task DAG and approval status.

- **`state.json`**: The current execution status and paths for each task.

- **`policy.yaml`**: Project-wide constraints (WIP limits, AI enablement).
- **`ai.yaml`**: Provider/model defaults for AI requests.

- **`events.jsonl`**: The immutable audit trail of all project changes.

- **`drift/`**: (Optional) Stored machine-readable drift reports for historical analysis.



---



## Observability



Roady provides high-resolution visibility into the planning lifecycle:



- **Structured Logs**: All operations emit events to the local audit trail.

- **Drift Events**: Discrepancies are identified as first-class signals with severity levels.
