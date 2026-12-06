Roady — Verified Intent-to-Delivery

**Product specification / engineering intent** | Draft v0.1 | 6 December 2026
**Owner:** Klarlabs Studio | **Decision:** validate the existing product before expanding its feature set.

## 1. Executive intent

Roady is the durable plan of record for humans and AI agents. It connects what people intend to accomplish, what work is authorized, what actually changed, and what evidence demonstrates completion. The initial customer is an AI-assisted software developer or small engineering team running long-lived work across sessions and tools. A secondary, separately validated audience is individuals coordinating personal work with an assistant.

Positioning: **Keep intent across sessions. Know what is next. Prove what is done.**

The product is not another general issue tracker, an agent runtime, a model wrapper, or a replacement for GitHub/Linear/Jira. Netrun can run agents; Roady holds their shared work contract. Vee can provide change assurance and Nox defensive security findings; Roady consumes appropriate evidence but does not replicate these products.

## 2. Jobs to be done

| Job | Desired outcome | Current friction |
|---|---|---|
| Resume after reset | Begin with the authorized next action without rebuilding prior context | Chat history and ephemeral to-dos |
| Preserve intent as implementation evolves | Detect inconsistency instead of quietly redefining the goal | Spec documents become stale |
| Coordinate parallel contributors | Work is assigned once, dependencies and state remain coherent | Duplicate effort, conflicts, stale claims |
| Demonstrate completion | Link requirement, change and verification; expose unknowns | Agent self-report and unverified checkboxes |
| Replan honestly | Amend scope and dependencies while preserving previous decisions | False completion or manual surgery on state |
| Manage small non-engineering obligations | Quickly capture, prioritize, complete, defer and wait | Engineering gates create disproportionate ceremony |

## 3. Competitive evidence

Documented capability assessment as of the research date, not a feature-by-feature runtime test. “Unverified” means no equivalent verified in reviewed material, not absence.

| Area | Roady | Beads | Backlog.md | Task Master | Spec Kit |
|---|---|---|---|---|---|
| Durable state | Repository files | Dolt issue graph | Markdown files | Task data | Specification artifacts |
| Dependency-ready work | Documented | Documented | Documented | Documented | Plan/task sequence |
| Spec-to-plan | Deterministic + optional agent generation | Not primary | Agent-produced task specs/plans | AI PRD parsing | Agentic SDD |
| Approval | Explicit plan gates | Not core | Review checkpoints | Not core | Review/checklist steps |
| Completion evidence | Requirement-level checks, commit links, manual confirmation | Equivalent unverified | Acceptance checklist, code review | Equivalent unverified | Agentic validation |
| Drift | Spec/plan/code drift and CI thresholds | Equivalent unverified | Partial/adjacent architecture mapping | Equivalent unverified | Cross-artifact analysis |
| Interfaces | CLI/MCP and MCP Apps | CLI/MCP ecosystem | CLI/MCP/web/terminal | CLI/MCP | Agent commands |
| Additional inference | Core does not require it | Core does not require it | Core does not require it | AI commands use configured providers/CLI | Agent-driven process |

Backlog.md is closest on human/agent planning and local task visibility. Beads is strongest on graph-based coordination and versioned database sync. Task Master is strong on automated decomposition. Spec Kit is strong on structured specification workflows. Roady's proposed wedge is **enforced, durable, evidence-backed execution**, not merely persistence or more tools.

Thirty open issues per competitor were sampled by descending comments (120 total). This intentionally surfaces high-discussion pain points, but is biased toward older/popular reports. These issues are reports/proposals, not independently reproduced defects or proof of Roady's superiority.

