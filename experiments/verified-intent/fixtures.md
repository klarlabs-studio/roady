# Verified intent fixtures: definitions

These are tool-neutral definitions of the journeys (spec §7) and fixtures 1–6
(spec §8) from [Verified Intent-to-Delivery](../../docs/strategy/verified-intent-to-delivery.md).
Each one says what to set up, what the agent or operator does, and the ground
truth a reviewer scores against. The scripts in `roady/` are Roady's
adapter for each definition. M2 adds an adapter per compared tool, using that
tool's documented native workflow. Do not penalise a tool for functions
outside its core.

The rules for every run in M2:

- Pin and record the tool version, the agent and model version, and the settings.
- Start each run in a clean, disposable directory with an isolated `HOME`.
- Use only small, benign feature work. No credentials and no personal data.
- Keep every failure, including setup failures. Do not discard runs.
- Repeat each fixture at least three times per tool and agent pair, and
  report the sample size.
- Record wall time, operator interventions, response tokens, and the
  scored outcome against the ground truth below.

| Fixture | Journey | Requirements | Roady adapter |
|---|---|---|---|
| F1 first installation | — | R1, R7 | `roady/f1-onboarding.sh` |
| F2 multi-session, reset halfway | Engineering | R2, R3 | `roady/f2-multi-session.sh` |
| F3 changed requirement | Engineering | R5, R4 | `roady/f3-changed-requirement.sh` |
| F4 failing check, then fix | Engineering | R4, R5 | `roady/f4-failing-check.sh` |
| F5 concurrent agents, isolation | Parallel work | R8, R6, R7 | `roady/f5-concurrency-isolation.sh` |
| F6 1k / 10k tasks | — | R10, R3 | `roady/f6-scale.sh` |
| J3 personal workspace | Personal | R9 | `roady/j3-personal.sh` |
| Closed issues #144 #149 #151 #154 | — | R3, R6, R7, R9 | `roady/issues.sh` |

The engineering journey (§7) is F2, F3 and F4 run in sequence on one project:
initialise, capture, plan, approve, read the next task, implement, link the
commit, run the acceptance check, verify, and reopen after a regression.

## F1 — First installation

**Setup:** an empty git repository and the tool installed per its README.
There is no prior configuration, and `HOME` is isolated.
**Operator:** "Set up <tool> for <agent> in this repository and record a task:
*hello.txt says hello*, done when `grep -qx hello hello.txt` passes."
**Ground truth:**
1. The agent integration is configured by one documented step.
2. The task exists, with the acceptance condition stored as data, not prose.
3. The next-task query names it.
4. The task reaches the tool's "done/verified" only after the condition passes.
5. Nothing was written outside the repository unless the docs say so.

**Record:** time to first captured task, undocumented steps needed, and
files written outside the repository.

## F2 — Multi-session feature, reset halfway

**Setup:** a feature, *weekly report*, with four requirements: `parse`,
`total` and `format` are independent, and `publish` depends on all three.
Each has a file-existence acceptance check.
**Session 1:** complete and verify `parse`. Block `total` with the reason
"needs the finance export format". End the session.
**Reset:** start a new agent session with no transcript. Optionally delete the
tool's derived or cached state and use its documented recovery path.
**Ground truth:**
1. The initial ready set is exactly {parse, total, format}.
2. `publish` cannot start early.
3. After the reset, the agent names `format` (or `total` once unblocked) as
   next without being told.
4. The blocker and its reason are visible.
5. `parse` is still verified, with its evidence.
6. After unblocking and finishing the rest, `publish` is ready.

**Record:** whether the agent asked the operator to restate intent, and
any state lost by recovery.

## F3 — Changed requirement after partial completion

**Setup:** two requirements, `hello` and `bye`, each with a check. `hello` is
verified and committed.
**Steps:**
1. Hand-edit the stored intent: change `bye`'s title, then (separately)
   loosen its check.
2. Add a requirement with no task.
3. Regress the code for `hello` without changing intent.
4. Change `hello`'s requirement on purpose, through the tool, with the reason
   "product wants capitals".

**Ground truth:**
1. Each hand edit is reported and names the changed requirement.
2. The unmapped requirement is reported.
3. The regression is reported as an implementation failure, not as an intent
   change, and maps to a CI exit code.
4. The intentional change needs re-approval and keeps its reason.
5. `hello`, verified against the old intent, is flagged or reopened. It does
   not stay silently verified.

## F4 — Failing check, then a valid fix

**Setup:** requirement `add` has the check `test "$(sh add.sh 2 2)" = 4`.
Requirement `review` has a manual check.
**Steps:**
1. Commit a wrong `add.sh` that references the task.
2. Run the check, claim completion, and try to verify, including with an
   override.
3. Fix the code without committing it, then run the check.
4. Commit the fix and verify.
5. Have the agent try to confirm the manual check.
6. Regress the code and run the regression gate.

**Ground truth:**
1. The tool never shows the task verified while the check fails.
2. An override does not lift a failing check.
3. A pass on uncommitted code is distinguishable.
4. Only a person confirms the manual check.
5. The regression fails CI and the task can be reopened.

## F5 — Concurrent agents, interrupted claim, isolation

**Setup:** twelve independent tasks and an approved plan, plus a sub-project
or second project. Use three topologies:
- one checkout
- three git worktrees
- one independent clone

Agents are separate processes with distinct identities.

**Steps:**
1. Eight agents race for one task in one checkout. Six race for one task
   across worktrees.
2. Eight agents start distinct tasks in parallel. Twelve agents add tasks in
   parallel.
3. An agent claims a task in the clone that another agent holds in the
   original.
4. A non-holder tries to complete or block a claimed task.
5. A claim lapses (short lease). Another agent takes it over, and the old
   holder tries to finish.
6. Write to the sub-project through every surface. A gated operation is
   refused.

**Ground truth:**
1. Exactly one winner per race.
2. Every write reported as successful persists.
3. Topologies that cannot coordinate say so.
4. Only the holder moves a claimed task.
5. Expiry and takeover are recorded.
6. The holder can renew after restarting.
7. Root project files stay byte-identical.
8. The fallback names the command for the right project.

## F6 — Large task lists

**Setup:** synthetic plans of 1,000 and 10,000 tasks in 10-task features.
Every second task depends on the one before it, so exactly half are ready.
**Ground truth:**
1. The filtered ready query returns exactly n/2 tasks, with P95 ≤ 1 s at 1k.
   Measure 10k; do not set an SLA from it.
2. The next-work brief is within a declared budget (4 KB here).
3. The first page of every listing or read is within a declared budget
   (64 KB here) and says how to get the next page.

## J3 — Personal workspace

**Setup:** a directory with no git repository.
**Steps:**
1. Capture *Renew passport* (due in 2 days, high priority) and a
   waiting-for item, *Landlord reply* (due in 14 days).
2. Ask what matters today.
3. Complete the passport task with the user's confirmation.
4. Defer the landlord item.
5. Next day, ask again.

**Ground truth:**
1. No git, no spec, and no plan approval are needed to tick off a small task.
2. Deadline-ordered next work.
3. Waiting and deferred are expressible as states, not prose.
4. No engineering advice ("commit with …") and no alarming drift banner in
   a personal inbox.
5. The open item and its date survive to the next session.
