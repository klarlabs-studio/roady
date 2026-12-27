# ADR 0004: One thing to plan with: the task, sorted by labels

- Status: proposed (2026-12-27)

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
  "groups": [{"name": "Type", "description": "What kind of work it is"}],
  "labels": [{"name": "Bug", "group": "Type", "description": "Something is broken"}],
  "tasks": {
    "task-crash": {"labels": ["Bug"], "related": ["task-slow-list"]}
  }
}
```

The reason is the older roady. Every release up to v0.31.0 rewrites
`plan.json` with only the fields it knows, so a new field there is gone after
its next write, without a message. It never touches a file it does not know.

| Situation | What happens |
|---|---|
| Old project, new roady | Reads as before. Without `tasks.json` the starting labels apply; the file is written with the first label, relation or definition. |
| New project, older roady | Works on `plan.json` and loses nothing in `tasks.json`. It does not show labels, and refuses `labels` in a capture by name. It still wants the approval. |
| A later format, this roady | Refused, naming the version needed. |
| `tasks.json` does not parse (unresolved merge) | Refused, naming the file. |
| A merge leaves an undefined label, or two of one group | Read and shown; `roady label list` reports it. Only new writes are strict. |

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

## Order of work

1. Labels and groups. 2. No approval for plain tasks, and `related`.
3. Import from GitHub issues: `bug`, `enhancement` and `documentation` map to
Type labels Bug, Improvement and Maintenance; other labels are created
standing alone, on request.