| Signal | Public evidence | Roady hypothesis |
|---|---|---|
| Durable evolving intent and history | [Spec Kit #4944](https://github.com/github/spec-kit/issues/4944), [#4164](https://github.com/github/spec-kit/issues/4164), [Beads #5898](https://github.com/gastownhall/beads/issues/5898) | Preserve spec revisions and their relation to executable work |
| Evidence-backed done | [Spec Kit #3752](https://github.com/github/spec-kit/issues/3752), [Backlog.md #914](https://github.com/MrLesk/Backlog.md/issues/914) | Make verification a distinct, inspectable state |
| Deterministic next task | [Task Master #1319](https://github.com/eyaltoledano/claude-task-master/issues/1319), [Beads #7037](https://github.com/gastownhall/beads/issues/7037) | Explain why work is ready, blocked or deferred |
| Reliable parallel work | [Backlog.md #937](https://github.com/MrLesk/Backlog.md/issues/937), [#1034](https://github.com/MrLesk/Backlog.md/issues/1034), [Task Master #11](https://github.com/eyaltoledano/claude-task-master/issues/11) | Verify atomic claims and explicit worktree/project isolation |
| Low overhead | [Task Master #865](https://github.com/eyaltoledano/claude-task-master/issues/865), [#1497](https://github.com/eyaltoledano/claude-task-master/issues/1497), [#1137](https://github.com/eyaltoledano/claude-task-master/issues/1137); [Beads #6605](https://github.com/gastownhall/beads/issues/6605) | Measure setup, response size and scaling |
| Consistent interfaces | [Spec Kit #4913](https://github.com/github/spec-kit/issues/4913), [Backlog.md #1035](https://github.com/MrLesk/Backlog.md/issues/1035) | CLI/MCP contract parity and compact structured results |

## 4. Scope and existing baseline

Retain Roady's existing spec, plan, state, requirement provenance, task claiming/leases, acceptance checks, explicit human approval, Git evidence, audit trail and drift detection. Public documentation establishes the intended behaviors, not universal release-level correctness. Inspect the actual current release and code before implementing; prefer tests, repair and docs over duplicating capabilities.

Roady's own issues confirm relevant dogfooding gaps: due dates [#151](https://github.com/klarlabs-studio/roady/issues/151), dependency deferral [#144](https://github.com/klarlabs-studio/roady/issues/144), bounded MCP approval [#149](https://github.com/klarlabs-studio/roady/issues/149), named-project routing [#154](https://github.com/klarlabs-studio/roady/issues/154). These were marked closed by the research date; verify the installed version and exercise the actual outcomes before declaring them validated.

Non-goals for first release of this strategy: hosted Cloud, universal project-management UI, organizational portfolio SaaS, replacing Beads' database architecture, custom LLM orchestration, speculative integrations, blanket automatic approval, and rewriting the current stores from scratch.

## 5. Domain design and invariants

Use existing bounded contexts and ports where viable. Conceptual entities below describe requirements, not mandated new types.

- **Intent:** stable requirement identifier, revision, source reference, success/acceptance condition, owner. Preserve links across changes; intentional change is recorded explicitly, not inferred from implementation alone.
- **Plan:** revision, approved scope, tasks and dependency edges. A plan is a derivation of intent, not a substitute for it. Material revision invalidates only the approvals affected according to explicit policy.
- **Execution:** task status, actor/session, claim/lease, blockers and deferral. Deterministic ready query never returns finished work or work with unsatisfied required dependencies.
- **Evidence:** requirement/task, evidence type, result, observed revision, provenance and timestamp. Checks can be automated or human confirmed; recorded evidence is not a universal proof of correctness.
- **Decision/audit:** actor, authority, transition, rationale, before/after reference. Auditable append history should distinguish a deliberate change from drift; hash chains detect alteration but do not independently prove author identity.

Invariants: no cross-project writes; no duplicate active claims within the supported coordination boundary; no verified status on a stale/failed mandatory check; no silently rewritten intent; no silent loss on conflict; mutation failure/uncertainty must be observable and repeatable safely. Document exactly where guarantees apply (single checkout, worktree, independent clone, multi-machine). Do not imply distributed atomicity from local filesystem locking.

## 6. Functional requirements and acceptance criteria

| ID | Priority | Requirement | Acceptance |
|---|---|---|---|
| R1 | P0 | Clean onboarding: one documented setup per supported agent, with example | Fresh user completes creation, next-task query and verification without undocumented prerequisites |
| R2 | P0 | Durable resume | After reset/restart, same approved intent, next action, blockers and evidence are recoverable; no dependency on chat transcript |
| R3 | P0 | Deterministic dependency scheduling | Fixture with independent tasks, blockers and deliberate deferral returns correct ready set and explanations; cycles rejected; replan preserves rationale |
| R4 | P0 | Honest verification | Passing requirement-linked check and applicable commit evidence enable verification; failed/missing evidence cannot pass when required; manual confirmation remains human-controlled |
| R5 | P0 | Drift and regression | Intent revision mismatch, unmapped requirements, stale plan and previously verified failing checks produce understandable findings; threshold policy maps to documented CI result |
| R6 | P0 | Project isolation | All scoped read/write operations affect only selected project; test root, subproject and standalone modes through CLI/MCP |
| R7 | P0 | Surface parity | Shared use cases, equivalent authorization and structured error behavior for CLI/MCP; document intentional restrictions; bounded pagination/filtering |
| R8 | P0 | Predictable concurrent claims | Within supported scope, simultaneous claims yield one winner; expiry/renewal and restart recovery preserve coherent state; report unsupported cross-clone semantics explicitly |
| R9 | P1 | Lightweight work mode | Capture with optional date, priority, notes; direct authorized completion, waiting, defer, reopen without engineering ceremony. No weakening of engineering mode |
| R10 | P1 | Portable, bounded handoff | Compact next-work brief carries stable IDs, requirement references and minimal context; large state queries paginate without losing discoverability |
| R11 | P1 | Evidence export and audit | Human-readable history and machine-readable export preserve claim vs evidence vs judgment; no secrets or private paths inadvertently exposed |
| R12 | P2 | Cross-project visibility | Read-only combined overview and selected project routing; actual shared execution coordination deferred until need demonstrated |

P0 means validation-critical, not necessarily missing. Before coding each requirement, classify existing implementation as proven, present/unverified, missing or intentionally out of scope. Keep one canonical business action across CLI/MCP; a human-facing dashboard or MCP App is an adapter, not a separate source of truth. See the Headless Product Design playbook.

## 7. UX journeys

**Engineering:** initialize a sample repository → capture a small requirement → generate/review plan → approve → agent reads next → implement ordinary feature → link commit and run acceptance → verify → reopen if later regression is detected. The human may revise intent, not be forced to pretend completion.

**Parallel work:** two agents in separate supported working contexts → query ready tasks → claim distinct tasks → one interruption/expiry → clean resume → reconcile evidence. Explicitly warn if a topology cannot guarantee synchronized claims.

**Personal:** create standalone lightweight workspace → capture a deadline and a waiting-for item → ask “what matters today?” → mark one completed with user confirmation → defer the other → retrieve next day. No required Git repository or spec-plan approval solely to tick off a small task. Verify whether existing implementation supports this; avoid claiming before dogfood.

## 8. Measurable validation

Run a reproducible comparison across Roady, Beads, Backlog.md, Task Master and Spec Kit with version-pinned tools, clean disposable projects, identical model versions/settings, and equivalent tasks. Compare documented native workflows; do not punish a tool for unused, non-core functionality. Use small benign feature work only. No production credentials or personal data. Record all failures, including setup failures; do not silently discard runs.

Fixtures:
1. First installation, discover correct commands and capture a task.
2. Multi-session feature with fixed acceptance criteria and three dependencies; reset context halfway.
3. A changed requirement after partial completion; distinguish intent changes from implementation differences.
4. An initially failing acceptance check followed by a valid fix; ensure no premature completion.
5. Two concurrent agents, interrupted claim and isolated projects/worktrees. Cross-machine conditions only where explicitly supported.
6. Large synthetic task list (1k and 10k tasks), filtered ready view and compact handoff.

Record versions, prompt, task fixtures, evidence/ground truth, time, interventions, response tokens and failures. Run at least three repeats per fixture per tool/agent where feasible; report sample sizes and limitations. Human reviewer scores workflow completion against predefined criteria rather than polished narrative. Publish reproducible observations only; distinguish comparative performance from documentation claims.

Provisional target gates (calibrate against baseline, do not market as achieved):
- ≥90% first-success completion within 5 minutes for fresh onboardings in supported environments.
- 100% correct ready-set selection in deterministic fixtures and zero silent cross-project mutations.
- Zero verified tasks with failing mandatory acceptance checks or missing required evidence.
- Zero duplicate successful claims within the documented supported coordination topology.
- ≥90% session-resume completion without re-prompting prior intent in controlled runs.
- P95 filtered ready query ≤1s on 1k local tasks; benchmark 10k before setting a public SLA.
- First-page structured result within a declared token/record budget; no huge unpaginated response.

External validation: invite five independent developers, with consent, for a two-week trial. Success threshold: at least four complete first workflow, at least three independently return after a session reset, and at least three describe a concrete time or rework benefit. These small-sample gates are learning thresholds, not product-market fit. Record friction and opt-in feedback; no hidden telemetry. Personal mode: dogfood with Felix's assistant before inviting nontechnical users.

## 9. Delivery sequence

| Milestone | Goal | Exit evidence |
|---|---|---|
| M0 — Current-state audit (2–3 days) | Map real release to R1–R12; confirm latest fixes | Evidence matrix, version, gaps, reproducible fixtures; no duplicate implementation |
| M1 — Trust and first success (week 1) | Fix only P0 gaps blocking onboarding, verification or isolation | Golden-path tests, example, parity contract and clear error handling |
| M2 — Comparison (week 2) | Demonstrate or falsify differentiation | Versioned comparison results, failures retained, honest public claims |
| M3 — External pilot (weeks 3–4) | Validate repeat use | Five independent trials; observed first success, return and reasons |
| M4 — Decide | Continue, narrow, pause or reposition | Decision record and next investment linked to evidence |

Keep Nox and TokenOps commercialization priorities intact. Roady is a bounded validation experiment; stop feature expansion until independent repeat use warrants it. Netrun integration is a dogfood opportunity, not a dependency of basic Roady adoption.

## 10. Distribution and product story

Update landing page around one direct outcome: **“Keep your AI agents aligned with the plan, and verify the work they say is done.”** Show a 90-second session-reset and acceptance demonstration, supported client quick-starts, and a fair comparison with named alternatives. Ensure public docs are indexable, consistent with the installed release and easy for agents to retrieve. Keep Core CLI local-first, no required new inference account. Avoid claiming perfect multi-machine coordination or calling verification proof of correctness.

Do not initiate paid ads or build hosted Cloud until usage signals exist. Measure first-workflow conversion, retained independent pilots, support friction, and GitHub traffic separately from actual adopters.

## 11. Risks and decision triggers

- Excessive control makes routine work slower. Keep lightweight mode distinct, and default scope proportionate.
- A check may verify the wrong thing. Require meaningful criteria and human review for material decisions; evidence does not replace judgment.
- Filesystem races and conflicts undermine trust. Test supported concurrent topologies and fail clearly outside them.
- Tool proliferation harms context efficiency. Prefer compact operations and filtered results; keep interface contracts discoverable.
- Competitors evolve quickly. Revisit the feature matrix only when it changes product decisions.
- External users may prefer existing trackers. Stop or narrow if onboarding succeeds but repeat use fails.

Decision owner: Felix Geelhaar. Review after M3 with evidence, alternative approaches, assumptions and a continue/pivot/stop decision. No automatic commitment to build a SaaS.

## Primary references

- [Roady repo](https://github.com/klarlabs-studio/roady) · [Acceptance checks](https://github.com/klarlabs-studio/roady/blob/main/docs/acceptance-checks.md) · [Spec-to-PR](https://github.com/klarlabs-studio/roady/blob/main/docs/spec-to-pr.md)
- [Beads](https://github.com/gastownhall/beads)
- [Backlog.md](https://github.com/MrLesk/Backlog.md)
- [Task Master](https://github.com/eyaltoledano/claude-task-master)
- [Spec Kit](https://github.com/github/spec-kit) · [Agentic SDD reference](https://github.com/github/spec-kit/blob/main/docs/reference/agentic-sdd.md)
- [Resend headless dashboard](https://resend.com/blog/headless-dashboard-initiative)
