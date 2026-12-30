# Capture

`roady capture` (MCP: `roady_capture`) records intent at whatever size it
arrives — one task, a few, or a whole plan with the features and requirements
behind it — in a single write.

It exists because writing to roady has to cost less than writing `plan.md`.
Recording a plan used to take a round trip — `spec_add`, `plan_generate --ai`,
run the prompt, `plan_update`, approve — and agents took the cheaper path.

## The document

```yaml
goals:
  - id: goal-billing
    title: Customers can be billed
    horizon: now            # now | next | later
    milestone: v1.0
features:
  - id: invoices
    title: Invoice generation
    goal: goal-billing
    requirements:
      - id: seq-numbers
        title: Sequential gap-free invoice numbers per year
        priority: high
        check:
          run: go test ./internal/invoice -run TestNumbering
      - id: pdf
        title: Generate PDF from YAML line items
        depends_on: [seq-numbers]
tasks:
  - id: migrate          # a name for this document; roady gives the id
    title: Migrate existing invoice numbers
    requirement: seq-numbers
    depends_on: [task-seq-numbers]
```

```bash
roady capture plan.yaml         # or pipe it on stdin; JSON works too
roady capture --dry-run < plan.yaml
```

## Rules

- **Upsert by id.** An item that exists is updated; one that does not is
  created. Fields left out keep their current value, so the same shape edits:
  `tasks: [{id: task-7c1e09ab, priority: high}]` changes one field.
