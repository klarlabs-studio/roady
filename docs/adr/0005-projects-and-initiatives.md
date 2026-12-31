# ADR 0005: Projects, milestones and initiatives, for those who want them

- Status: accepted, 2026-12-27, with the section [Figures](#figures) accepted
  the same day.
- Built: the CLI for projects and milestones, and adoption of separate plans.
- Built: CLI figures with `roady status --figures --json`.
- Built: the same figures over MCP, with `figures: true` on `roady_status`.
- Built: updates on projects, and the MCP tool `roady_project`.
- Built: initiatives, the MCP tool `roady_initiative`, and their figures. See
  [Built: initiatives](#built-initiatives).

## Context

A task has labels, a status and relations ([ADR 0004](0004-tasks-and-labels.md)).
What is missing is a bundle with an outcome and an end, and a place that says
how several of them are going. Linear has both, and is the model here: projects
with milestones, and initiatives that collect projects and mostly carry updates.

roady has part of it. A goal has a title, a status, a horizon and a milestone
name, and tasks can point at it.

## Decision

**All of it is optional.** Until the first project exists, no command, brief or
status mentions one. A task never needs a project, and a project changes nothing
about triage, approval or what is ready.

| | Fields | Rules |
|---|---|---|
| **Project** | name, status, description, lead, start and target date, link | A task is in at most one. |
| **Milestone** | name, description, target date, order | Belongs to one project. A task has at most one, of its own project. |
| **Update** | health, text, who, when | On a project or an initiative. Never edited; a correction is a new one. |
| **Initiative** | name, status, description, owner, target date, projects | Holds projects picked by hand, never tasks. |

- Statuses are fixed. Project: Backlog, Planned, In Progress, Completed,
  Canceled. Initiative: Proposed, Planned, Active, Completed, Canceled.
- Health is On track, At risk or Off track, and only an update sets it. Without
  one it reads "no update", and the age of the newest is always shown.
- Progress is done tasks of all that are not canceled. Started ones are shown
  beside it and not counted in part, as Linear does: roady counts what is proven.
- roady adds the facts since the last update from the audit log: tasks done,
  added and canceled, dates moved. Nobody types them.
- An agent may post an update. The entry names the agent and session.

Left out: sub-initiatives, members, cycles, templates, custom statuses,
reminders and documents.

## The six questions

**1. Who keeps the word "project"?** See the owner's decision below.

**2. Does a project stay in one repository?** Yes. It lives in that repository's
`.roady`, next to its tasks. Work across repositories is an initiative.

**3. Where do initiatives live?** In the user's data directory, outside every
clone, readable only by the user, in one store with private tasks. They span
repositories, and some of those are private. The store can be exported and is not
synced: the owner decided on 27 December 2026 that one computer is enough to
start with.

- An initiative points at projects. A repository is never told: nothing in
  `.roady` names an initiative.
- A project is identified by the repository's remote and the project's id. The
  store remembers where the repository was last found on this machine.
- roady reads the local checkout and fetches nothing.
- A project that cannot be read is shown by name with "not readable here, last
  read on DATE". Its old health and progress are not shown as current, and the
  initiative's totals say how many projects are missing.

**4. Does a project replace goal and feature?** It could. This is only a mapping;
removing them is a separate decision, and nothing is converted.

| Spec | Could become |
|---|---|
| goal | project; its horizon follows from status and dates |
| milestone of a goal | milestone, or a project per release |
| feature | project, or a label in a group |
| requirement | the acceptance check and text of a task |
| ROADMAP.md from goals | the same page from projects |

Until then a project and a goal can exist side by side, but a project is not
measured for drift and needs no approval.

**5. What does a GitHub milestone become?** A project. Both have a title, a text,
a date and an end, and on both sides an issue has at most one. The link is kept,
so a second run finds it. A closed one is Completed; an open one is Planned, or In
Progress once a task in it is started.

**6. Which file?** A new one, `.roady/projects.json`, rather than format 3 of
`tasks.json`:

Projects and milestones use the same generator as private tasks. It gives
them eight random lowercase hex digits after `project-` or `milestone-`.
If that id is in use, generate another. The id stays the same when the name
changes. Projects and milestones are keyed by their own ids. Each milestone
records its project id.

```json
{
  "format": 1,
  "projects": {
    "project-37c3a9c1": {"name":"Release 1","status":"in_progress","target":"2027-02-01"}
  },
  "milestones": {
    "milestone-b37a0001": {"project":"project-37c3a9c1","name":"Beta","order":1}
  },
  "tasks": {
    "task-crash": {"project":"project-37c3a9c1","milestone":"milestone-b37a0001"}
  }
}
```

| Release | What it does |
|---|---|
| up to v0.31.0, and the first with triage | Does not know the file and never writes it. Everything else keeps working. |
| the same with format 3 of `tasks.json` | Releases with triage would refuse every command, for a feature that is optional. |
| later ones | Refuse a format or field they do not know, as for `tasks.json`. |

One line per entry, in id order, so branches merge; `roady git resolve` covers
the file. A task an older roady removed leaves an entry nobody shows.
Two branches can add projects with the same name and keep both. Audit events
for projects, milestones and assignments record the ids and the names at the
time of the event.

Updates on projects are entries in the audit log. It is append-only, says who and
when, and both sides survive a merge. An update in a public repository is
public. Updates on initiatives stay in the user's store.

## Commands

| | CLI | MCP |
|---|---|---|
| Projects | `roady project add NAME --status STATUS`, `roady project edit ID`, `roady project list`, `roady project show ID` | `roady_project` |
| Milestones | `roady project milestone add PROJECT-ID NAME`, `roady project milestone edit ID`, `roady project milestone remove ID` | the same tool |
| On a task | `roady add`, `edit`, `task list` with `--project ID`, `--milestone ID` | fields `project_id`, `milestone_id` on a task of `roady_capture` |
| Updates | `roady project update ID --health at-risk -m "…"` | `roady_project` `update` |
| Initiatives | `roady initiative add / edit / list / show / update` | `roady_initiative` |

Both add commands print the generated id, or a JSON object with an `id`
field with `--json`. Lists show the id and name. A milestone id alone selects
its project too. When both ids are given, the milestone must belong to that
project. Use `roady project list` to find project ids.

## Figures

roady gives out the figures, and an agent or another tool draws the timeline or
the progress. roady draws nothing, so the rule against dashboards stands.

They extend what is there: `roady status --figures --json`, and `figures: true`
on `roady_status`. Both give the same answer, and both only read. `--project`,
`--label` and `--status` narrow it, `--since` and `--by day|week` set the period.

| For | Figures |
|---|---|
| a timeline | projects and milestones with order, status, start and target date, and the dates work really started and ended; tasks with created, started and done, and what they depend on |
| progress | tasks by status, per project and milestone; added and done per day or week |
| pace | time from start to done, as median and slowest tenth; age of open tasks |
| health | the newest update of each project, and its age |
| initiatives | the same per project; one that is not readable here is listed apart and in no sum |

Rules:

- **Unknown is `null` with a reason, never 0.** This is common: in roady's own
  plan the audit log has start and end of all 73 finished tasks, but the creation
  of only 31 of 77, because earlier releases did not record it.
- Times come from the audit log, never from file dates, and carry a time zone.
  Days and weeks are cut in the computer's time zone, which `TZ` can set.
  The answer gives the zone name or its offset at `as_of`.
- A task done twice counts at its last completion. Canceled tasks are counted
  apart and are in no progress figure.
- Median and slowest tenth say how many tasks they rest on. Below ten the slowest
  tenth is `null`.
- The answer says as of when and from which commit, and whether `.roady` has
  changes that are not committed.
- No forecasts: no expected end, no "on track" worked out from pace.
- Private tasks are included only when asked for by name, and the answer says so.
- `format` rises when a field changes its meaning or goes away.

```json
{
  "format": 1,
  "as_of": "2027-01-15T18:00:00+01:00",
  "time_zone": "Europe/Berlin",
  "commit": "3f2a9c1",
  "uncommitted": false,
  "private_included": false,
  "projects": [{
    "id": "project-37c3a9c1", "name": "Release 1", "status": "in_progress",
    "start": "2027-01-04", "target": "2027-02-01",
    "first_started": "2027-01-05T09:12:00+01:00", "completed": null,
    "tasks": {"triage": 1, "backlog": 0, "todo": 4, "in_progress": 2, "done": 6, "canceled": 1},
    "milestones": [{"id": "milestone-b37a0001", "name": "Beta", "order": 1, "target": null,
      "tasks": {"triage": 0, "backlog": 0, "todo": 1, "in_progress": 1, "done": 5, "canceled": 0}}],
    "update": {"health": "at_risk", "at": "2027-01-12T10:00:00+01:00", "by": "ana"}
  }],
  "tasks": [{
    "id": "task-crash", "project": "project-37c3a9c1", "milestone": "milestone-b37a0001", "status": "done",
    "created": null, "started": "2027-01-05T09:12:00+01:00", "done": "2027-01-06T16:40:00+01:00",
    "depends_on": []
  }],
  "period": {"since": "2027-01-04", "by": "week", "buckets": [
    {"from": "2027-01-04", "added": 9, "done": 4},
    {"from": "2027-01-11", "added": 2, "done": 2}]},
  "start_to_done": {"tasks": 6, "median_hours": 31.5, "slowest_tenth_hours": null},
  "unknown": [
    {"field": "tasks.task-crash.created", "reason": "added before the audit log recorded it"},
    {"field": "projects.project-37c3a9c1.completed", "reason": "not completed"},
    {"field": "projects.project-37c3a9c1.milestones.milestone-b37a0001.target", "reason": "no date set"},
    {"field": "start_to_done.slowest_tenth_hours", "reason": "6 tasks, needs 10"}
  ]
}
```

## Consequences

- `CLAUDE.md` says what does not serve capture, keep or prove was removed, teams
  and dashboards among it. Projects serve capture. Initiatives report across
  repositories, which is new: the rule is widened for them on purpose, and only
  for them.
- Scripts and MCP clients that selected separate plans must adopt them and remove the old selectors.
- Initiatives exist on one computer. The export is the backup and the way to move.

## Order of work

1. The store for private tasks, which initiatives need too.
2. Adoption of separate plans into the repository plan.
3. Projects and milestones, before the import from GitHub issues, so that it
   writes milestones once and correctly. With them the figures.
4. The import.
5. Updates on projects.
6. Initiatives.

Figures that need no project (counts, dates of tasks, pace) may come with the
import instead.

## Decided by the owner, 2026-12-27

1. The new project gets the word. The decision of 2026-12-30 below determines what happens to separate plans.
2. A GitHub milestone becomes a project.
3. Projects and milestones come before the import, although that delays it.
4. The product rule in `CLAUDE.md` is widened for initiatives.

## Changed by the owner, 2026-12-30

**1. Who keeps the word "project"?** Each repository has one plan. Separate
plans under `.roady/projects/<name>/` go away. Projects group tasks in the one
plan. Only one known plan in a hundred used separate plans. Run
`roady project adopt` to bring them into the repository plan. The old
selectors give migration guidance. MCP schema 7.0.0 removes the old selector,
and the later MCP project actions can give the field its new meaning.

The word "workspace" is kept for a future level that spans all repositories of
a user, where initiatives live.

Projects and milestones get stable random ids before their first release.
Names can clash between branches, and names can change.

## Built: initiatives

Choices this record left open:

- **The store** is one file, `initiatives.json`, format 1, in the directory of
  the private tasks. Releases up to 0.33.1 look only at the directories there
  and leave it as it is. A newer format or an unknown field is refused and the
  file is left alone.
- **A repository** is its remote written as host and path, without scheme, user,
  password, default port and `.git`, so that the ssh and https forms are one.
  The path keeps its case. Private tasks keep the address as git has it; here a
  project id has to match as well. Without a remote it is the folder.
- **Where it is read** is the folder read last, then its main checkout, then the
  repository the command runs in.
- **Links** are not followed, a `.roady` that is one included.
- **Figures** name an initiative only when asked for by id, as for private tasks.
- **Export** is copying the file. No command does it, for initiatives as for
  private tasks.
