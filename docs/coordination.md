# Where coordination ends

Roady coordinates agents through files on the local filesystem: an
exclusive kernel lock around every write
([ADR 0001](adr/0001-file-locking.md)), a version check on `state.json`
and `plan.json`, and claims held by a named identity
([ADR 0003](adr/0003-claim-ownership.md)). These guarantees hold only where
agents share the same files. This page says where that is.

## Guarantees by topology

| Guarantee | One checkout | Git worktrees (same repository, same machine) | Independent clone | Other machines |
|---|---|---|---|---|
| One winner per claim | **Yes** | **Yes**: state lives in `<git-common-dir>/roady/` ([RFC 0002](rfcs/0002-shared-execution-state.md)) | **No**: separate state | **No** |
| Only the live holder completes, blocks or stops a claimed task | **Yes** | **Yes** | Only for claims made in that clone | Only for claims made on that machine |
| No lost plan, spec or state writes | **Yes** | **Yes** for state. Plan and spec are per checkout (per branch) and merge through git. | A git conflict at merge, never silent; [`roady git resolve`](merging.md) | The same |
| No cross-project writes | Yes | Yes | Yes | Yes |
| Audit log | Appends from all agents kept | Same | Union-merged by git | Union-merged by git |

Roady says so when a claim does not reach every checkout:

- **Outside git, or with `shared_state: false`:** `roady task start` and the
  brief say "claims are kept in this checkout only".
- **In a repository with a remote:** they say "claims are shared with this
  repository's worktrees on this machine only; other clones and machines do
  not see them". A remote means clones may exist elsewhere, and roady
  cannot see them.
- **A repository without a remote:** no note. Every checkout that can share
  state does.

Claims in uncoordinated topologies are **warned about, not refused** (owner
decision D3). Solo work across machines keeps working, and nobody is led to
think it is coordinated.

## What is not claimed

- **No distributed atomicity.** Locks are advisory locks on a local
  filesystem. Network filesystems (NFS, SMB) are not supported for `.roady/`
  or the git directory.
- **No authentication.** Identity is MCP `actor` or `ROADY_USER`; else, on the
  command line, the agent whose session it is (`ROADY_AGENT`, or the one the
  environment shows, such as `claude-code`), then git `user.name`, then `USER`.
  An agent is never recorded as the person of the git config; a person typing in
  an agent's shell sets `ROADY_USER`. A claim keeps cooperating agents apart; it does not stop
  someone who sets another agent's name.
- **Run parallel agents under distinct names** (`ROADY_USER=claude-1`,
  `ROADY_USER=claude-2`, or MCP `actor`). Two agents with the same name are
  one holder. Agents that give no name over MCP are told apart by session
  and cannot recover a claim after a restart.
- **One roady version per project at a time.** Releases before the M1 fixes
  use a different lock protocol.

## Merged work only

A mark completes a task only when the work is merged: the marked commit is
reachable from the default branch. That is the branch in
`git config roady.defaultBranch`, else the one `origin/HEAD` names; it is never
guessed. On a branch that is not merged, or where neither names a branch,
`roady git sync` links the commit, leaves the task as it is and says why. A task
nobody started stays unstarted. It reads the commits of the checkout, so run it
where the merge has arrived. In a repository without a remote, name the branch:
`git config roady.defaultBranch main`.

After a `return` or a `reopen`, a commit made before it completes nothing; newer
ones count. Both are noted in the task's evidence, so every worktree sees them.

## A claim that ran out

The last holder can still `roady task complete` or `submit` it in one step, as
long as nobody has claimed or moved the task since. For anything else, start it
again.

## Waiting for review

Finished work that somebody has to read is neither in progress nor done:

```bash
roady task submit task-x --ref https://github.com/o/r/pull/7   # by the claim's holder
roady task complete task-x                                     # read and taken as done
roady task return task-x --reason "the test is missing"        # in progress again
```

Over MCP these are the `roady_task` actions `submit` (`ref`), `complete` and
`return` (`reason`, `unclaimed`).

- A task in review holds no claim, so nothing runs out while it waits, and it
  counts against no WIP limit. `roady status` lists it with who finished it and
  what to read; `roady next` offers it to nobody. What depends on it waits.
- `return` claims it for whoever finished it. When they hold other work or are
  gone, `--unclaimed` puts it back into Todo for anybody.
- `roady git sync` completes it only when its marked commit is merged, that is
  reachable from the default branch: the branch in
  `git config roady.defaultBranch` (a branch name, or a full ref where a
  local and a remote branch share it), else the one `origin/HEAD` names. See
  [Merged work only](#merged-work-only). A commit that was on the default branch
  before the task was submitted does not complete it, and a fast-forward merge
  keeps the old dates and reads that way: use `task complete` then.
- In `state.json` the task is `blocked` with the reason `review`. An older roady
  therefore shows it as blocked and neither starts nor completes it, but its
  `task unblock` drops it to Todo (the audit log keeps who had finished it), and
  releases before v0.26.0 lose who and what to read when they save.
