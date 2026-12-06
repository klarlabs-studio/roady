# M0 evidence matrix: Roady 0.30.1 against Verified Intent-to-Delivery

M0 is the current-state audit in
[Verified Intent-to-Delivery](../strategy/verified-intent-to-delivery.md) §9.
It maps the release people actually install to requirements R1–R12 and to the
invariants in §5. Only the M1 proposal below is new work; the rest describes
what exists today.

## Version under test

| | |
|---|---|
| Binary | `/opt/homebrew/bin/roady` → Homebrew cask `roady` 0.30.1 (klarlabs-studio/homebrew-tap) |
| `roady --version` | `roady version 0.30.1` |
| SHA-256 | `1f097b942d229ac29b2f85cb7a1f837f3c536f6b7378be556857ca6587598a52` |
| Repository commit | `a1526750576b50c08abe13e7b64b93169c69c68b` (tag `v0.30.1`, "chore(release): v0.30.1 (#156)") |
| MCP `serverInfo` | `version: "dev"`, `buildInfo.commit: "unknown"`. The release binary does not stamp its MCP identity (gap G14). |
| Platform | macOS (Darwin 27.0.0), arm64, APFS. Bash, git and python3 from the system or Homebrew. |
| Date | 2026-12-06 |

## Method

- **Executed checks:** every behavioural claim below was run against the
  installed binary in a disposable workspace (`mktemp -d`, with `HOME`
  pointed inside it). MCP checks used a stdio client that accepts,
  declines, ignores or does not support the server's confirmation requests.
- **Re-runnable:** the checks are scripted in
  [`experiments/verified-intent/`](../../experiments/verified-intent/README.md).
  Their results are in [`m0-results.tsv`](m0-results.tsv): 131 expectations,
  101 pass and 30 fail.
- **What a FAIL means:** the fixtures assert what the spec asks for, so each
  `FAIL` is a gap, not a script error. The lost-write finding (G1)
  reproduced in 4 of 4 runs (12 successful adds kept 8, 9, 6 and 5).
