# ADR 0006: Finished work that waits to be read

- Status: accepted, 2026-12-29 (#190)

## Context

Finished work that somebody has to read stayed "in progress" until it was
merged. It looked like work in hand, and its claim ran out while it waited.

## Decision

**A board status "in review"** between in progress and done. `submit` puts a
task there and ends its claim; `complete` takes it as done; `return`, with a
reason, hands it back. Dependants wait.

**Stored as a block, not as a new status.** In `state.json` the task is
`blocked` with the block kind `review`, who finished it, and what to read. An
older roady fails on the whole file when it meets a status it does not know;
a block it shows, keeps when it saves, and neither starts nor completes. The
same reason led to the triage markers of [ADR 0004](0004-tasks-and-labels.md).

**A return is noted in the task's evidence.** `state.json` is shared by all
worktrees while each has its own audit log, and evidence survives every move
of a task in every release.

**`git sync` completes reviewed work only when it is merged**: the marked
commit is reachable from the default branch and was not before the task was
submitted. The branch is `git config roady.defaultBranch`, else what
`origin/HEAD` names, never a guess. It is no key of `policy.yaml`: an older
roady that does not know a key there ignores the whole policy.

## Consequences

- An older `task unblock` drops a task in review to Todo; releases before
  v0.26.0 also lose who and what to read when they save.
- "Before" is judged by commit dates, so a fast-forward merge, or clocks that
  disagree, can leave a task waiting or, in the second case, complete it early.
- A squash merge cannot be matched to the submitted commit: the mark decides.
- A task that is not in review is completed by its mark only when the work is
  merged too ([Merged work only](../coordination.md#merged-work-only)).

See [Waiting for review](../coordination.md#waiting-for-review).
