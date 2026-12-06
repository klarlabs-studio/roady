# ADR 0001: Kernel advisory locks for `.roady/` writes

- Status: accepted (2026-12-06)
- Gaps: G1 and the two lock weaknesses in
  [the M0 evidence matrix](../validation/m0-evidence-matrix.md#invariants-5-and-where-they-hold)

## Context

Several roady processes (agents, hooks, the MCP server, a person at the CLI)
write one project's files at once. M0 found:

1. **Lost plan writes (G1).** `plan.json`, `spec.yaml` and `spec.lock.json`
   were written with a plain `os.WriteFile`: no lock, no version check and no
   atomic rename. Twelve parallel `roady add` calls all exited 0, and
   `plan.json` kept 5–9 of them. The audit log recorded all twelve.
2. **A slow holder loses its lock.** The `state.json` lock was an `O_EXCL`
   file that any waiter deleted once it was older than 30 s, whether or not
   its holder was still working.
3. **Two waiters break one stale lock.** Breaking was stat, then remove, then
   create. A waiter that had seen the old file as stale could remove the
   *new* lock another waiter had just created, and both entered. A unit test
   reproduces this: 2 holders at once in under 1 000 rounds.

## Decision

1. **Lock with the kernel, not with file age.** `withFileLock` takes an
   exclusive advisory lock on `<file>.lock`: `flock(LOCK_EX|LOCK_NB)` on Unix,
   `LockFileEx` on Windows (`golang.org/x/sys`). The kernel drops the lock
   when its holder exits, however it exits. A dead holder never blocks
   anyone, so there is no staleness rule. A live holder keeps the lock as
   long as it works. Waiters poll for up to 10 s and then fail with an error;
   they never take the lock over.
2. **Remove the lock file before unlocking it, and check identity after
   locking.** The holder unlinks `<file>.lock` and then unlocks it. A waiter
   that wins the lock checks, with `os.SameFile`, that the file it locked is
   still the one at the path. If not, it retries. This is the standard
   pattern for removable flock files, and it keeps `.roady/` free of lock
   files between writes. On Windows the unlink fails while others have the
   file open. The file then stays; it is harmless.
3. **Plan writes check a version, like state.** `Plan.Version` counts writes.
   `SavePlan` reads the version on disk under the lock and returns
   `planning.ConflictError` if it differs from the loaded one. Then it
   increments the version and replaces the file atomically (temp file and
   rename). `spec.yaml` and `spec.lock.json` are written atomically under
   their own lock.
4. **One intent lock per read-modify-write.** A capture loads the spec and
   plan, decides, and writes plan, spec and spec lock. Each file's own lock
   cannot make that sequence atomic. `WithIntentLock` (port
   `domain.IntentLocker`, file `.roady/intent.lock`, or the sub-project's)
   serialises it across processes. Capture, plan generate/update, approve,
   reject, prune, spec import/analyze and feature add hold it for the whole
   sequence. A capture that still meets a plan conflict (a writer that does
   not hold the lock, such as an older roady or a hand edit) runs again from
   a fresh load, up to 5 times. Then it fails with nothing written. Approve
   and reject never retry: a person decided on the plan they saw.

## Consequences

- No silent loss on a single machine. A write either lands, or its caller
  gets an error. The F5 `no-lost-plan-writes` fixture passes: 12 of 12, in
  3 of 3 runs. `TestConcurrentCapturesAreAllKept`, `TestSavePlan_ConflictDetected`,
  `TestLockOfALiveHolderIsNeverBroken` and
  `TestLeftoverLockAdmitsOneHolderAtATime` hold it.
- `plan.json` gains a `version` field. Older plans read as version 0 and
  are upgraded on their next write.
- Mixed versions: a roady older than this change does not take the intent
  lock and uses its own lock protocol for `state.json`. Run one version per
  project at a time. The plan version check still turns most of an old
  writer's races into a conflict instead of a loss.
- Advisory locks are only as good as the filesystem. They hold on local
  APFS, ext4 and NTFS. On network filesystems (NFS, SMB) `flock` may be
  emulated or ignored; roady does not support `.roady/` there and does not
  claim to. Nothing here coordinates independent clones or machines
  ([where coordination ends](../coordination.md)).

## Alternatives considered

- **Keep `O_EXCL` and refresh the lock's mtime from a heartbeat.** This
  fixes the slow holder but not the break race. A suspended holder (laptop
  sleep, `SIGSTOP`) still loses its lock and resumes writing. Git uses
  `O_EXCL` lock files and never breaks them automatically. Agents get killed
  often enough that a manual cleanup step would be a worse failure.
- **`fcntl`/POSIX record locks.** These are per process, not per open file.
  Two goroutines in one MCP server would not exclude each other, and closing
  any descriptor on the file drops the lock.
- **A database (SQLite, bbolt).** This would replace the git-friendly file
  format, which is a non-goal (strategy §4).
