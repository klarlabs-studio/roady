# Roady — everything else

The README shows the core loop on purpose: capture intent, keep the agent on
it, prove the work done. This page lists what else Roady does in service of
that loop. Features outside it — billing, team rosters, org rollups, tracker
sync, chat notifications, debt scoring, forecasting, dashboards — were
removed; git history has them.

---

## Capturing intent

- `roady spec analyze docs/` walks a directory of markdown and emits a
  structured spec with source citations (`from docs/auth.md:14`). Every task
  downstream carries the citation.
- `roady capture` records features, requirements and tasks in one write, from
  a single task to a whole plan ([capture.md](capture.md)). `roady add`,
  `edit`, `split` and `move` do the same for one task at a time.
- `roady task history <id>` reads a task's history — created, edited
  (field by field), split, moved, started, checked, blocked — back from the
  event log.
- `roady decide` records a decision (context, choice, consequences) linked
  to goals, features or requirements; `roady next` shows the ones behind the
  active task, and `--supersedes` replaces an old one.
- `roady goal` keeps the roadmap: goals on now, next or later (or just
  ideas), shipped goals with their milestone, and what is out of scope.
  Features link to the goal they serve; `roady goal list` shows each goal's
  progress. Goals order work, so moving one never reopens the plan's approval.
  `roady goal render` writes ROADMAP.md from them, and drift reports a hand
  edit to that file.
- `roady plan import <file>` turns a plan an agent already wrote — Claude
  Code plan mode, Kiro `tasks.md`, a Codex ExecPlan, any markdown plan — into
  tasks ([plan-import.md](plan-import.md)).
- `roady plan generate --ai`, `roady plan smart-decompose`, `roady plan
  prioritize`, `roady spec explain`, `roady spec review` and `roady query`
  build prompts for your own model; roady runs no inference
  ([prompts.md](prompts.md)). Tasks written back that way are tagged
  `Origin=ai`.

## Projects and milestones

Projects are optional groups of tasks in the repository plan. Projects and
milestones get ids with eight random hex digits, prefixed with `project-`
or `milestone-`. Ids stay the same after a rename. Two projects can have
the same name.

| Command | What it does |
|---|---|
| `roady project add "Summer release" --status planned` | Add a project. Status is Backlog, Planned, In Progress, Completed or Canceled. |
| `roady project edit project-37c3a9c1 --target 2027-06-02` | Set fields. Use `--name` to rename. Both commands take `--description`, `--lead`, `--start`, `--target` and `--link`. |
| `roady project list` and `roady project show project-37c3a9c1` | See ids, names and progress. Both take `--json`. Show also lists the milestones and tasks. |
| `roady project milestone add project-37c3a9c1 "Review" --order 1` | Add a milestone. Use `--description` and `--target` to give details. |
| `roady project milestone edit milestone-b37a0001 --name "Final review"` | Change the name, description, target date or order. |
| `roady project milestone remove milestone-b37a0001` | Remove the milestone. Its tasks stay in the project. |

Both add commands print the new id on its own. Use `--json` for an object
with an `id` field.
Use `YYYY-MM-DD` for dates. An empty value clears an optional field.
Use `--project ID` and `--milestone ID` with `roady add` and `roady edit` to
assign a task. A milestone id alone assigns the task to its project too.
If you give both ids, the milestone must belong to that project.
`--milestone=` clears its milestone. `--project=` clears both.
Moving a task to another project clears its milestone unless you give a
milestone of the new project.
`roady split` gives each part the original task's project and milestone.
Assigning a task to a project, like changing a label, is outside the plan's approval.

`roady task list --milestone milestone-b37a0001` filters repository tasks
by milestone. Use `--project ID` to filter by project. An empty filter
matches tasks without that assignment. Private tasks cannot have assignments.

Progress counts done tasks out of all tasks that are not canceled. Work in
progress and in review counts as started. The repository's audit log records
ids and names as they were when each change happened. The first project
creates `projects.json` beside the plan. [Merging](merging.md) covers this file.

## Project updates

An update says how a project is going: On track, At risk or Off track, and a
text.

    roady project update project-37c3a9c1 --health at-risk -m "The import waits for a review."

**The text is written into the repository**, in `.roady/events.jsonl`. In a
public repository everybody can read it. The text has at most 4000 characters,
and no control characters.

- **An update is never edited.** To correct one, post a new one.
- **Health comes only from an update.** A project without one reads "no
  update". `project list` and `project show` give the age of the newest, and
  show also lists the earlier ones. Both take `--json`.
