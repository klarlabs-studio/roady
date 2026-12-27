# ADR 0005: Projects, milestones and initiatives, for those who want them

- Status: proposed, 2026-12-27. Nothing is built.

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

**1. Who keeps the word "project"?** The new one. Today `--project`/`-P`,
`ROADY_PROJECT` and the MCP field `project` name a sibling project under
`.roady/projects/`. That becomes a **workspace**: `--workspace`/`-W`,
`ROADY_WORKSPACE`, `workspace`. The directory keeps its name.

A flag that changes its meaning can write to the wrong place. So `--project`
with the name of a workspace is refused and names `--workspace`, and the old
variable is refused when set. The MCP schema becomes 7.0.0. The other way round,
a second word for Linear's project, breaks nothing but has to be explained
forever.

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

```json
{
  "format": 1,
  "projects": {
    "release-1": {"name":"Release 1","status":"in_progress","target":"2027-02-01"}
  },
  "milestones": {
    "release-1/beta": {"name":"Beta","order":1}
  },
  "tasks": {
    "task-crash": {"project":"release-1","milestone":"beta"}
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

Updates on projects are entries in the audit log. It is append-only, says who and
when, and both sides survive a merge. An update in a public repository is
public. Updates on initiatives stay in the user's store.

## Commands

| | CLI | MCP |
|---|---|---|
| Projects | `roady project add / edit / list / show` | `roady_project` |
| Milestones | `roady project milestone add / edit / remove` | the same tool |
| On a task | `roady add`, `edit`, `task list` with `--project`, `--milestone` | fields `project`, `milestone` |
| Updates | `roady project update ID --health at-risk -m "…"` | `roady_project` `update` |
| Initiatives | `roady initiative add / edit / list / show / update` | `roady_initiative` |

## Consequences

- `CLAUDE.md` says what does not serve capture, keep or prove was removed, teams
  and dashboards among it. Projects serve capture. Initiatives report across
  repositories, which is new, so that rule has to be widened on purpose.
- Renaming `--project` breaks scripts and MCP clients that use sibling projects.
- Initiatives exist on one computer. The export is the backup and the way to move.

## Order of work

1. The rename to workspace.
2. Projects and milestones, before the import from GitHub issues, so that it
   writes milestones once and correctly.
3. The import.
4. Updates on projects.
5. Initiatives, after the store for private tasks exists.

## To decide

1. The new project gets the word, and today's sibling project becomes
   "workspace"?
2. A GitHub milestone becomes a project?
3. Projects and milestones before the import, although that delays it?
4. Widen the product rule in `CLAUDE.md` for initiatives?
