# ADR 0007: Random task ids, and a recorded link to what a task was made from

- Status: proposed, 2026-12-30. The rule is the owner's (references use the id, the
  name is only shown beside it); the design below is not reviewed yet.

## Context

A task's id was built from its title, its requirement or a plan step, or given
by the caller. Two tasks could collide, and a renamed task kept the wrong name.

## Decision

- A new task gets `task-` and eight random hex digits, made the same way as a
  project's and a milestone's. A taken id is drawn again. Private tasks keep
  `private-` ids.
- What used the built id to find a task again records a link instead:
  `made_from` in `.roady/tasks.json`, one of `requirement:<id>`,
  `feature:<id>` or `step:<plan>/<step>`. A task from an issue is found by the
  issue's link, as before.
- A task without a link and with the old built id still matches, so no existing
  project is rewritten.
- In a capture the id of a new task is a name inside that call. Under it, a
  title that a task already has means that task, as with `roady add`, so that a
  capture repeated after a lost answer adds nothing.

## Consequences

- `tasks.json` is written as format 3 once a task has a link, and as format 2
  until then. Releases 0.32.0 to 0.33.1 refuse format 3, which keeps them from
  adding the tasks a second time. Releases up to 0.31.1 do not read the file
  and would add them.
- Capture cannot make a second task with a title that is taken. After a rename,
  the old title makes a new task.
- Two branches that make the task of the same requirement, issue or step make
  two tasks. Built ids used to merge them. Drift reports it for requirements.
