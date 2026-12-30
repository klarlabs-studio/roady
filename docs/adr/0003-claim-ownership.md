# ADR 0003: Claim ownership and renewal across sessions

- Status: accepted (2026-12-06)
- Gaps: G5 and G6 in [the M0 evidence matrix](../validation/m0-evidence-matrix.md);
  owner decisions D1 (delegated) and D4 (audited human override)

## Context

Starting a task takes a lease: a holder, a session and an expiry. M0 found
two gaps:

- **G5: a claim did not mean ownership.** Any non-holder could complete or
  block a claimed task, and so could a holder whose expired claim had been
  taken over.
- **G6: a holder could not renew after a restart.** Ownership required the
  session to match whenever both sides knew it, so a restarted agent was
  refused with `claimed by alpha, not alpha`. The plain CLI was worse. Every
  invocation without `ROADY_SESSION_ID` mints its own session, so
  `roady task start` followed by `roady task renew` failed for every user.

The session check existed for one case: agents that gave no name all share
the MCP default `ai-agent`, and the session was all that told them apart.

## How others do it

Repositories read at `main` on 2026-12-06: beads `f1bb12c`, Backlog.md
`c9d5848`, Task Master `c0c98d3`.

| | Claim identity | Expiry / renewal | Non-holder close | After restart |
|---|---|---|---|---|
| **Beads** | A name string: `--actor` > `BEADS_ACTOR` > git `user.name` > `$USER`. "Beads has no agent registry — assignees are plain strings" ([coordination.md](https://github.com/steveyegge/beads/blob/main/docs/multi-agent/coordination.md), [configuration.md](https://github.com/steveyegge/beads/blob/main/docs/reference/configuration.md)) | Lease, default 5 min; `bd heartbeat` renews, "only the current owner may heartbeat"; `bd reclaim` reaps ([lease.go](https://github.com/steveyegge/beads/blob/main/internal/storage/issueops/lease.go), [heartbeat.md](https://github.com/steveyegge/beads/blob/main/docs/cli-reference/heartbeat.md)) | Refused (`CloseNotAssigneeError`) unless `--force` ([issue.go](https://github.com/steveyegge/beads/blob/main/internal/validation/issue.go)) | The same name re-claims idempotently ([coordination.md](https://github.com/steveyegge/beads/blob/main/docs/multi-agent/coordination.md)) |
| **Backlog.md** | Free-text assignee by convention (`-s "In Progress" -a @{myself}`, [agent-guidelines.md](https://github.com/MrLesk/Backlog.md/blob/main/src/guidelines/agent-guidelines.md)) | None; a per-edit file lock only ([operations.ts](https://github.com/MrLesk/Backlog.md/blob/main/src/file-system/operations.ts)) | Not prevented | Not documented |
| **Task Master** | Optional `assignee`; no claim command ([types](https://github.com/eyaltoledano/claude-task-master/blob/main/packages/tm-core/src/common/types/index.ts)) | None; `proper-lockfile` around `tasks.json` writes only | Not prevented; `next` can return in-progress work ([task-structure.md](https://github.com/eyaltoledano/claude-task-master/blob/main/docs/task-structure.md)) | Not documented |

General practice:

- **Kubernetes Lease** (`coordination.k8s.io`): `holderIdentity`,
  `leaseDurationSeconds` and `renewTime`. A candidate whose identity equals
  the recorded holder takes the lease back at once; any other identity
  waits for expiry (`tryAcquireOrRenew` in client-go `leaderelection`).
  Identity, not process, is what holds it.
  <https://kubernetes.io/docs/concepts/architecture/leases/>
- **Fencing** (Kleppmann, "How to do distributed locking", 2016): the
  storage must reject a write from a holder whose lock has passed to someone
  else. A monotonic token is how storage that cannot check the holder
  itself does this.
  <https://martin.kleppmann.com/2016/02/08/how-to-do-distributed-locking.html>
- **Leases** (Gray & Cheriton, SOSP 1989): a time-bounded grant means a
  crashed holder blocks others for at most one term.
  <https://dl.acm.org/doi/10.1145/74850.74870>

## Decision

1. **A claim is held by an identity.** The identity is the actor name:
   `ROADY_USER`, the agent of an agent session, git `user.name`, `$USER` on
   the CLI, or `actor`, else `ROADY_USER`, on MCP. A
   session is a process of that identity, not the identity itself. The same
   name in a new session is the same holder: it renews, completes, blocks
   and stops. This is what Kubernetes and beads do.
2. **Sessions bind only when declared.** A lease records a session only when
   the caller declared one (`ROADY_SESSION_ID`, or MCP `session_id`). A
   session minted for one CLI invocation names a process that is about to
   exit. A holder renewing from a new declared session moves the lease to it
   and logs `task.claim_renewed` with `from_session` and `to_session`. The
   brief's heartbeat does the same.
3. **The anonymous identity is qualified by its session.** An MCP agent that
   gives no `actor` is `ai-agent`, shared by every such agent. For that
   identity alone the session must match, so two anonymous agents never move
   each other's claims. An anonymous agent cannot recover its claim after a
   restart, because nothing stable identifies it. The refusal says so and
   tells it to pass `actor` (or set `ROADY_USER`).
4. **Only the live holder moves a claimed task.** `complete`, `block` and
   `stop` of an in-progress task under a lease require the caller to hold
   the unexpired lease. Otherwise roady refuses and names the holder and the
   way out:
   - `NotHolderError` for another holder;
   - for a claim that expired and was not taken over: "start it to take it
     over first";
   - `ClaimLapsedError` for the caller's own lapsed claim: run `roady task
     start` to reclaim it.

   The check runs inside the coordinator, on the state it is about to save,
   under the state lock and version check. It cannot be raced.
5. **Fencing is done by the store, not by a token.** Kleppmann's fencing
   token exists because the protected storage cannot check the holder
   itself. Here the storage is `state.json`: every transition re-reads the
   lease and compares the holder under an exclusive lock and a versioned
   compare-and-swap ([ADR 0001](0001-file-locking.md)). A holder whose claim
   passed to someone else is rejected at the write, which is the guarantee a
   fencing token gives. A token would add a secret for agents to carry and
   no further safety.
6. **A person can override (D4).** On the CLI, `roady task complete|block|stop
   <id> --override "<reason>"` acts on a task whoever holds it, and records
   `claim_override` (the reason) and `claim_holder` on the transition event.
   MCP offers no override: an agent may ask, and only a person decides.
7. **Evidence-backed automation is exempt.** `roady git sync` completes the
   task a commit names (actor `git-automation`). The commit is the evidence
   and the holder check does not apply. Beads' close-by-commit flows behave
   the same way.

## Amendment, 2026-12-29: finishing on a lapsed claim

Point 4 had a holder reclaim a lapsed claim before any move. Finished work
waits for a reader longer than a lease lasts, and between the end of the claim
and the new start somebody else could begin it again (#189).

`complete` and `submit` are now open to the last holder of a lapsed claim in
one step, while nobody has claimed or moved the task since. A claim nobody
works on still ends: the task goes back to Todo, unowned. The run-out lease
stays on it as the record of who held it; a start by anyone replaces it, and
any other move drops it. Check and write are one versioned save of the state,
so a start in between makes the finishing fail. `block` and `stop` still need
the claim back. Work submitted for review holds no claim
([Waiting for review](../coordination.md#waiting-for-review)).

## Consequences

- F5 `non-holder-complete`, `non-holder-block`, `stale-holder-complete` and
  `renew-after-restart` pass. So does `renew` for a plain CLI user, which
  failed on every invocation before. Tests:
  `pkg/application/claim_ownership_test.go`, `pkg/domain/planning/lease_test.go`
  and `TestRenewClaimOverMCP`.
- **Behaviour change:** two agents run under the same name are one holder.
  To run agents in parallel, give each its own name (`ROADY_USER=claude-1`,
  or MCP `actor`), as beads requires. Agents that give no name stay apart
  by session, as before.
- Claims coordinate only where the state is shared: one checkout and its git
  worktrees on one machine ([where coordination ends](../coordination.md)).

## Alternatives considered

- **Session as identity (the previous rule).** Restarts lose their claims,
  and the CLI cannot renew at all.
- **A persisted lease token the holder presents.** A restarted agent has
  lost its context, so it would have to store the token somewhere it can
  read again. Any same-named agent could read it from there or from
  `state.json`. The token buys nothing over the identity check the store
  already makes, at the cost of a new secret to handle.
- **Name only, including the anonymous default.** Every agent that gave no
  name would share one claim. That regresses the separation the session
  check gave them.
