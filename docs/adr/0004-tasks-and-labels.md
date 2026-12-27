# ADR 0004: One thing to plan with: the task, sorted by labels

- Status: accepted, 2026-12-27

## Context

Planning in roady meant goals, features, requirements and tasks, and an
approval before work starts. Daily work (a bug, a chore, an idea) has none of
that structure. Measured on v0.30.1 in a new project: `roady add "Fix a bug"`
followed by `roady task start` is refused, because the plan is not approved,
and drift then notes the task as `UNPLANNED`.

The model to follow is Linear's: tasks and labels.

## Decision

**A task** has a title, a text, a status, a priority, labels, a due date,
relations (blocks, blocked by, related), an owner and optionally an estimate.
Roady adds two things: the acceptance check and the evidence.

**Labels** are defined once per project, each with an optional description,
and belong to one group or stand alone.

- A task has at most one label of a group. Adding another one replaces it.
  Naming two of one group in the same call is refused.
- Groups have one level. A group is not a label and cannot be set on a task.
- Label and group names are unique in a project. They keep their spelling and
  match in any case: `bug` finds `Bug`.
- An unknown label is refused with the nearest known one. `--create-labels`
  (MCP `create_labels`) creates it, standing alone.
- A project starts with the group **Type**: Bug, Feature, Improvement,
  Maintenance, Security. It can be changed. A bundle of tasks, today a feature
  or goal, can be a label in a group such as Theme or Milestone.

**Plain tasks need no approval.** A task without a feature is ready unless
something blocks it. Tasks that come from a spec keep their approval, and
labels are no part of it.

**The spec stays** as it is for projects that use it. Nothing asks for it
otherwise. Removing it is a separate proposal.

## File format

`plan.json` keeps the fields it has. What is new goes in `.roady/tasks.json`:

```json
{
  "format": 1,
  "groups": [
    {"name":"Type","description":"What kind of work it is"}
  ],
  "labels": [
    {"name":"Bug","group":"Type","description":"Something does not work as it should"},
    {"name":"Improvement","group":"Type","description":"Something that exists gets better"}
  ],
  "tasks": {
    "task-crash": {"labels":["Bug"]},
    "task-slow-list": {"labels":["Improvement"]}
  }
}
```

`format` is raised with every field added (`related` comes with format 2), so a
roady that would drop a field refuses the file instead.

The reason for a second file is the older roady. Every release up to v0.31.0 rewrites
`plan.json` with only the fields it knows, so a new field there is gone after
its next write, without a message. It never touches a file it does not know.

| Situation | What happens |
|---|---|
| Old project, new roady | Reads as before. Without `tasks.json` the starting labels apply; the file is written with the first label, relation or definition. |
| New project, older roady | Works on `plan.json` and loses nothing in `tasks.json`. It does not show labels, and refuses `labels` in a capture by name. It still wants the approval. |
| A later format, this roady | Refused, naming the version needed. |
| `tasks.json` does not parse (unresolved merge), or has a field this roady does not know | Refused, naming the file. |
| `tasks.json` is there and `plan.json` is not | Reads as no plan. Writing is refused until one is restored or the other removed. |
| A merge leaves an undefined label, or two of one group | Read and shown on the task. `roady label list` lists an undefined label as such. Only new writes are strict. |

An older roady that changes tasks does so in `plan.json` only:

| The older roady | The entry in `tasks.json` |
|---|---|
| removes a task | Ignored, since the plan has no such task. The next save by a newer roady drops it. If the same id is added again before that, it has its old labels. |
| splits a task | The task keeps its entry. Its parts have new ids and start without labels. |
| renames a task | Kept. The entry hangs on the id, which a new title does not change. |

Two files are written one after the other under one lock. A write that fails
puts the first one back. A process killed between the two, or a listing read
in that moment, can pair the labels of one version with the tasks of the
other; a save based on such a read is refused. The same holds today between
`plan.json`, `spec.yaml` and `state.json`.

### Merging branches

`tasks.json` has one line per group, label and task, tasks in id order. Git
merges by line, so what this gives was measured with git:

| Two branches | Merge |
|---|---|
| change or add tasks with another task's line between them | clean |
| change tasks on neighbouring lines | conflict |
| add tasks at the same place in the order, or both at the end | conflict |
| change the same task | conflict, as it should be |

`merge=union`, as used for `events.jsonl`, is no way out: it keeps both
versions of a line two branches changed, and it breaks the JSON when both add
at the end. `plan.json` conflicts today as soon as both branches add a task,
since both append to the list and raise the version. Tests on real git and a
merge that understands both files are step 3 of the work.

## Commands and MCP calls

| | Before (v0.31.0) | After |
|---|---|---|
| Add a bug | `roady add T`, then `roady plan approve` | `roady add T --label bug` |
| Change labels | none | `roady edit ID --label / --add-label / --drop-label` |
| In a capture | none | on a task: `labels`, `add_labels`, `drop_labels` |
| Open bugs | none | `roady task list --status open --label bug` (`--no-label` excludes) |
| Same over MCP | none | `roady_task` `list` with `labels`, `without_labels`, `status: open`; `roady_status` likewise |
| See and count labels | none | `roady label list`; `roady_label` `list` |
| Define labels | none | `roady label add NAME --group Type`, `label add NAME --is-group`, `label edit`, `label remove`; `roady_label` `add`, `edit`, `remove` |
| Blocks, blocked by | `--before`, `--after`, `--add-dep` | unchanged |
| Related | none | `roady edit ID --add-related / --drop-related`; capture `related` |
| Start a plain task | after `roady plan approve` | at once |
| Bundle tasks | goal, feature | also a label in a group; goal and feature stay |
| Spec, plan approval, drift | as documented | unchanged for tasks that come from a spec; no `UNPLANNED` note for plain tasks |

## Import from GitHub issues

- Labels `bug`, `enhancement` and `documentation` become Bug, Feature and
  Maintenance of the group Type.
- `P1`, `P2` and `P3` become the priority high, medium and low, and are not
  created as labels.
- Other labels the project defines are kept. Unknown ones are left out and
  reported, or defined standing alone when asked for.
- The task keeps the issue's number and link. A second run finds the task by
  them and changes nothing when the issue has not changed.

## Order of work

1. Labels and groups. 2. No approval for plain tasks, and `related`.
3. Tests on real git for branches, squash merges and worktrees, and a merge for
`plan.json` and `tasks.json`. 4. Import from GitHub issues.