- **Who and when are recorded**, and for an agent its name. A session is shown
  when the caller named one (`ROADY_SESSION_ID`, or `session_id` over MCP), and
  only in `--json`.
- **roady adds what happened since the last update**, or since the project was
  added: tasks done, added to the project and canceled, and start and target
  dates that changed. It reads them from the audit log when the update is
  posted, for the tasks the project has then. They stay as they were. They
  cover the log up to one moment, `until`, and the next update starts there. A
  task finished while an update is being posted is in that one or the next.
- **What the log cannot say is unknown**, with the reason, and never 0. This
  happens when the log is missing or started later than the project, or when a
  task was finished in another worktree, which has a log of its own.
- **Private tasks are never part of it.** They cannot be in a project.
- **Two branches can both post.** A merge keeps both, and the later time is the
  newest. If git stops on `events.jsonl`, run `roady git resolve`.

## Initiatives

An initiative collects projects from several repositories and says how they are
going. It is optional. You pick its projects by hand; it never holds tasks.

    roady initiative add "Summer release" --status active      # prints its id
    roady -C ~/code/server initiative edit initiative-9c1d0a7e --add-project project-37c3a9c1
    roady -C ~/code/app    initiative edit initiative-9c1d0a7e --add-project project-5a0b22f4
    roady initiative update initiative-9c1d0a7e --health at-risk -m "The app waits for the server."
    roady initiative show initiative-9c1d0a7e

| Command | What it does |
|---|---|
| `roady initiative add NAME --status STATUS` | Add one. Status is Proposed, Planned, Active, Completed or Canceled. `--description`, `--owner` and `--target YYYY-MM-DD` give details. `--json` prints an object with the `id`. |
| `roady initiative edit ID` | Change the same fields, and `--name`. An empty value clears an optional one. |
| `roady initiative edit ID --add-project PROJECT-ID` | Put a project of this repository into it; `-C` names another repository. |
| `roady initiative edit ID --remove-project PROJECT-ID` | Take it out. The repository need not be there. |
| `roady initiative list` and `roady initiative show ID` | Health, progress and projects. Both take `--json`. |
| `roady initiative update ID --health on-track\|at-risk\|off-track -m TEXT` | Say how it is going. |

These commands work in any folder.

**Initiatives stay on this computer.** They are in one file in your data
directory, `roady/private/initiatives.json` under `XDG_DATA_HOME` (without it,
`~/.local/share`; on Windows, `LOCALAPPDATA`), beside your
[private tasks](private-tasks.md) and readable only by you. Nothing is written
into a repository: no file under `.roady`, no audit entry and no commit
suggestion names an initiative. The file is not synced and there is no command
to export it; copy it to back it up or to move it. Releases up to 0.33.1 leave
it alone.

**Health and progress.** An initiative's health comes from its newest update;
without one it reads "no update". Beside it are each project's own health, from
the project's newest update, and progress. The totals add up the projects that
can be read.

**Updates.** An update is never edited. roady adds what happened in each project
since the last update that could read it, or since the project was added: tasks
done, added and canceled, and dates moved, from the project's audit log. What it
cannot say is unknown, with the reason. Projects with nothing new are named in
one line. Of two updates posted at once, the second starts where the first
ended.

**How a repository is found.** A project is known by its repository's remote and
its id. roady reads the checkout on this computer. It fetches nothing, runs no
command there and writes nothing.

- The ssh and https forms of one address are one repository. A user name or
  password in the address is dropped: it is neither stored nor shown.
- roady remembers the folder it read last. If the folder moved, run
  `roady initiative show` inside the new one, or add the project again.
- With two clones, the one you added the project from counts. Adding it again
  from the other switches.
- Another folder takes the place of the remembered one only when that is gone or
  holds another repository. A clone that cannot be read for a while, say with a
  damaged plan, stays the chosen one and reads "not readable".
- A project added from a linked worktree is read from the main checkout once
  the worktree is gone.
- Without a remote the project is known by its folder. After moving it, add the
  project again.
- If the repository's remote changed, add the project again from the same
  folder. It stays the same project, and nothing told before is told again.
- Forks have the same project ids. To take one out, name it with `-C`.

**A project that cannot be read** is shown by name with "not readable here, last
read on DATE". Its old health and progress are not shown, it is in no total,
and the totals say how many are missing. That is so when the folder is gone,
holds another repository, or its plan files are damaged, too large (16 MiB, the
audit log 64 MiB) or links. A `.roady` that is itself a link is not followed.