- **Tests cited:** "Proven" also cites existing tests by file. The repository
  gates (`go vet`, `go test ./...`, `golangci-lint`) pass at this commit (see
  [Repository gates](#repository-gates)).
- **Not run:** no competitor tools, and no live agent session (a model
  discovering commands unaided). Those are M2.
- **Classification** follows §6: *proven*, *present/unverified*, *missing* or
  *intentionally out of scope*. The **Acceptance** column says whether the
  §6 acceptance criterion is met today. A capability can be proven and still
  fall short of its full acceptance criterion.

## Summary

| ID | Pri | Classification | Acceptance | Main gaps |
|---|---|---|---|---|
| R1 Clean onboarding | P0 | present/unverified | CLI path met; agent path unverified | G13 setup writes `~/.claude/commands`; G14 MCP reports `dev` |
| R2 Durable resume | P0 | present, partly proven | partly met | G2 rebuild drops evidence and block reasons; G10 missing state looks like "all pending" |
| R3 Dependency scheduling | P0 | proven | mostly met | G16 no "why not ready" explanation; no deferred state |
| R4 Honest verification | P0 | proven | met for the gate | G4 verified survives an intent change; G2 verified without evidence after rebuild |
| R5 Drift and regression | P0 | present, partly proven | partly met | G3 title edits invisible; findings do not name the requirement; G4 |
| R6 Project isolation | P0 | proven (#154) | met for data; fallback text wrong | G7 refused MCP decision names the wrong project's command |
| R7 Surface parity | P0 | present/unverified | partly met | G8 rejection is not `isError`; G9 unbounded `get`; G14; list defaults differ |
| R8 Concurrent claims | P0 | proven in one checkout and in worktrees | partly met | G1 lost plan writes; G5 non-holder transitions; G6 renew after restart; G11 silent clone; G12 worktree rebuild |
| R9 Lightweight mode | P1 | present/unverified | not met | approval ceremony, no waiting or defer state, git advice in non-git workspaces |
| R10 Bounded handoff | P1 | present, partly proven | partly met | G9 |
| R11 Evidence export | P1 | present/unverified | partly met | G15 check output stored verbatim in the committed mirror |
| R12 Cross-project view | P2 | missing (routing proven) | not met | no combined read-only overview |

Closed issues, exercised on 0.30.1 (`roady/issues.sh`):

| Issue | Outcome | Verdict |
|---|---|---|
| #144 deferral | Rewiring dependencies with `roady capture --reason` frees the gate, keeps the approval and records the reason in the task history; MCP accepts `reason`. | **Validated.** Two caveats: B shows as plain `pending` (no deferred marker), and the CHANGELOG says the reason goes to the "decision log", but `roady decide --list` does not show it. There is no dedicated Go test for `--reason`. |
| #149 bounded MCP approval | Client without elicitation: refused in 0.0 s. Client that never answers: refused at 15.0 s. Decline: refused. Accept: approved, with `approval.confirmed` audited. The plan is unchanged on every refusal. | **Validated.** The fallback text omits `-P` (G7). |
| #151 due dates | CLI set, update and clear; RFC3339 with a zone; naive and invalid dates refused; `--due overdue`, `--sort-due`; MCP `due_date`, idempotent re-capture; MCP refuses invalid dates with no write. | **Validated.** MCP reports the refusal with `isError: false` (G8). |
| #154 `--project` routing | `goal add`, `add`, `capture`, `plan approve`, `task start`, `decide` under `-P` / `ROADY_PROJECT`, and MCP `project=`, leave root files and shared state byte-identical; reads agree. | **Validated.** |

## Requirements in detail

### R1 Clean onboarding (P0): present/unverified

**Evidence (`f1-onboarding.sh`, 18/20 pass):**

- In a fresh git repository: `roady init` → `roady setup <agent>` succeeds for
  claude-code, codex, gemini, cursor, opencode, copilot and kiro → `roady
  doctor` passes.
- The golden path then passes end to end:
  `capture` (requirement with `check.run`) → `plan approve` → `next` names
  the task → `start` → marked commit → `git sync` → `verify`.
- MCP `roady_next` answers.

```
$ roady setup claude-code
  ✓ Created …/home/.claude/commands/roady-task.md        ← outside the project
  ✓ Created …/proj/.mcp.json with the roady MCP server
  ✓ Created …/proj/.claude/settings.json with roady's hooks …
```

**Tests:**
- `internal/infrastructure/cli/setup_claude_code_test.go` and the other `setup_*_test.go` files
- `test/e2e/e2e_test.go` (`TestHappyPath`, which needs `dist/roady`; CI builds it)

**Gaps:**
- **G13:** `roady setup claude-code` also writes three slash commands into
  `~/.claude/commands`. The help text lists that only under `global`.
- **G14:** MCP `serverInfo.version` is `dev`, so a client cannot tell which
  release it is talking to.
- **Not verified:** whether a fresh user or agent finishes without help. That
  needs the agent-driven F1 run in M2.

### R2 Durable resume (P0): present, partly proven

**Evidence (`f2-multi-session.sh`, 7/10 pass):**

- A new process with no transcript gets the identical brief, naming the
  next task, and says a decision is waiting.
- With `.git/roady/` deleted, the checkout mirror restores every status.
- `state rebuild` restores every status from `events.jsonl`. It does not
  restore what the statuses rest on:

```
before rebuild: task-greet-file keys [checks completed_at evidence owner path started_at status]  checks=4 evidence=2
after rebuild:  task-greet-file keys [elapsed_minutes owner path status]                         checks=0 evidence=None
$ roady audit trail task-greet-file
- Task is marked verified but carries no evidence (no commit, link, or external reference).
```

The block reason ("Needs a decision") is also dropped, and
`roady task list` with no state file shows every task as `pending` without
a warning.

**Tests:**
- `pkg/application/state_rebuild_test.go` (statuses, ordering, idempotence,
  divergence, acceptance; none for evidence, checks or blocks)
- `pkg/storage/shared_state_test.go`
- `pkg/application/claims_test.go` (`TestBriefRenewsTheClaim`)

**Gaps:**
- **G2:** rebuild projects statuses only.
- **G10:** missing state is silent.

RFC 0002 says "Deleting `.git/roady/` loses nothing that the event log cannot
rebuild". That holds for statuses only.

### R3 Deterministic dependency scheduling (P0): proven

**Evidence:**
- **Ready set (`f2`, `f6`, manual runs):**
  - With independent tasks and a 3-dependency gate, the ready set is exactly
    the independent tasks.
  - At 1k and 10k tasks it returns exactly n/2.
  - A dependent task refuses to start:
    `cannot start task 'task-c': it depends on 'task-b', which is not yet completed`.
- **Cycles:** rejected, all or nothing:
  `✗ plan: cycle detected involving task: task-b`.
  The self-loop case is also rejected.
- **Deferral (#144):** keeps the reason:
  `edited: depends on [task-a] → [task-d] (B moves to milestone 2, after D)`.
- **Blocked tasks:** a blocked task leaves the ready set and is listed under
  "Needs a decision".

**Tests:**
- `pkg/domain/planning/dag_test.go`, `dependency_ref_test.go`, `reconciler_test.go`
- `pkg/application/capture_service_test.go`, `plan_service_test.go`
- `evals/runner_test.go` (golden plans)

**Gaps:**
- **G16:** nothing explains why a task is *not* ready. `task ready` lists only
  ready tasks, and `task list --json` gives `IsUnlocked` without a reason.
- No first-class deferred state: a deferred task looks like any pending task.

### R4 Honest verification (P0): proven for the verification gate

**Evidence (`f4-failing-check.sh`, 12/12 pass; MCP `r7` probe):**

- A failing check exits non-zero and is recorded. `verify` refuses, and
  `--override` does not lift a failing check.
- A pass on uncommitted code is recorded with `dirty`.
- After the committed fix, `verify` passes.
- `verify_requires_evidence` (on by default in `init`) refuses a missing
  commit before running the check:

```
Error: … cannot verify task-greet-file: policy verify_requires_evidence is on and the task has no linked commit …
```

- MCP cannot confirm a manual check (`has a manual check that a person must
  confirm`) and ignores an `override` argument. A person confirms with
  `task check --confirm`.
- `drift detect --checks --fail-on high` exits 1 on a regression, and
  `task reopen` works.

**Tests:**
- `pkg/application/check_service_test.go`, `regressions_test.go`, `git_service_test.go`
- `internal/infrastructure/mcp/server_test.go`
- `internal/infrastructure/cli/agent_loop_cli_test.go`

**Gaps (all inherit from R2 and R5):**
- **G4:** a verified task stays verified after its requirement is changed on
  purpose. Evidence does not record which intent revision it proved.
- **G2:** rebuild can produce a verified task with no evidence.
- `status` counts `done (awaiting verification)` as "finished" in its progress
  percentage.
- Manual confirmation is "human-controlled" only as far as the shell is.
  Roady does not authenticate people, as documented in
  `docs/acceptance-checks.md`.

### R5 Drift and regression (P0): present, partly proven

**Evidence (`f3-changed-requirement.sh`, 5/8 pass):**

| Change | Result |
|---|---|
| Hand-loosened check | `[medium] (spec/MISMATCH)`, exit 1 |
| Requirement with no task | `[high] (plan/MISSING) Requirement 'wave' …` |
| Code regression | `REGRESSION` only, not intent drift |
| Intentional change via `capture --reason` | Plan returns to `pending (intent changed (requirement:hello) …)`, reason in the task history |

`--fail-on` maps to the exit code: `low` → 1, `high` → 1, `critical` → 0 for a
high regression.

```
## title-only hand edit of spec.yaml
No drift detected. Project is in a healthy state.
```

**Cause:** `ProductSpec.Hash` (`pkg/domain/spec/spec.go:104`) hashes the spec
ID, version and title, feature IDs and descriptions, requirement IDs and
descriptions, and checks. It does not hash feature or requirement titles,
priority or `depends_on`, and it concatenates fields without separators. A
requirement captured with only a title (the common case) can be rewritten by
hand with no finding.

**Tests:**
- `evals/drift_runner_test.go`
- `pkg/application/regressions_test.go`
- `pkg/application/capture_service_test.go` (re-approval naming the requirement)

**Gaps:**
- **G3:** title edits are invisible. The `spec/MISMATCH` finding says "The
  Specification has changed" without naming what changed (`component_id` is
  empty).
- **G4:** a verified task is not flagged after an intent change.

### R6 Project isolation (P0): proven

**Evidence (`f5` and `issues.sh` #154):**

- These writes leave the root's `.roady/*` and `.git/roady/.roady/state.json`
  byte-identical, with the writes landing in the sub-project:
  - root plus sub-project through `-P sub` (goal add, add, capture, approve,
    decide)
  - `ROADY_PROJECT=sub` (task start)
  - MCP `project: "sub"` (capture, goal add, task start)
- A standalone project in a sibling directory touches nothing.
- Each sub-project has its own audit log and its own shared state
  (`.git/roady/.roady/projects/<name>/`).

**Tests:**
- `internal/infrastructure/cli/project_routing_test.go`
  (`TestProjectFlagScopesEveryWrite`, `TestProjectFlagReadsAgreeWithWrites`,
  `TestCLIBuildsWorkspacesForTheSelectedProject`)
- `pkg/storage/filesystem_subproject_test.go`

**Gap G7:** a gated MCP call on a sub-project that the client cannot confirm
returns `Run \`roady plan approve\` yourself`. Run as written, that command
acts on the root project. The confirmation prompt ("Approve the current
plan…") does not name the project either.

### R7 Surface parity (P0): present/unverified

**Evidence:**

- One table maps CLI nouns to MCP tools (`mcp/nouns.go`), and every CLI
  command has an action.
- Decisions go through MCP elicitation (#149 above).
- MCP `task list` paginates with `total/offset/limit/has_more` and a hint.
- Unknown actions return the valid list.

```
roady_task frobnicate → ERR roady_task has no action "frobnicate"; use one of: accept, block, check, …
roady_capture {due_date:"tomorrow"} → is_error=false {"rejected":[…],"applied":false}   (CLI exits 1)
roady_task {action:"list"} → status "ready" (CLI `task list` defaults to "all")
```

**Tests:**
- `internal/infrastructure/cli/mcp_parity_test.go` (`TestEveryCLICommandHasAnMCPTool`)
- `internal/infrastructure/mcp/nouns_test.go` (`TestGatedActionsNeedTheUser`)
- `test/e2e/mcp_elicitation_e2e_test.go`
- `test/mcp_validate.py`

**Gaps:**
- **G8:** errors are prose without a machine-readable code, and a rejected
  capture is not `isError`.
- **G9:** `roady_plan get`, `roady_spec get` and `roady_state get` are
  unbounded: 183 KB, 131 KB and 64 KB at 1k tasks, and 1.87 MB, 1.33 MB and
  0.65 MB at 10k.
- **G14:** `serverInfo.version` is `dev`.
- The default `list` status differs between CLI and MCP.
- `roady task <unknown>` prints help and exits 0.

### R8 Predictable concurrent claims (P0): proven in one checkout and in worktrees

**Evidence (`f5-concurrency-isolation.sh`, 11/19 pass):**

| Scenario | Result |
|---|---|
| 8 racers on one task, one checkout | exactly 1 winner, 7 × `claimed by racerN until …` |
| 6 racers across main + 2 worktrees | exactly 1 winner |
| 8 distinct starts in parallel across worktrees | all 10 in progress (no lost state update) |
| **12 parallel `roady add`, all exit 0** | **8, 9, 6, 5 tasks kept in 4 runs (G1)** |
| Claim in an independent clone while held in origin | succeeds silently (G11) |
| Non-holder `complete` / `block` of a claimed task | allowed (G5) |
| Live claim taken by another agent | refused |
| Lease expiry (3 s), then another agent starts it | taken over, `claim by alpha expired; back to pending` in history |
| Expired holder completes the task it lost | allowed (G5) |
| Holder renews in its own session | ok |
| Holder renews after a restart (new session) | `task … is claimed by alpha, not alpha` (G6) |
| `state rebuild --dry-run` in a worktree | would release 7 claims held in other worktrees (G12) |

**Cause of G1:** `writePlan` and the spec writer use plain `os.WriteFile`
(`pkg/storage/filesystem_plan.go:44`, `filesystem.go:168`). There is no lock,
no version check and no atomic rename; only `state.json` has those
(`filesystem_state.go`, `lockfile.go`). The audit log records all 12
`plan.capture` events, so plan and log disagree with no signal.

**Tests:**
- `pkg/application/claims_test.go` (`TestTwoAgentsNeverDoubleClaim`,
  `TestExpiredClaimIsTakenOver`, `TestStaleStateLockIsBroken`,
  `TestWorktreesShareClaimsAndCompletions`)
- `pkg/storage/filesystem_state_test.go`
- `pkg/storage/shared_state_test.go`

No test covers concurrent plan or spec writes.

### R9 Lightweight work mode (P1): present/unverified

**Evidence (`j3-personal.sh`, 10/15 pass):**

**Works:**
- `init` in a non-git directory
- due dates and priority, `next --sort-due`
- refusal of invalid or naive dates
- next-day retrieval

**Does not work:**
- Starting a task needs `roady plan approve`.
- There is no `waiting` status and no `defer` verb.
- `verify` needs a check or commit evidence (`init` turns
  `verify_requires_evidence` on even for `--template minimal`), so a personal
  task ends at `done`.
- The brief tells a non-git workspace to "commit with [roady:…] … then
  `roady git sync`".
- `status` prints `DRIFT DETECTED: 2 issues` for info-only "unplanned work"
  notes, while `drift detect` says "not failing".

**Tests:** `test/e2e/task_due_e2e_test.go` (CLI and MCP due dates).

### R10 Portable, bounded handoff (P1): present, partly proven

**Evidence (`f6-scale.sh`, 12/18 pass):**

| | 1k tasks | 10k tasks |
|---|---|---|
| capture | 46–109 ms | 0.44–1.08 s |
| filtered ready (`task list --status ready --limit 20`), 5 runs | 13–45 ms | 33–96 ms |
| `next --json` | 721 B | 723 B |
| MCP `task list` first page | 5.9 KB | 5.9 KB |
| CLI `task ready` (no limit flag) | 35 KB | 359 KB |
| MCP `plan get` / `spec get` / `state get` | 183 / 131 / 64 KB | 1.87 / 1.33 / 0.65 MB |

The 1k P95 target (≤ 1 s) is met with a wide margin. At 10k, one capture
writes a single 4.4 MB line to `events.jsonl`.

**Gap:** G9 (and CLI `task ready` has no `--limit`).

### R11 Evidence export and audit (P1): present/unverified

**Evidence:**

- `roady audit verify` reports an intact chain after concurrent appends.
  Concurrent appends fork the chain (2 forks in 37 events), and the verifier
  accepts that by design: the chain is a DAG so that git union merges verify.
- `roady audit trail <task>` (markdown or JSON) separates actions, check
  results and findings, and flags "verified but carries no evidence".
- The committed `.roady` files contained no absolute paths.

```
$ PROBE_TOKEN=ghp_FAKEsecretValue987 roady task check task-x   # check: env | grep PROBE_TOKEN
.roady/state.json: 1 occurrence   .roady/events.jsonl: 0
```

**Tests:**
- `pkg/domain/chain_test.go`
- `pkg/storage/event_store_test.go`
- `pkg/infrastructure/report/trail_test.go`

**Gaps:**
- **G15:** the output tail of a check is stored unredacted in `state.json`,
  whose checkout mirror is committed.
- Actor identity is unauthenticated (`ROADY_USER`, git config). The hash
  chain detects alteration, not authorship, and does not detect truncation
  without `--baseline`, which the tool says.

### R12 Cross-project visibility (P2): missing

**Works:** selected-project routing (R6).

**Missing:** a combined read-only overview. No command lists
`.roady/projects/*` with their status, and `roady status` at a root without a
plan says only "Spec exists but no plan has been generated". That empty-state
hint also suggests `--ai` and an "AI provider", which contradicts "Roady runs
no inference".

## Invariants (§5) and where they hold

| Invariant | One checkout | Git worktrees (same repository, same machine) | Independent clone (same machine) | Multiple machines |
|---|---|---|---|---|
| No cross-project writes | **Holds** (proven by CLI `-P`, `ROADY_PROJECT` and MCP `project=`). | **Holds:** shared state is keyed by project directory. | Holds trivially: separate files. | Holds trivially. |
| No duplicate active claims | **Holds** for `start`: `O_EXCL` lock file plus version check (`lockfile.go`, `filesystem_state.go`). **Not enforced** for `complete`/`block` by a non-holder (G5). | **Holds** for `start`: state lives in `<git-common-dir>/roady/` (RFC 0002). Same G5 caveat. | **Does not hold**, and roady does not say so (G11). | **Does not hold**: no shared state; `events.jsonl` merges by union after the fact. |
| No verified status on a stale or failed mandatory check | **Holds at verify time:** `verify` re-runs the check against the working tree. Not re-checked later unless `drift detect --checks` runs. Broken by intent change (G4) and rebuild (G2). | Same. | Same (checks run locally). | Same, after merge; a merged `state.json` conflict resolved with `rebuild` loses evidence (G2). |
| No silently rewritten intent | Changes through roady are recorded (`plan.capture` with from → to and reason) and re-approved. Hand edits are caught for IDs, descriptions and checks, **not titles, priority or dependencies** (G3). | Same (spec lives in the checkout and differs per branch until merged). | Same. | Same. |
| No silent loss on conflict | `state.json`: conflict detected, retried 5 times, then an error. **`plan.json` / `spec.yaml`: last writer wins, silently (G1).** `events.jsonl`: concurrent appends kept. | Same; plan and spec are per-checkout files. | Separate files: git conflict at merge, not silent. | Git conflict at merge. `state.json` conflicts are meant for `rebuild`, which loses evidence (G2). |
| Mutation failure observable and safely repeatable | Capture is validated all or nothing and is idempotent (re-sending writes nothing); state writes are atomic (temp + rename). Plan and spec writes are not atomic: a crash mid-write can truncate them. MCP reports a rejected capture as success (G8). | Same. | Same. | Same. |

**Limits of the locking:**
- It is advisory file locking on a local filesystem. Network filesystems were
  not tested.
- A lock older than 30 s is broken as stale (`lockStale`). Under load, a
  holder that takes longer than 30 s can lose its lock. The stale-break is
  also check-then-remove, so two waiters can both break it. Both points come
  from code inspection and were not reproduced.
- Nothing here gives atomicity across clones or machines, and the docs should
  not imply it.

## Gaps

| Id | Gap | Requirement | Severity |
|---|---|---|---|
| G1 | Concurrent plan/spec writes silently lose updates (plan.json kept 5–9 of 12). | R8, §5 no silent loss | P0 |
| G2 | `state rebuild` drops check history, evidence and block reasons, so a task can end up verified without evidence. | R2, R4 | P0 |
| G3 | Spec hash omits titles, priority and `depends_on`; intent-drift findings do not name what changed. | R5 | P0 |
| G4 | A verified task stays verified after its requirement changes on purpose. | R4, R5 | P0 |
| G5 | Non-holders, and expired holders, can complete or block a claimed task. | R8 | P0 |
| G6 | The holder cannot renew after a restart without the same `ROADY_SESSION_ID`, and the error reads `claimed by alpha, not alpha`. | R8 | P0 |
| G7 | Refused gated MCP calls name the root-project command for a sub-project; the prompt does not name the project. | R6, R7 | P0 |
| G8 | MCP errors carry no code; a rejected capture returns `isError: false`. | R7 | P0 |
| G9 | MCP `plan`/`spec`/`state get` and CLI `task ready` are unbounded (up to 1.9 MB). | R7 (P0 bounded results), R10 | P0 for MCP `get` |
| G10 | Missing state file is shown as "everything pending". | R2 | P0 |
| G11 | A claim in an uncoordinated topology (independent clone) succeeds without a warning. | R8 | P0 |
| G12 | `state rebuild` in a worktree would release claims held by other worktrees (only a dry run shows it). | R8, R2 | P1 (shown in dry run) |
| G13 | `setup claude-code` writes to `~/.claude/commands` without saying so in its help. | R1 | P1 |
| G14 | MCP `serverInfo.version` is `dev` in the release. | R1, R7 | P1 |
| G15 | Check output stored unredacted in the committed state mirror. | R11 | P1 |
| G16 | No explanation of why a task is not ready; no deferred marker. | R3 | P1 |
| — | Lightweight mode: approval needed, no waiting or defer state, git advice, drift banner. | R9 | P1 (not M1) |
| — | No combined cross-project overview. | R12 | P2 (not M1) |
| — | Docs: 0.30.1 CHANGELOG has two `### Fixed` blocks; #144 entry says "decision log"; the empty-state hint mentions `--ai`; `task start --help` shows `--evidence` and no `<task-id>`. | — | nit |

## Proposed M1: P0 fixes only

These are ordered by how directly each one undermines trust in "verified" or
in isolation. Each has a fixture expectation that turns from `FAIL` to `PASS`
and should get a Go regression test next to the fix. No new feature surface
is proposed.

1. **G1: no silent loss on plan/spec writes.** Give plan and spec writes the
   state store's discipline: lock, version check and atomic rename. Return a
   conflict that `capture` retries or reports. *Fixture:* `f5
   no-lost-plan-writes`.
2. **G2 + G10: rebuild is a faithful projection.** Replay `task.check`,
   evidence links, blocks and acceptances. Refuse or warn when no state file
   exists instead of showing "all pending". *Fixtures:* `f2 rebuild-evidence`,
   `rebuild-block-reason`, `missing-state-is-visible`.
3. **G3: every intent field is in the spec hash.** Hash titles, priority and
   dependencies with field separators, under a new versioned hash so existing
   locks migrate explicitly. Name the changed requirement in `spec/MISMATCH`.
   *Fixtures:* `f3 hand-edit-title`, `drift-names-requirement`.
4. **G4: verification is tied to the intent it proved.** When a verified
   task's requirement changes, report it (for example
   `STALE_VERIFICATION`) or reopen it, per policy. *Fixture:* `f3
   verified-against-old-intent`.
5. **G5 + G6: claims mean ownership.** Refuse `complete`, `block` and `stop`
   by anyone other than the live holder, with an explicit, audited override
   for a person. Let a holder renew or recover across sessions by a defined
   rule (decision D1), and fix the error text. *Fixtures:* `f5
   non-holder-complete`, `non-holder-block`, `stale-holder-complete`,
   `renew-after-restart`.
6. **G11: say where coordination ends.** When state is not shared (no git
   common dir, a clone, `shared_state: false`), the start result and the
   brief say claims are visible only in this checkout. Document the topology
   table above in `docs/`. *Fixture:* `f5 clone-warns`.
7. **G7 + G8: the MCP contract says what happened and where.** Fallback
   commands carry `-P <project>`, and prompts name the project. A rejected
   capture sets `isError`. Errors get a stable code field. *Fixtures:* `f5
   gated-fallback-names-project`, `issues mcp-rejection-is-error`.
8. **G9 (MCP part): bounded first results.** `roady_plan`, `roady_spec` and
   `roady_state` `get` page or summarise above a budget, with a continuation
   hint, as `roady_task list` already does. *Fixtures:* `f6 mcp-*-bounded`.

Left for after M1: G12–G16, R9 and R12. Most are small; G13 and G14 are
one-line fixes that could ride along if the owner wants R1 tidy before M2.

## Decisions for the owner

- **D1 Claim identity.** Is a claim held by a *name* (any session of
  `alpha`), or by a *session*? Today the session must match when both sides
  know it, so a restarted agent cannot renew. The session check exists so
  agents that share the default name `ai-agent` stay apart. The fix in M1.5
  depends on this choice.
- **D2 Spec-hash migration.** Adding fields to the hash changes every
  project's hash. Choose between:
  - a versioned hash that re-locks silently on first run, or
  - a one-time "re-lock to adopt the stricter hash" step that shows drift
    until accepted.
- **D3 Unsupported topologies.** For independent clones and other machines,
  should claims **warn** or be **refused**? Warning keeps solo multi-machine
  use working; refusing is stricter.
- **D4 Non-holder transitions.** Should a person be able to complete or block
  someone else's claimed task with `--override` (audited), or only after the
  claim lapses or is released?
- **D5 Scope of R7 boundedness in M1.** This proposal treats unbounded MCP
  `get` as P0, because R7 lists bounded pagination. If it should wait with
  R10 (P1), drop item 8.
- **D6 Roady's own plan.** M0 did not touch the repository's `.roady/`. Should
  the M1 items be captured into it (with `roady capture`), or tracked as
  GitHub issues?

## Repository gates

Run once at the end of M0, on this branch at the v0.30.1 code. Only
documentation and fixture scripts changed; no Go code changed.

| Gate | Result |
|---|---|
| `go vet ./...` | clean |
| `go build -o dist/roady ./cmd/roady && go test ./...` | all packages ok. `test/e2e` ran rather than skipped, including `TestMCPApproveTimesOutWhenClientDoesNotAnswer` (15.1 s) and `TestTaskDueDatesCLI` / `TestTaskDueDatesMCP`. |
| `golangci-lint run ./...` (v2.15.0) | 0 issues |
| `shellcheck -S warning` on the fixture scripts | clean |

`test/e2e` skips locally unless `dist/roady` exists. CI builds it first
(`.github/workflows/ci.yml`), so a plain local `go test ./...` reports `ok`
without exercising the e2e suite.

## M1 results

M1 fixed the P0 gaps G1, G2, G10, G3, G4, G5, G6 and G11, and the two lock
weaknesses, on branch `fix/m1-trust`. For each gap, a fixture expectation
went from FAIL to PASS, and a Go regression test sits next to the fix.
Results from re-running every fixture against a build of the branch
(`SIZES=1000`) are in [`m1-results.tsv`](m1-results.tsv): 109 pass and 13
fail. No expectation went from PASS to FAIL.

| Gap | Fixture (M0 → M1) | Regression tests | Decision |
|---|---|---|---|
| G1 lost plan/spec writes | `f5 no-lost-plan-writes`: FAIL (kept 5–9 of 12) → PASS (12 of 12, 3 of 3 runs) | `TestConcurrentCapturesAreAllKept`, `TestSavePlan_ConflictDetected`, `TestPlanAndSpecWritesAreAtomic` | [ADR 0001](../adr/0001-file-locking.md) |
| Lock older than 30 s broken | not a fixture | `TestLockOfALiveHolderIsNeverBroken` (failed before the fix) | ADR 0001 |
| Two waiters break one stale lock | not a fixture | `TestLeftoverLockAdmitsOneHolderAtATime` (reproduced 2 holders at once before the fix) | ADR 0001 |
| G2 rebuild drops evidence and blocks | `f2 rebuild-evidence`, `rebuild-block-reason`: FAIL → PASS | `TestRebuildKeepsWhatStatusesRestOn`, `TestRebuildUnblockClearsTheReason` | — |
| G10 missing state looks all-pending | `f2 missing-state-is-visible`: FAIL → PASS | `TestMissingStateWithHistoryIsReported`, `TestMissingStateWithoutHistoryIsEmpty` | Fail closed: reads and writes name `roady state rebuild` |
| G3 incomplete spec hash, unnamed finding | `f3 hand-edit-title`, `drift-names-requirement`: FAIL → PASS | `TestHashV2*`, `TestDiffNamesTheChangedRequirement`, `TestIntentDriftNamesTheRequirement`, `TestTitleEditIsIntentDriftAndMarkedAsNewlyVisible` | D2: explicit migration, [ADR 0002](../adr/0002-spec-hash-v2.md) |
| G4 verified against old intent | `f3 verified-against-old-intent`: FAIL → PASS | `TestVerifiedAgainstOldIntentIsReported`, `TestVerifyRecordsTheIntentItProved` | Report `STALE_VERIFICATION`; no automatic reopen |
| G5 non-holder transitions | `f5 non-holder-complete`, `non-holder-block`, `stale-holder-complete`: FAIL → PASS | `TestOnlyTheHolderMovesAClaimedTask`, `TestExpiredHolderCannotCompleteTheTaskItLost`, `TestLapsedClaimMustBeReclaimed`, `TestPersonOverridesAClaimWithAReason` | D4: CLI `--override "<reason>"`, audited; none over MCP |
| G6 renew after restart | `f5 renew-after-restart`: FAIL → PASS | `TestHolderRenewsAfterRestart`, `TestCLIHolderRenewsAcrossInvocations`, `TestAnonymousAgentsAreToldApartBySession`, `TestRenewClaimOverMCP` | D1: identity-held lease, [ADR 0003](../adr/0003-claim-ownership.md) |
| G11 silent uncoordinated claim | `f5 clone-warns`: FAIL → PASS | `TestCoordinationScope`, `TestClaimsSayWhereCoordinationEnds` | D3: warn, [coordination.md](../coordination.md) |

`f1 mcp-server-version` also reads PASS. That comes from running a local
build instead of the release binary; G14 is unchanged.

Still failing, and outside M1: G7 (`gated-fallback-names-project`), G8
(`mcp-rejection-is-error`), G9 (`mcp-*-bounded`), G12
(`worktree-rebuild-scope`), G13 (`setup-stays-in-project`), R9 (lightweight
mode, five checks), and the #144 caveats (`deferred-visible`,
`decision-log`).