- **roady gives task ids.** A new task gets `task-` and eight letters and
  digits, and its title is the name you see. The `id` you write on a new task
  is a name that holds inside this document only, so that `depends_on` can
  point at a task made in the same write; `ids` in the answer says which id
  each name got. A name with no task and no title, or a dependency that is
  neither a task nor a name, is refused. See [task ids](#task-ids).
- **Requirements bring their task.** Each requirement has a task, created and
  kept in step with it (title, priority, estimate, check). Within the document
  that lists the requirement, `task-<requirement id>` names it. A requirement's `depends_on` becomes the task's
  dependencies only when the capture states it, so edges set on a task
  directly survive an unrelated edit to its requirement.
- **Extra tasks** name a `requirement` (which implies the feature) or a
  `feature_id`, and a `title` when new. A task with neither stands on its own,
  or under a roadmap `goal`. That is no drift, and `plan prune` keeps it.
- **A new task starts in triage** ([below](#triage)), unless the approval of
  the plan decides about it.
- **All or nothing.** The resulting spec and plan are validated together —
  spec rules, dependencies that exist, no cycles, valid priorities and checks.
  If anything fails, nothing is written, and every rejection is reported with
  its item and reason. The CLI exits non-zero.
- **Idempotent.** Sending the same document again writes nothing, records no
  event, and leaves the plan's approval as it was. See
  [sending a task again](#sending-a-task-again).
- **Unknown keys are refused**, so a misspelt field is an error rather than
  silently dropped.

The result names every item as `goal:`, `feature:`, `requirement:` or `task:`
with what happened to it, and the plan's approval afterwards. A feature or
requirement linked to a different goal shows as `link:feature:<id>`.

## Labels

A project defines its labels once. A label stands alone or belongs to one
group, and a task has at most one label of a group: setting another one
replaces it. Every project starts with the group **Type**: Bug, Feature,
Improvement, Maintenance, Security. Names match in any case.

```bash
roady label list                                     # groups, labels, open and done tasks
roady label add Theme --is-group
roady label add Search --group Theme --description "Finding things"
roady label edit Search --name Discovery             # tasks follow
roady label remove Discovery                         # only when no task has it

roady add "Crash on an empty file" --label bug
roady edit task-crash --add-label feature            # replaces Bug: both are a Type
roady edit task-crash --drop-label feature           # --label replaces all, --label "" clears
roady task list --status open --label bug            # open bugs
roady task list --label bug --no-label discovery     # has all of / has none of
roady status --label bug
```

A label the project does not define is refused with the nearest one it has.
`--create-labels` on `add`, `edit` and `capture` defines it instead, standing
alone.

In a capture document, `labels` replaces a task's labels, and `add_labels` /
`drop_labels` change them. A requirement has no labels; label its task:

```yaml
tasks:
  - id: task-7c1e09ab
    add_labels: [bug]
```

`plan generate` keeps labels, and the parts of a split task start with the
labels it has. Labels are no part of the plan's approval, whatever
`plan_approval` says. They are stored in `.roady/tasks.json`; commit it with
the plan. An older roady does not show labels but cannot lose them
([ADR 0004](adr/0004-tasks-and-labels.md)).

## Triage

A new task starts in **Triage**, unless the plan's approval decides about it
(below). Nobody can start it, and `roady next` does not offer it, until someone
decides:

```bash
roady triage                                         # what waits, oldest first, and what it needs
roady triage accept task-crash -p high --label bug   # to Todo
roady triage accept task-idea -p low --label feature --backlog
roady triage decline task-idea --reason "Out of scope"
roady triage snooze task-idea --until 2027-01-15     # until then, or until it changes
roady add "Crash on an empty file" -p high --label bug --accept
roady edit task-idea --todo                          # from the backlog; --backlog puts it back
roady task reopen task-idea                          # a canceled task goes back to triage
```

Accepting needs a priority and a label of the group Type. Who accepted, and
when, is recorded on the task. An accepted task needs no plan approval.

| Status | Meaning |
|---|---|
| Triage | Nobody has decided yet |
| Backlog | Accepted, not planned: not offered, but it can be started by name |
| Todo | To be done; `roady next` offers it when nothing blocks it |
| In Progress | Someone works on it |
| Done | Finished; shows whether it is verified or accepted without |
| Canceled | Declined; blocks nothing |

**Blocked** is not a status: a task is blocked while a task it depends on is
open, or while someone has given a reason with `roady task block`.

In a capture document, `accept: true` accepts a task and `status: backlog` or
`status: todo` moves an accepted one:

```yaml
tasks:
  - id: task-crash
    title: Crash on an empty file
    priority: high
    labels: [bug]
    accept: true
```

These do not go through triage, because the plan's approval decides about them:
the task of a requirement, tasks captured together with their new feature or
requirement, and the steps of an imported plan file (unless `--feature`
attaches them to a feature that exists). The parts of a split task take over
its status, priority and labels. Tasks from before triage are in Todo.

The decision is stored in `.roady/tasks.json`. For an older roady, which does
not know triage, the task is also marked as blocked in `state.json`
([ADR 0004](adr/0004-tasks-and-labels.md)).

## Goals: the roadmap

Goals hold what a ROADMAP.md would: outcomes on the `now`, `next` or `later`
horizon with an optional `milestone`, and a `status` — `idea` (needs no
features yet), `planned` (the default), `shipped` or `out_of_scope` (a
deliberate no, kept so it is not proposed again). Features link to the goal
they serve with `goal`; a requirement can link to a different one.

```bash
roady goal add "Offline mode" --horizon next --milestone v2.0
roady goal edit goal-offline-mode --horizon now --feature sync
roady goal edit goal-offline-mode --status shipped
roady goal list        # now / next / later / ideas / shipped / out of scope, with progress
roady goal render      # write ROADMAP.md from the goals
```

`roady goal render` writes ROADMAP.md at the repository root. Its first line
marks it as generated and carries a hash of the rest, so `roady drift detect`
reports an edit made to the file instead of to the goals (and a file the
goals have moved past). Render will not replace a hand-edited file, or one
roady did not write, without `--force` — move what it says into goals first.
`roady goal render --check` fails unless the file is up to date, for CI.
A project that keeps its roadmap elsewhere sets `roadmap: memory/roadmap.md`
(relative to the repository root) in `.roady/policy.yaml`: render writes
there, and drift checks that file instead of ROADMAP.md. The file has to be in
the project and not in `.git`; `--out` writes to any other place.
Task progress is left out of the file, so it changes only when the roadmap
does.

A roadmap already kept by hand moves in with `roady goal import <file>`
(MCP: `roady_goal` action `import`). It reads `## Now`, `Next`, `Later`,
`Ideas`, `Done`/`Shipped` and `Out of scope` sections; each `###` heading or
top-level bullet under one is a goal — a bold lead, or the text before a
dash, is its title, the rest its description, a trailing `(v1.2)` its
milestone. Other sections are skipped and named. Ids are `goal-<title>`, so
a second import changes nothing. Then render the file from the goals (with
`--force`, since roady did not write it) or delete it.

Planning kept in prose — a decisions log, open threads, a status page — is
for a model to read, and roady runs none. `roady capture --from-notes
<file|dir>` (MCP: `roady_capture` with `from_notes`) prints a prompt holding
those notes, what the project already records (so ids are reused, not
duplicated) and the capture format. Your model answers with the document;
capture it, `--dry-run` first. Each file is capped at 40 KB and the prompt
at 120 KB; a cut file is marked truncated.

Goals order work; they are not part of the intent a plan is approved for.
Adding or moving a goal, or linking a feature to one, never returns an
approved plan to pending, and does not show as spec drift.

## History

Every capture — and so every `add`, `edit`, `split`, `move`, `goal` and
`decide` — appends a `plan.capture` event recording the fields it changed on
each item (from → to), the full shape of anything it created, and what it
was for ("Split task-x into 2 parts"). Transitions, checks, blocks and
expired claims have events of their own. `roady task history <id>` (MCP
`roady_task` action `history`) reads a task's story back:

```text
History of task-gen
2026-09-27 15:16  felix   created: "Generate a PDF", feature pdf
2026-09-27 15:16  felix   edited: estimate (none) → "2d"
2026-09-27 15:16  felix   edited: depends on (none) → [task-a0b31c55 "Lay out", task-2b9d40f1 "Embed fonts"] (Split task-7c1e09ab "Generate" into 2 parts)
2026-09-27 15:18  codex   start
2026-09-27 15:40  codex   block (cannot-complete): no font license
```

plan.json holds only the latest shape; the history is never rewritten.

## Decisions

A decision records a choice — `title`, `choice`, `context`,
`consequences`, `date` — linked to the `goals`, `features` and
`requirements` it constrains (none: project-wide). `supersedes: <id>` marks
an earlier one as replaced. `roady next` shows the standing decisions behind
the task you are on, newest first, so an agent does not reopen or silently
reverse them.

```bash
roady decide "Session storage" --choice "Signed cookies" --context "Stateless deploys" --req jwt
roady decide --list
```

Decisions, like goals, never reopen the plan's approval.

## Approval: which changes need it

An approved plan stays approved when only **tasks** (or goals) change — adding, splitting
or editing work within requirements that were already approved does not change
what was agreed. A created or edited **feature or requirement**, including its
acceptance check, changes the intent and returns the plan to pending; the
result names the item that did it.

```yaml
# .roady/policy.yaml
plan_approval: scope         # default
# plan_approval: every_change  # any change needs re-approval, as before
```

`roady plan generate` follows the same rule: the
approval stands when the spec still matches its lock and no task was dropped.

## Task ids

A task is referred to by its id; its title is shown beside it and can change at
any time. New tasks get `task-` and eight random hex digits, whichever way they
are made: `roady add`, capture, `plan generate`, a plan file, an issue, a
split. Private tasks keep their `private-` ids.

Tasks made before keep the ids they have, in the plan, the audit log, commit
marks and issue links. Nothing is rewritten.

A task made from something that is read again records what it was made from
(`made_from` in `.roady/tasks.json`): a requirement, a feature without
requirements, or a step of a plan file. That is how a second `plan generate` or
import finds it. A task from an issue is found by the issue's link.

Once a task has such a record, earlier releases from 0.32.0 on refuse the
project rather than add the task a second time. Releases up to 0.31.1 do not
read `tasks.json` and would add it: update them.

Because ids are random, two branches that each make the task of the same requirement, issue or plan step give two tasks after a merge (`roady drift detect` names them for a requirement; cancel one).

The commit roady suggests says both: `Fix the login [roady:task-7c1e09ab]`.
Only the mark counts. The suggested title carries no square brackets, so that
it cannot hold a mark of another task.

An id of a private task (`private-…`) is never a name of yours: a capture that
uses one the plan it writes does not have is refused.

One name is more than yours: `task-<requirement>` (or `task-<feature>`, for a
feature without requirements) with a title, while the spec has it and no task
is made from it, becomes its task, under a new id; afterwards the name means
that task.

## Sending a task again

A dry run and a refused capture write no ids, so they show none: `ids` and
`task_id` are left out, a new task is named by your name for it, its title or
its requirement, and `note` says that the ids are given when it is written.

A title never means a task that was imported from an issue: whoever opens an
issue chooses its title. Name such a task by its id.

An entry under a name of its own (or without an `id`) whose title a task
already has is that task. Titles are compared as `roady add` compares them:
case and outer spaces do not count. The answer maps the name to the task's id
and lists it under `existing`; `depends_on` in the same document then means
that task. Two entries with one title are one task.

Such an entry edits the task exactly as one named by the id does. The fields it
gives replace those of the task: `title` (its case), `description`, `priority`,
`estimate`, `due_date`, `depends_on`, `requirement`, `feature_id`, `goal`,
`check`, `source`, `labels`, `add_labels`, `drop_labels`, and `accept` and
`status` for its triage. Fields left out keep their value. It does not change
the work on a task: a finished task stays finished, and changing the check of
started work still needs `--change-checks`.

A task renamed in the meantime is not found by its old title: sending the old
document then adds a task with that title, and entries that depend on the name
now wait for the new one. To add a second task with a title that is taken, give
it another title first.

## One task at a time

For a single change, four commands build the capture for you. Each is a
capture underneath — validated the same way, all or nothing, and recorded as
one `plan.capture` event.

```bash
roady add "Handle an empty input file" --req pdf-gen --after task-7c1e09ab
roady add "Load test it" --after task-7c1e09ab --before task-2b9d40f1 -p high
roady edit task-7c1e09ab --estimate 2d --add-dep task-2b9d40f1 --drop-dep task-a0b31c55
roady split task-7c1e09ab "Lay out the page" "Embed fonts" "Write the file"
roady move task-a0b31c55 --req perf-budget
```

- **add** — the task belongs to `--req` (implying its feature) or
  `--feature`; with neither, it joins the feature of the first `--after`
  task, and with none of those it stands on its own (`--goal` files it under
  a roadmap goal). `--after` tasks become its dependencies, `--before` tasks come to
  depend on it. roady gives the id and prints it; adding a title that a task
  has already adds no second one. `--check-run` / `--check-manual` give it a check.
- **edit** — changes only the fields given. `--depends-on` replaces the
  list, `--add-dep` / `--drop-dep` adjust it. Changing the check of started
  work needs `--change-checks`.
- **split** — each part becomes a task of its own in the same feature and
  takes over what the task waited for; the task now waits for its parts, so
  its dependents and its check stay where they were. `--sequential` chains
  the parts. The parts inherit any project and milestone with `roady split`.
  Project and milestone assignments through MCP are planned for a later step.
- **move** — re-homes a task under another requirement or feature.

All four take `--dry-run` and `--json`. They only touch tasks, so under
`plan_approval: scope` an approved plan stays approved.
