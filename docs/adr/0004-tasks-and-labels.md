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
since both append to the list and raise the version. `roady git resolve` merges
both files by task and field; see [Merging](../merging.md).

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
  its link and leaves it as it is. When the issue's title or text changed, it
  says so, and `--update` takes over those two; priority, labels and decision
  stay the project's.
- Nothing in an issue becomes a check, a dependency or anything else roady runs
  or waits for.

## Amendment: triage and statuses

- Status: accepted, 2026-12-27. Replaces "Plain tasks need no approval" above.

Statuses are fixed, not configurable. A new task starts in Triage, and someone
decides about it before anyone works on it.

### Statuses

| Status | Meaning | `roady next` | Can start |
|---|---|---|---|
| Triage | New, nobody has decided | no | no |
| Backlog | Accepted, not planned yet | no | yes, when named |
| Todo | Accepted, to be done | yes | yes |
| In Progress | Claimed and worked on | the holder's | |
| Done | Finished; shows verified, accepted and the evidence | no | |
| Canceled | Declined or a duplicate; keeps the reason | no | no |

Blocked is not a status. A task in Backlog, Todo or In Progress is shown as
blocked when a task it depends on is open, or when someone gave a reason with
`roady task block`. A blocked task does not start.

### State machine

```text
              accept             start            complete
  Triage ------------> Todo ------------> In Progress -----> Done
   |  ^ |               ^ ^                  |                |
   |  | | accept        | +------ stop ------+                |
   |  | | --backlog     | plan / backlog                      |
   |  | +----------> Backlog -- start --> In Progress         |
   |  |                 +<------------ reopen (to Todo) ------+
   |  +--- reopen ---+
   |                 |
   +--- decline, --> Canceled <--- decline, duplicate --- Todo, Backlog
        duplicate
```

- **accept** needs a priority and a label of the group Type. It records who
  accepted and when, person or agent.
- **decline** needs a reason.
- **duplicate** names the other task. Tasks that waited for the duplicate wait
  for the other one: moved once, at that moment, and refused when tasks would
  then wait for each other. Naming a duplicate means the task that stays. After
  that the duplicate is a canceled task like any other, and a new dependency on
  it is refused with the name of the task that stays.
- **snooze** keeps a task in Triage and out of the list until a date, or until
  someone changes the task.
- A canceled task blocks nothing.
- A task that was started from the backlog is in Todo when it is stopped or
  reopened.
- A task the plan's approval decides about keeps needing that approval, whatever
  happens to it here: canceled and reopened, it is in Todo, not in Triage.
  Otherwise decline, reopen and accept would be a way around the approval. A
  plain task that becomes the task of a new requirement needs it from then on.
- Two parts follow as changes of their own: **duplicate**, and what a decision
  means for tasks of other projects. Until then a duplicate is declined with a
  reason, and a canceled task of another project still blocks.
- A split is worked out under the lock, from the task as it is then. Otherwise
  the parts of a task that was just declined would be accepted.
- `verify` and `roady task accept` stay as they are and do not change Done.

One call can add and accept: `roady add "Crash" -p high --label bug --accept`.
Without a priority or a Type label it is refused and nothing is written.

### What does not go through Triage

| Task | Why |
|---|---|
| made from a requirement (capture, `plan generate`) | The plan approval already decides about it. Two gates for one decision would be one too many. |
| a part of a split task | It takes the status, priority and labels of the task it came from. |
| from an imported plan file that brings its own feature | As above: the plan approval decides. |
| from a GitHub issue with a P label and a type label | People outside a project cannot set labels there, though an issue template can. Accepted in the name of whoever imports. |

Every other new task starts in Triage, also one added to an existing feature.

### Where it is stored

Two decisions keep this small.

**The decision is stored with the plan, the work in the state.** Triage,
Backlog and Canceled are decisions about a task, so they go into `tasks.json`
(format 2) and travel with the branch. `state.json` keeps the five statuses it
has, and its state machine does not change.