## Adopt separate plans

Run `roady project adopt --dry-run` from the repository root to preview the
move. Pass names to select particular folders, or leave names out to adopt every
separate plan. When plans depend on one another, adopt them together. Add
`--json` for the preview and ID mappings as JSON. Run the command without
`--dry-run` to apply the move.

Adoption requires committed `.roady` files and a repository with one worktree.
Finish any merge first. Each separate plan becomes a project named after its
title. Adoption brings in goals, features, requirements, tasks, execution state
and audit history. If an ID conflicts, the incoming item gets a new ID and
its references follow it. The preview reports the approval outcome and names
any differing policy. The repository policy applies after the move. Adoption
refuses a separate plan with private tasks, and one with files roady does not
know or git does not have. After adoption, use `roady audit verify` to check the
combined history. Review the changes before committing.

An altered log blocks adoption. Use `--keep-log-gaps` to move an old log with
missing entries or unhashed entries that have IDs. `roady audit verify` still
reports those findings after the move.

## Status figures

`roady status --figures --json` (over MCP, `roady_status` with
`figures: true`) reads the repository plan and returns
format 1. It works with or without projects. Use `--project ID` to select a
project or `--project=` for unassigned tasks. `--label` and `--status` match
current tasks and narrow the counts, dates and pace that come from those
tasks. Project names, planned dates and recorded project completions still
describe the whole project.

- `--by week` is the default. Weeks start on Monday in the computer's time
  zone. Set the same named `TZ` on each computer to get the same day and week
  boundaries everywhere. The report names the zone or gives its offset at
  `as_of`. An unrecognized `TZ` returns an error. Use `--by day` for calendar
  days. `--since YYYY-MM-DD` starts the period on that date, inclusive, even
  when its first bucket starts earlier. The period runs through `as_of` and
  shows empty buckets. By default it starts
  at the earliest counted event, or at the start of the current bucket if
  there are no counted events. The period applies to the buckets. A future
  `--since` date returns an error.
- Counts use the current plan and assignments. A deleted task contributes
  nothing, even when its events are still in the log. A split leaves its
  original task in the plan and adds each part once. Moving a task assigns its
  figures to its current project and milestone. Canceled tasks appear in
  the status counts and task list. Their starts, additions and completions
  are excluded from project and milestone start dates, period totals and pace.
- The task's start is its first recorded start. Submitting for review is
  still open work. A reopen or return clears the old completion date.
  For a task currently done, its last recorded completion after that supplies
  the date for the period totals and pace. A completion with the same timestamp
  as a clearing event earns no count. When an ID was created again, the most
  recent recorded creation starts its history for these figures. An older
  start or finish then belongs to the previous task.
- Project and milestone `first_started` is the earliest recorded start
  among their selected tasks that are not canceled. A project's
  `completed` is the recorded change to Completed that is still in effect.
  Milestones have a target and order. Their status, planned start, and
  completion are unknown until there is a record of them.
- Bucket counts are counts of recorded dates. Missing creation dates and
  missing completions for done tasks stay `null` with reasons in `unknown`.
  An unassigned project or milestone and the completion of an open or
  canceled task are known absences and appear as `null`. Open task
  `age_hours` is elapsed time from recorded creation to `as_of`. Pace uses
  elapsed hours from the first start to the last completion, including
  interruptions, for current done tasks with both dates in order. The
  slowest tenth gives the shortest duration among the slowest 10 percent of
  that sample, rounding the group size up. It takes at least ten samples.
- Pass `--private-task ID` once for each private task to include. Only those
  tasks can appear or contribute to the figures, and `private_included`
  says whether any matched. Dependencies on other private tasks stay hidden.
- `commit` is the checkout's short commit ID. `uncommitted` covers staged,
  unstaged and untracked changes that Git sees under `.roady` in the
  checkout. Shared execution state and private files can live outside it.
  The command reads the working files as they are and can see changes made
  during the read.

