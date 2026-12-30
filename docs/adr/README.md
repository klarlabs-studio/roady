# Architecture decision records

Significant decisions, one file each, numbered in the order they were taken.
Larger designs with options and rollout live in [`../rfcs/`](../rfcs/).

| ADR | Decision | Status |
|---|---|---|
| [0001](0001-file-locking.md) | Kernel advisory locks for every write to `.roady/`; one intent lock per read-modify-write | accepted |
| [0002](0002-spec-hash-v2.md) | Versioned spec hash (v2) covering every intent field, with an explicit, audited migration | accepted |
| [0003](0003-claim-ownership.md) | A claim is a lease held by an identity and fenced by a token; only the live holder moves the task | accepted |
| [0004](0004-tasks-and-labels.md) | Tasks and labels in groups; plain tasks need no approval; new task fields live in `.roady/tasks.json`, which an older roady cannot damage | accepted |
| [0005](0005-projects-and-initiatives.md) | Optional projects with milestones and updates in the repository; initiatives across repositories in the user's own store | accepted |
| [0006](0006-waiting-for-review.md) | Finished work waits in review, stored as a block that older releases keep; `git sync` completes it only once merged | accepted |
| [0007](0007-task-ids.md) | A new task gets a random id; what makes it again finds it by a recorded link | proposed |