```json
"task-crash": {"labels":["Bug"],"triage":{"status":"triage","since":"2026-12-27T17:01:00Z","needs":["priority"]}}
```

`needs` exists because an empty priority reads back as medium, so "nobody
chose one" is not visible in `plan.json`.

| `tasks.json` | `state.json` | Shown as |
|---|---|---|
| `triage`, `backlog` or `canceled` | not started | Triage, Backlog or Canceled |
| no entry, or `accepted` | pending or none | Todo |
| any | in_progress | In Progress |
| no entry, or `accepted` | blocked | Todo, blocked |
| any | done, verified | Done |

A task without an entry is Todo. So nothing in an old project falls back into
Triage.

**A task that must not start is also marked blocked in `state.json`**, with the
detail "in triage: nobody accepted this task yet (set by roady)". This is for the
older roady. Measured with v0.30.1:

| In `state.json` | What v0.30.1 does |
|---|---|
| a new status `triage` | Fails on the whole file. `start`, `status` and `next` stop working for every task. |
| `blocked` with the detail | Refuses to start the task and does not offer it. All other tasks work. |

It can still run `roady task unblock` and then start the task. That is a
deliberate step and it is in the log. This version ignores the marker and goes
by `tasks.json`.

A task that an older roady adds has no entry, so it is in Todo and skips triage.
Projects that want every task to go through it use this version everywhere.

### Commands and MCP calls

| | Before | After |
|---|---|---|
| Add | `roady add T`: ready once the plan is approved | `roady add T`: in Triage |
| Add and accept | none | `roady add T -p high --label bug --accept`; capture: `accept: true` on the task |
| See the inbox | none | `roady triage`, oldest first (`--snoozed` shows those too); `roady_triage` `list` |
| Accept | none | `roady triage accept ID [-p high] [--label bug] [--backlog]` |
| Decline | none | `roady triage decline ID --reason "..."` |
| Duplicate | none | `roady triage duplicate ID --of OTHER` |
| Snooze | none | `roady triage snooze ID --until 2027-01-15` |
| Backlog and Todo | none | `roady edit ID --backlog`, `roady edit ID --todo` |
| Reopen a canceled task | none | `roady task reopen ID`: back to Triage |
| Size of the inbox | none | a line in `roady status` and in the brief of `roady next` |
| Filter by status | `pending`, `blocked`, `verified`, ... | `triage`, `backlog`, `todo`, `in_progress`, `done`, `canceled`; `blocked`, `ready` and `open` across them. `done` holds all finished tasks, `unverified` those awaiting verification. The old words still work. |
| Plan approval | needed to start any task | only for tasks made from a spec |

MCP: a new tool `roady_triage` with the actions `list`, `accept`, `decline`,
`duplicate` and `snooze`. They are not gated on the user, since agents may
triage; the log says who did.

### Where this collides with roady as it is

1. **JSON output.** `status` is `pending`, `blocked` or `verified` today. The
   new words with `blocked` and `verified` as flags break readers, so the MCP
   schema becomes 6.0.0 and `pkg/sdk` follows. Keeping both vocabularies would
   be softer and confusing for years.
2. **"Accept" means two things.** `roady task accept` takes finished work as
   done without verification. `roady triage accept` lets work begin. The noun
   keeps them apart, and the triage entry says `accepted_by`.
3. **The group Type can be renamed or removed**, and accept depends on it. The
   group becomes fixed; its labels stay changeable.
4. **One checkout, one state, many branches.** The marker in `state.json` is
   shared by all worktrees while `tasks.json` is not. If a task is accepted on
   one branch, an older roady on another can start it there. This version goes
   by its own branch.

## Order of work

1. Labels and groups. 2. Triage and statuses, then `related`.
3. Tests on real git for branches, squash merges and worktrees, and a merge for
`plan.json` and `tasks.json`. 4. Import from GitHub issues.