Each project has its newest update as `update`, and its age in
`update_age_hours`. Without one both are `null` with the reason "no update".
`initiatives` is `null` unless you ask for one by id with `--initiative ID`
(repeatable), so that the figures of a repository name none by themselves. Each
has its newest update, and for every project that can be read the same figures
under `projects`: `project`, `tasks`, `period`, `start_to_done` and `unknown`.
The others are under `not_readable` and in no figure. `--project`, `--label`,
`--status` and `--public` cannot be used with it.
Unrecognized audit entries are skipped. A malformed line returns an error
with its line number. [Figures format](adr/0005-projects-and-initiatives.md#figures)

## Keeping the agent on the plan

- `roady next` — the current task, why it exists, what done means, what it
  unblocks. `roady setup <agent>` injects it at session start (and after
  compaction where the agent allows), imports approved plan-mode plans, and
  refuses ROADMAP/TODO/plan markdown files ([mcp-integration.md](mcp-integration.md)).
- `roady task dispatch` hands a ready task to a subagent with its intent and
  completion contract.
- Task owners and `max_wip_per_owner` keep parallel agents off each other's
  work; `roady task mine` lists yours.
- Starting a task claims it with a lease (`claim_lease` in `policy.yaml`,
  default `2h`, `off` to disable). Of two agents starting the same task at
  once exactly one gets it — the state file is written under a lock, even
  across processes. `roady next` renews the claims you hold, and so does
  the write-guard hook each time the agent writes a file — so an agent at
  work keeps its claim without thinking about it; `roady task renew` does it
  explicitly. A claim nobody renews lapses: the task goes back to
  pending and `task.claim_expired` is recorded, so a crashed agent does not
  hold work forever.
- Agents in separate git worktrees share one execution state: in a git
  repository it lives in the common git directory (`.git/roady/`), so a
  claim or completion in one worktree is seen by the others at once.
  `.roady/state.json` in each checkout is a mirror for commits and review,
  with the states of the tasks in that checkout's plan only;
  a fresh clone starts from it, and `roady state rebuild` reconstructs it
  from the committed event log. `shared_state: false` in `policy.yaml` keeps
  state per checkout ([rfcs/0002-shared-execution-state.md](rfcs/0002-shared-execution-state.md)).

## Proving it done

- Acceptance checks on requirements and tasks; `roady task check` runs them
  and records the result; `verify` re-runs them and refuses on failure
  ([acceptance-checks.md](acceptance-checks.md)).
- `verify_requires_evidence` in `policy.yaml`: a task is verified only with a
  passing check and a linked commit, unless a person overrides it on the
  record.
- `roady task block <id> --reason spec-conflict|cannot-complete -e "<why>"`
  is an agent's honest exit from work it cannot do as specified: a person
  decides, and status, the brief and drift show it until then.
- `roady drift detect --checks` re-runs the acceptance checks of verified
  tasks and reports one that fails now as a regression, with the commit it
  last passed at.
- `roady drift detect` / `explain` / `accept` — intent, plan, code and policy
  drift; `roady drift semantic` builds the prompt for judging whether an
  implementation still means what its requirement says.
- Hash-chained `events.jsonl`; `roady audit verify` checks the chain against
  the committed baseline, and `roady audit trail` produces the evidence for a
  task, agent or session ([audit-grc.md](audit-grc.md)).

## Is it working?

`roady stats` computes three numbers from the local event log (nothing
leaves the machine):

- **Plans captured automatically** — plans agents wrote that the
  plan-approved hook imported, of all plan imports.
- **Verified with a passing check** — verified tasks whose latest
  verification ran a passing acceptance check.
- **Sessions resumed the right task** — sessions that began with work in
  progress and touched that work first. Only sessions that span a
  conversation count: an MCP server process, or a CLI session named with
  `ROADY_SESSION_ID`; a CLI session minted per command is not a resumption.

Over MCP: `roady_status` with `stats: true`.

## Setup and maintenance

- `roady completion bash|zsh|fish|powershell`
- `roady config wizard` — interactive `policy.yaml` setup
- `roady doctor` — health check of the project files and audit chain; `--fix`
  repairs what changes no intent (tasks that name their feature by title)
- `roady state rebuild` — recover state from the event log

## MCP

```bash
roady mcp                               # stdio (default)
roady mcp --transport http --addr :8080
roady mcp --transport ws   --addr :8080
```

One tool per CLI noun, the verbs as actions, so an agent can do anything the
CLI can. Decisions — plan approve/reject/prune, drift accept, spec
lock/import/analyze, state rebuild — run only after the user confirms them in
their client. See [mcp-guide.md](mcp-guide.md).

## Architecture

- `pkg/domain/` — pure business logic, no I/O.
- `pkg/application/` — use-case services.
- `internal/infrastructure/` — CLI, MCP server, hooks, wiring.
- `pkg/storage/` — file repository over `.roady/`.
- `evals/` — regression corpus over the planning pipeline.

Stack: `cobra`, `mcp-go`, `statekit`, `fortify`. See `docs/ddd-*.md` for the
architecture write-up.
