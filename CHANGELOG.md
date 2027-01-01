# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- **`roady version` and `roady doctor` say when a newer release is out**
  ([#177](https://github.com/klarlabs-studio/roady/issues/177)), and when a
  release in between fixes a security problem. At most once a day, only for a
  person at a terminal, never in CI, a git hook or the MCP server; only public
  release data is asked, and nothing about you is sent.
  `ROADY_UPDATE_CHECK=off` or `update_check: false` in your own config switches
  it off. `roady version` is new; `--version` is unchanged.

### Fixed

- The committed `.roady/state.json` has the states of the tasks in that
  checkout's plan only. Before, a write copied the whole shared state into it,
  ids of other worktrees' tasks included. The next write takes such leftovers
  out and says so once; the state the worktrees share keeps everything, also
  through `roady plan prune` and `roady git resolve`.

## [0.34.0] - 2026-12-31

### Added

- Every place that shows a task shows its title beside its id, and the commit
  roady suggests says both: `Fix the login [roady:task-7c1e09ab]`. JSON and
  MCP answers have the title in a field of its own. A title that comes from an
  issue says so beside the id.
- `roady drift detect` names a requirement that two tasks were made from, as
  two branches that both generate the plan can do.
- **Project updates.** `roady project update ID --health on-track|at-risk|off-track
  -m "…"` says how a project is going. roady adds the tasks done, added and
  canceled and the dates moved since the last update, from the audit log.
  `project list`, `project show` and the figures give the newest update and its
  age. The text is written into the repository. Releases up to 0.33.1 keep the
  new audit entries and verify them. [Project updates](docs/advanced.md#project-updates)
- **Initiatives.** `roady initiative add`, `edit`, `list`, `show` and `update`
  collect projects from several repositories and say how they are going, over
  MCP with `roady_initiative`. They are kept in your data directory, readable
  only by you, and no repository is told of them. roady reads the other
  checkouts on this computer and fetches nothing; one it cannot read is shown
  as such and left out of the totals. `roady status --figures --json
  --initiative ID` adds an initiative's figures. [Initiatives](docs/advanced.md#initiatives)
- `roady_status` with `figures: true` gives the figures over MCP, the same
  answer as `roady status --figures --json`. It lists at most 500 tasks and says
  how many it leaves out. [MCP guide](docs/mcp-guide.md#figures)
- The MCP tool `roady_project` adds, edits, lists and shows projects and their
  milestones, and posts updates. Tasks in `roady_capture` take `project_id` and
  `milestone_id`.
- MCP calls that write refuse an `actor`, `agent`, `owner` or `session_id` with
  a private task id or control characters, since these go into the audit log.
- `roady status --figures --json` reports recorded task and project dates,
  counts and pace, with reasons for unknown values.
  [Status figures](docs/advanced.md#status-figures)
- **Projects and milestones on the command line.** `roady project` creates
  and lists projects, manages milestones and shows how many tasks are done
  or started. Both add commands return a stable random id, with `--json`
  for JSON output. Assign tasks with `roady add` or `roady edit` and filter
  `roady task list` with `--project ID` or `--milestone ID`. A milestone id
  on its own identifies its project. Parts of a split
  task inherit its assignment. Private tasks cannot be assigned.
  The first project creates `.roady/projects.json`,
  which `roady git resolve` can merge.
  [Project commands](docs/advanced.md#projects-and-milestones)

### Changed

- **A new task gets a random id**, `task-` and eight hex digits, however it is
  made; its title is its name. Tasks you have keep their ids, and every command
  takes old and new ones. In `roady capture` the `id` of a new task is a name
  inside that document, for `depends_on`; the answer says which id it got. A
  title that a task already has is that task, so sending the document again
  adds nothing. [Task ids](docs/capture.md#task-ids)
- **One plan per repository.** Projects and milestones group tasks inside
  the repository plan. Run `roady project adopt --dry-run` to preview moving
  separate plans from 0.33.1. Run `roady project adopt` to apply the move.
  A log that already lacks entries moves only with `--keep-log-gaps`, and
  `roady audit verify` goes on reporting them.
  The old CLI selectors `--project NAME` and `-P`, the `ROADY_PROJECT`
  environment variable and the MCP `project` field report migration
  guidance. [MCP schema 7.0.0](docs/mcp-schema-changelog.md#v700--one-plan-per-repository)

### Fixed

- The audit log is written under a lock. Two programs could write to it at the
  same time.
- A title given to `roady add`, a capture or a split never means a task that
  was imported from an issue, and `roady status` and `plan generate` show ids.
- A dry run and a refused capture, add or split show no id that was not
  written.
- A capture finds the task of a feature without requirements when a
  requirement waits for that feature, as `plan generate` does.
- A capture or `roady add` that names a private task the plan does not have, in
  `id`, `depends_on` or the project assignment, is refused.
- A captured `task-<requirement>` for a requirement without a task becomes that
  requirement's task, so `plan generate` makes no second one.
- `roady plan generate` keeps the order of the tasks that do not come from the
  spec; it shuffled them.
- A change that loosens the check of started work is refused when the plan
  cannot be read, and looks at every task of the requirement.

### What changes for you

- `roady add --id` can name a task in the plan, not a new one. A script that
  used it, or that guessed an id from a title or a requirement, has to read the
  id from the answer (`--json`).
- Once a project has a new task made from a requirement, a feature or a plan
  file, releases 0.32.0 to 0.33.1 refuse its `tasks.json`. Releases up to 0.31.1
  do not read the file and would add such tasks a second time. Update them.

## [0.33.1] - 2026-12-30

### Changed

- `roady git sync` completes a task only when its marked commit is merged into
  the default branch, not only for a task in review. Unmerged work is linked and
  the task stays as it is. A repository without a remote names its branch:
  `git config roady.defaultBranch main`.
- In an agent session the command line records the agent, not the person of the
  git config. A claim taken before under that person's name needs
  `ROADY_USER` set to it, or `--override`, to complete.
- `roady status` shows no version after the project's name; `--json` keeps
  `version`, the field of `spec.yaml`.

### Fixed

- A reopened task is not completed again by the mark of the work that was
  reopened.
- Over MCP, a call that names nobody is recorded as `ROADY_USER` where it is
  set, else `ai-agent`.
- `roady status` shows no priority where nobody chose one (it said `medium`),
  and with a spec and no plan it names every way to a plan.

## [0.33.0] - 2026-12-29

### Added

- A state for finished work that waits to be read (#190): `roady task submit`,
  `complete` and `return`, shown as `in_review` (MCP schema 6.2.0). `roady git
  sync` completes such a task only when its marked commit is merged into the
  default branch. See [Waiting for review](docs/coordination.md#waiting-for-review).

### Fixed

- The last holder of a claim that ran out can `complete` or `submit` the task
  in one step while nobody else has claimed or moved it since (#189). Claims
  nobody works on still end.

- `roady git sync` reads a `[roady:<task>]` mark on a line of its own in the
  commit body, also after a squash merge (#188). A mark it finds but does not
  count, because it is quoted or in a revert, is named with the commit and the
  reason instead of "No markers found". Reverts inside a squash merge, and a
  mark in backticks, no longer complete or claim anything.

## [0.32.0] - 2026-12-28

**Scripts and MCP clients that read the status of a task have to change.** The
JSON of `roady status` and `roady task list`, and MCP (schema 6.1.0), use new
words:

| Before | Now |
|---|---|
| `"status": "pending"` | `"todo"`, or `"triage"` or `"backlog"` |
| `"status": "blocked"` | the task's status, with `"blocked": true` |
| `"status": "verified"` | `"done"`, with `"verified": true` |
| `counts.pending` | `counts.todo`, `counts.triage` and `counts.backlog` |
| `counts.done` without the verified tasks | `counts.done` with them |
| `counts.blocked`: blocked by hand | also tasks that wait for another task |

In the JSON of `roady task list` the fields are called `Status`, `IsBlocked` and
`Verified`. `"in_progress"` stays. `pending`, `blocked` and `verified` still work
as values of `--status`, but `--status done` now lists verified and accepted
tasks too; `--status unverified` lists what awaits verification.

**A script that adds a task and starts it** has to accept it in between: `roady
add "Crash" --priority high --label bug --accept`.

**Upgrading needs no step, and there is a way back.** Labels and triage lie in a
new file, `.roady/tasks.json`; `plan.json` and `state.json` keep their form, and
0.30.1 and 0.31.1 read them. An older roady does not show labels, triage and
private tasks, shows a task in triage as blocked, and starts plain tasks only
once the plan is approved. It leaves `tasks.json` alone, so labels and triage are
there again after the next upgrade. Use one version in all worktrees of a
repository. If a file in `.roady` is a link, replace it with the file before you
upgrade.

### Added

- **Triage and fixed statuses.** A task is in Triage, Backlog, Todo, In
  Progress, Done or Canceled; blocked, verified and accepted are flags. Every
  new task starts in Triage, and nobody can start it until someone accepts it
  with a priority and a label of the group Type. `roady triage` lists what
  waits and accepts, declines or snoozes; `roady add --accept` does it in one
  call; the MCP tool is `roady_triage`. Tasks from
  requirements, from a feature captured with them and from imported plan files
  are decided by the plan's approval instead. Tasks from before are in Todo
  ([docs/capture.md](docs/capture.md#triage)).
- **Labels on tasks, in groups.** `roady label` defines them; a task has at
  most one label of a group. Every project starts with the group Type (Bug,
  Feature, Improvement, Maintenance, Security). Set them with `--label`,
  `--add-label` and `--drop-label` on `roady add` and `roady edit`, or `labels`
  in a capture; filter `roady task list` and `roady status` with `--label` and
  `--no-label`. An unknown label is refused with the nearest known one. The new
  MCP tool `roady_label` and new fields on `roady_capture`, `roady_task` and
  `roady_status` do the same. Labels do not reopen the plan's approval. They
  are stored in `.roady/tasks.json`, so an older roady that rewrites the plan
  cannot lose them ([ADR 0004](docs/adr/0004-tasks-and-labels.md)).
- **Private tasks.** `roady add --private` keeps a task in your data directory,
  where git never sees it. `roady task …`, `roady edit` and `roady triage` take
  its id. `roady status`, `next`, `triage` and `task list` show it, marked
  `(private)`; `--json` leaves it out unless `--private` is given
  ([docs/private-tasks.md](docs/private-tasks.md)).
- **`roady import github`** adds the open issues of a GitHub repository as tasks,
  with priority, type, labels and link. Running it again changes nothing on
  tasks that are there. The text of an issue never becomes a check or a
  dependency, and agents get it as a quotation. Issues of a repository that is
  not public go only into that repository, or to `--private`
  ([docs/import-github.md](docs/import-github.md)).
- **`roady issues close`** shows the GitHub issues whose tasks are verified or
  accepted. `--apply` asks and closes them
  ([docs/import-github.md](docs/import-github.md)).
- **`roady task list --status open`** lists everything not done yet.
- **`roady git resolve`** merges `plan.json`, `tasks.json`, `state.json` and
  `events.jsonl` after a git merge, rebase or cherry-pick stopped on them, by
  task and field instead of by line. What both sides changed differently is
  listed and nothing is written until `--prefer ours|theirs` settles it. The
  MCP tool `roady_git` has the same as action `resolve`
  ([docs/merging.md](docs/merging.md)).
- **`roady capture FILE`** reads the file, like `--file FILE`; `-` is stdin.

### Changed

- **The files in `.roady` have to be ordinary files.** When one is a link,
  every command names it and stops.
- **Commands refuse arguments they do not take.** 30 commands dropped them
  without a word; `roady mcp <path>` for one served another project than the
  one named.
- **MCP schema 6.1.0** ([changelog](docs/mcp-schema-changelog.md)); `pkg/sdk`
  follows.
- **A task counts as blocked while one it depends on is open**, not only when
  someone blocked it by hand.
- **Plain tasks need no plan approval.** It covers tasks from the spec only.
  Drift no longer reports plain tasks as `UNPLANNED`.
- **`roady plan generate` refuses a feature without an id** and names it.
- **The label group Type can no longer be renamed or removed.** Its labels can.
- **roady refuses to write `private-` followed by eight hex digits** into a file
  under `.roady`. That is the form of the ids of private tasks, which must not
  reach git.

### Removed

- **`PlanService.UpdatePlan` and `ReconcilePlan`** of the Go package
  `pkg/application`. No command and no MCP tool used them since plans are
  written back with a capture; use `CaptureService.Capture`. `roady plan
  generate` works as before.

### Fixed

- **A project in a folder whose name starts with two dots** shares its state with
  the other worktrees, like every other project.
- **With `-C`, drift and dependencies on another project look around the
  project**, no longer around the current folder. The same holds for MCP. In the
  Go package `storage.NewCodebaseInspector` takes the project's folder.
- **A commit named `Revert "…"` completes no task** in `roady git sync`. Its
  subject repeats the marker of the work it takes back.
- **`roady git sync`, `suggest` and `link` read the project's commits** with
  `-C`, no longer those of the current folder. The same holds for MCP. In the Go
  package `application.NewGitService` takes the project's folder.
- **`roady status` lists tasks by priority again**, high before medium before
  low. It compared the words, so high came last.
- **`--limit` keeps the important tasks.** `roady status`, `roady task list` and
  MCP cut the list in the order of the plan. Now they sort it first, by status
  and priority, and `roady status` counts what matches, not what it shows.
- **`roady capture` no longer waits for ever.** It ignored a file named
  without `--file` and read stdin instead. On a terminal it now says what to
  type, and otherwise it gives up when nothing arrives on stdin within a
  minute. `roady capture -` waits as long as it takes.
- **A misspelt filter value is refused**, not ignored: `roady status --status`
  and `--priority`, the same filters of the MCP tool `roady_status`, and
  `roady drift detect --output`. `roady status --status pendign` listed every
  task.
- **A capture no longer accepts drift.** After an edit of `spec.yaml` by hand,
  adding any task or goal replaced the spec lock, so the edit stopped being
  reported without anyone accepting it. The lock now stays until `roady drift
  accept`.
- **`roady split` never writes into a task that exists.** A part whose id
  another task holds gets its own id, and splitting a task the same way twice
  is refused with the reason.
- **`roady git sync` finds the markers of a squash merge.** GitHub and
  `git merge --squash` move the subjects of the branch's commits into the body
  of one commit, where sync, drift and `roady git suggest` did not look: none
  of the branch's tasks was completed. A marker in the text of an ordinary
  commit still claims nothing.
- **`roady goal render` says when the roadmap's folder is missing**, and two
  renders at the same moment no longer get in each other's way.

## [0.31.1] - 2026-12-28

### Fixed

- **A lock is not taken through a link**, and the event log, the policy and
  saved plans are not written through one.
- **`roady goal render` keeps the roadmap in the project.** `roadmap:` in
  `.roady/policy.yaml` no longer names a file outside it or in `.git`, also
  not through a link; `--out` still writes anywhere.

## [0.31.0] - 2026-12-26

Several agents and people can now write to one project on the same machine
without losing each other's work, and "verified" always refers to the
requirement as it reads today.

This is 0.31.0 and not 0.30.2 because the licence changes from MIT to
Apache-2.0, which should not hide in a patch number.

**Before you upgrade:** let every agent and terminal that uses a project run
the same version. An older roady does not take the new locks
([ADR 0001](docs/adr/0001-file-locking.md)). If roady then reports a spec
change you made by hand earlier, adopt it with `roady drift accept`.

### Fixed

- **No silent loss on concurrent plan and spec writes (G1).** Parallel
  captures all reported success while `plan.json` kept 5–9 of 12. Plan writes
  now check a version and replace the file atomically. A capture holds one
  intent lock from load to save and re-runs on a conflict; spec writes are
  atomic.
- **Locks are kernel advisory locks** (`flock` / `LockFileEx`). A holder
  working longer than 30 s no longer loses its lock, and two waiters can no
  longer both break a stale one ([ADR 0001](docs/adr/0001-file-locking.md)).
- **`state rebuild` restores what statuses rest on (G2).** It now restores
  check runs, evidence, block reasons, released claims and start/finish
  times, so a rebuilt task is never verified without evidence.
- **A missing state file is reported (G10).** With task history in the log
  and no `state.json`, commands no longer show every task as pending. They
  fail and name `roady state rebuild`, and writes are refused until it runs.
- **Spec hash v2 (G3).** It covers titles, priority and `depends_on`, in an
  unambiguous encoding. Intent-drift findings name the changed spec, feature
  or requirement and the fields that moved. Hand edits that the old hash
  missed are reported once and say so; adopt them with `roady drift accept`
  ([ADR 0002](docs/adr/0002-spec-hash-v2.md)).
- **Verification is tied to the intent it proved (G4).** Verify records the
  requirement's revision. When the requirement changes, drift reports
  `STALE_VERIFICATION` (high).
- **Claims mean ownership (G5, G6).** Only the live holder completes, blocks
  or stops a claimed task; a person can `--override "<reason>"`, which is
  audited. A claim is held by a name, so a restarted agent (or the next CLI
  invocation) renews its own claim. Agents that give no name over MCP stay
  apart by session ([ADR 0003](docs/adr/0003-claim-ownership.md)).
- **Roady says where coordination ends (G11).** `task start` and the brief
  note when claims are not shared with other checkouts, clones or machines
  ([docs/coordination.md](docs/coordination.md)).

### Changed

- **The licence is now Apache-2.0 instead of MIT.** You may still use, change and
  sell it freely; new are an explicit patent grant and that changed files must
  say so. Releases published under MIT keep that licence.
- Two agents run under the same name are now one claim holder. Give parallel
  agents distinct names (`ROADY_USER`, MCP `actor`).
- `plan.json` carries a `version` field. Intent-drift issue IDs are
  `intent-drift-<kind>-<id>`, and spec hashes are prefixed `v2:`.

### Added

- `roady task complete`, `block` and `stop` take `--override "<reason>"`, so a
  person can act on a task that someone else has claimed.

### Security

- Built with Go 1.26.12 and `golang.org/x/net` 0.64.0, which fix GO-2026-7052,
  -7051, -7049, -7039, -7037 and -6859.

## [0.30.1] - 2026-12-06

### Fixed

- `--project` (and `ROADY_PROJECT`) now applies to every CLI command. `goal
  add`, `add`, `capture`, `plan import`, task transitions and others wrote the
  root project's spec, plan, state and audit log while `status -P` read the
  selected sub-project (#154, #155).

### Fixed

- `--project` / `ROADY_PROJECT` now selects the sub-project for every CLI
  command. The `goal` commands, `decide`, `add`, `edit`, `split`, `move`,
  `capture`, `plan import`, `spec add`/`import`/`lock`/`validate`/`analyze`,
  the task transitions, `task check`/`history`/`renew`, `next`, `stats`,
  `policy check`, `audit verify`, `doctor`, `config wizard` and the agent
  hooks used to read and write the root project instead, so captures landed
  in the root plan, spec and audit log. `status -P <name>` now checks the
  sub-project's own spec and plan, and it names that project's audit log
  (#154).

## [0.30.0] - 2026-12-03

### Added

- Set task due dates in the CLI and MCP, then filter and sort tasks by deadline
  (#151).
- Defer work that blocks a milestone by rewiring dependencies with
  `roady capture --reason` or the MCP capture tool. The reason is recorded in
  the decision log (#144).

### Fixed

- MCP approval requests time out with a CLI fallback when the client does
  not answer (#149).

### Security

- Update website dependencies and standardize the full-repository and
  changed-file scans on the official Nox action (#134, #135, #150).

## [0.29.1] - 2026-11-24

A dependency security fix, and the Homebrew cask stops warning on every
`brew` command.

### Security

- Bump `github.com/gorilla/websocket` from v1.5.3 to
  v1.5.4-0.20240701034025-d67f41855da4 for GO-2026-6278 (#147).

### Fixed

- The Homebrew cask removes the Gatekeeper quarantine with declarative
  `postflight_steps` instead of a raw Ruby `postflight` block, which
  Homebrew deprecated: every `brew` command printed a deprecation warning
  for the cask (#146).

## [0.29.0] - 2026-11-21

Gated decisions reach the user over MCP again, and plan import reads the
plans people write without dropping their checklists or committing where they
were imported from.

### Fixed

- Approving a plan, accepting drift and the other gated decisions now reach
  the user over MCP. roady 0.28.0 was built with go.klarlabs.de/mcp v1.28.2,
  which wrote an `input_required` result's `inputRequests` as an array;
  the 2026-07-28 spec requires an object keyed by request id, and Claude Code
  rejected the result as carrying "neither inputRequests nor requestState",
  so the confirmation never appeared (#137). The dependency is now v1.30.1,
  and an end-to-end test drives the built binary through ask, accept and
  decline on the wire.
- `roady plan import` reads a checklist grouped under sub-headings. A section
  was its nearest heading only, so `### Docs` under `## Tasks` was not a
  steps section and every item in it was dropped, while a bulleted list
  under `## Milestones` elsewhere was imported instead: a 28-task plan came
  in as 3 tasks (#138). A sub-heading now belongs to the section it sits in
  (a narrative one such as `### Notes` stays narrative), and a plan that
  marks its steps as `- [ ]` items imports those, not the plain bullets
  beside them. The plain items left out are counted, on the CLI and as
  `skipped_bullets` over MCP, instead of disappearing silently.
- `roady plan import` no longer writes where a plan was imported from on your
  machine into committed files. A plan outside the project was cited by its
  absolute path, in the feature's description (spec.yaml) and each task's
  source (plan.json), naming the home directory or a session's temp
  directory (#139). It is now cited relative to the project, as `~/...` under
  the home directory, or by file name. Re-importing a plan whose feature
  exists no longer rewrites that feature's description: the "Imported from"
  line is provenance, and rewriting it reset plan approval for a path-only
  change.

## [0.28.0] - 2026-09-28

Roady describes work done before or outside it: planned work committed
without markers, roadmaps organised by phase, and accepted tasks in the
listing agents read first.

### Added

- `roady git suggest` lists commits since the plan was last updated that no
  task claims, each with the task whose id and title share most words with
  its subject; `roady git link <commit> <task>` records a commit as a task's
  evidence. Staleness drift now counts only commits no task claims — by a
  `[roady:<task>]` marker or as linked evidence — and says how many others
  are linked. On mcp-go, whose planned work was committed without markers,
  drift called the plan 71 commits behind. MCP `roady_git` gains `suggest`
  and `link`.
- `roady goal import` reads roadmaps organised by something other than
  horizons. `--section "Phase 5=now"` reads a section as a horizon;
  `--section-goal "Phase=shipped"` makes each matching section one goal,
  titled by its heading with a trailing `(v1.2)` as its milestone. Found on
  mcp-go, whose phase roadmap now imports as five shipped goals. MCP
  `roady_goal` `import` takes `sections` and `section_goals`.
- `roady task list` shows accepted tasks as `[accepted]` and filters them
  with `--status accepted`; `--status done` now means awaiting verification,
  as `roady status` counts it. Over MCP, `roady_task` `list` takes `done`,
  `accepted` and `verified`, and marks each accepted task. MCP schema 5.3.0.

## [0.27.3] - 2026-09-28

### Fixed

- A misspelt field in a capture document names the item and the field
  meant: `line 4: a task has no field "feature" (did you mean
  "feature_id"?); it takes id, title, …` instead of `field feature not
  found in type application.CaptureTask`. `roady capture --help` shows a
  task linked with `feature_id`.

## [0.27.2] - 2026-09-27

### Fixed

- `roady doctor --fix` no longer marks the plan as updated. Repairing
  feature links changes nothing the plan describes, but the write stamped
  `updated_at`, and drift reads that stamp as "the plan is current": on
  mcp-go it hid 79 days and 71 commits of staleness.

## [0.27.1] - 2026-09-27

Found by trying roady on mcp-go, a second project that had used it and
drifted away.

### Fixed

- Tasks that name their feature by its title instead of its id — every task
  in plans written by older roady — are one `plan/LINK` drift issue, not
  orphans "under a feature the spec no longer has": the features exist.
  `roady doctor` names them and `roady doctor --fix` points them at the ids,
  keeping the plan's approval and recording the repair in the audit log.
  Writes already repaired these links; stored plans never were.
- `roady doctor` fails a spec that `roady spec validate` rejects. A spec with
  no id or title printed `Project:  (v0.1.0)` in status while doctor said
  everything looked good.
- `roady git sync` completes every task a commit names. A subject with
  `[roady:a] [roady:b] [roady:c]` completed only `a`, and a subject
  containing `|` lost the markers after it.
- `roady goal import` of a roadmap organised another way (by phase, say)
  names the sections it found and what it expects, instead of only "no goals
  found".

## [0.27.0] - 2026-09-27

Adopting roady in a project with history, continued: finished work that
nothing can prove any more.

### Added

- `roady task accept <ids…> | --all-done --reason "…"` (MCP `roady_task`
  action `accept`, with the user's confirmation) takes finished tasks as done
  without verification. Adopting roady in a project with history left every
  earlier completion "awaiting verification" forever, 140 on nexa, since
  nothing can prove work finished before it had a check. Status counts
  accepted tasks on their own line; they are not verified, can still be, and
  reopening ends the acceptance. Who, why and when go in the state and the
  audit trail. MCP schema 5.2.0.

## [0.26.1] - 2026-09-27

### Fixed

- `brew install` and `brew upgrade` of the roady cask work again. v0.25.0
  stopped building the plugin binaries but the cask still linked all seven,
  so Homebrew aborted on the first missing one. A test now holds the cask's
  binaries to what the release builds.
- Every worktree reports the same path for the shared execution state. A
  checkout opened through a symlink (`/var` on macOS is one, to
  `/private/var`) named the common git dir differently from a linked
  worktree, whose `.git` file holds the real path.

## [0.26.0] - 2026-09-27

Adopting roady in a project that already has history. Found by running
v0.25.0 against a project that had stopped using roady for markdown notes.

### Added

- Capture refuses a task or requirement title that is only a status word
  (`done`, `verified`, `in progress`…) and says to use `roady task complete`
  instead. An agent that retitled tasks to mark them finished left nexa with
  89 tasks called "done". `roady doctor` names tasks already titled that way.
- `roady goal import <file>` (MCP `roady_goal` action `import`) moves a
  hand-kept roadmap into goals: `## Now / Next / Later / Done / Out of
  scope` sections with a `###` heading or bullet per goal. It reads roady's
  own rendered ROADMAP.md back to the same goals. MCP schema 5.1.0.
- `roady capture --from-notes <files|dir>` (MCP `roady_capture`
  `from_notes`) prints a prompt that turns planning notes — a decisions log,
  open threads — into a capture document for the caller's model to write.
  Roady still runs no inference.
- `roadmap:` in `.roady/policy.yaml` names where `roady goal render` writes
  the roadmap and which file drift checks against the goals, for projects
  that keep it somewhere other than ROADMAP.md at the root.
- `roady task list [--status …] [--limit N] [--json]`, the command agents
  try first; it used to print the help.

### Changed

- `roady git sync` completes a task named in a commit even if nobody
  started it: it starts it first, under the usual dependency, approval and
  claim checks, and says why when it cannot. It used to skip the commit
  ("invalid transition from pending").
- A done or verified task whose feature the spec no longer has is history:
  drift reports it at `info` instead of `medium`, and `roady plan prune`
  keeps it. Open orphans are unchanged.
- `roady goal list` names the first few features that serve no goal and
  counts the rest, instead of printing every one (87 on nexa).
- `roady drift detect` folds more than a few informational issues of one
  kind into a single line; `--output json` still lists each.

## [0.25.0] - 2026-09-27

Roady becomes the planning tool for AI: capture intent at any size, keep the
agent on it across sessions, compaction and parallel agents, and prove work
done. Breaking: the MCP surface is one tool per CLI noun (schema 5.0.0), and
everything outside capture, keep and prove was removed — read **Removed**
before upgrading.

### Removed

- **MCP: one tool per CLI noun, with the verbs as actions.** Fourteen tools —
  `roady_task`, `roady_plan`, `roady_spec`, `roady_drift`, `roady_audit`,
  `roady_state`, `roady_policy`, `roady_git`, `roady_goal`, plus `roady_next`,
  `roady_status`, `roady_query`, `roady_capture` and `roady_init` — cover
  every CLI project command in under 4k tokens of an agent's prompt. A test walks the CLI and fails when a
  command has no MCP tool or action. Decisions — approving, rejecting or
  pruning a plan, accepting drift, locking, importing or analyzing the spec,
  rebuilding state — can be asked for by an agent but run only when the user
  confirms in their client (MCP elicitation); a decline, or a client that
  cannot ask, changes nothing and names the CLI command. The confirmation is
  recorded as `approval.confirmed`. The inline MCP App UIs (`app/`,
  `ui://roady/*`) and `ROADY_MCP_TOOLS` are removed. The Go SDK follows with
  `Task`, `Plan`, `Spec`, `Drift`, `Audit`, `State`, `PolicyCheck`,
  `GitSync`, `Init`, `Next` and `Capture`; its older helpers call the noun
  tools. Schema 5.0.0.
- **`roady spec add` no longer writes `docs/backlog.md`.** Appending every
  new feature to a markdown backlog kept a second plan file beside the one
  roady holds — the thing roady exists to replace. Intent lives in roady;
  ROADMAP.md is rendered from goals.
- **Unused event machinery.** The in-process event publisher, dispatcher,
  handlers and projections (task state, velocity, timeline) were rebuilt from
  the whole log on every command and read by nothing; the audit service now
  appends and verifies only. Also gone: tracker-sync leftovers
  (`LinkTask`, `SetExternalRef`, sync/file-change event types) and
  `AuditService.GetVelocity`.
- **Everything that is not capture, keep or prove.** Roady is the plan an AI
  agent works from and the proof it did; these did not serve that and are
  gone from the CLI, the MCP server, the SDK, the docs and the site:
  - money and time: billing rates, tax, cost reports and budgets, time
    logging (`task log`, `task start --rate`), usage and token tracking
    (`usage.json`), forecasting;
  - team and org: the team roster and role enforcement, `task assign`, org
    rollups, `discover`, `workspace push/pull`;
  - integrations: the tracker sync plugins (Jira, Linear, GitHub, Asana,
    Notion, Trello) and `roady-plugin-*` binaries, messaging, webhooks,
    `notify`, SSE;
  - analysis extras: debt scoring and recurring drift, cross-repo
    dependencies, `timeline`, `report`, the TUI `dashboard`, `watch`,
    `demo`, `openapi`, and the MCP UI apps for those.

  36 MCP tools are removed (38 remain). Task owners, `task mine`, sub-projects,
  drift (including semantic drift), dispatch and the audit log stay. A
  `policy.yaml` that still sets `budget_hours`, `enforce_team_roles` or
  `token_limit` keeps loading; those keys are ignored. `roady config wizard`
  no longer drops policy settings it does not ask about.

### Added

- **Goals: the roadmap lives in roady.** `roady goal add|edit|list` (MCP
  `roady_goal`, and `goals` in a capture document) keep what a ROADMAP.md
  held: goals on the now, next or later horizon with an optional milestone,
  ideas that need no features yet, shipped goals, and deliberate
  out-of-scope decisions. Features and requirements link to the goal they
  serve, and `roady goal list` shows each goal's progress from its tasks.
  Goals order work rather than define it, so they leave the spec hash and
  the plan's approval alone. Roady's own ROADMAP.md is recorded this way —
  every release back to v0.5.0 — and docs/backlog.md is gone, its entries
  now goals. Shipped goals list newest first.
- **Task claims with an expiring lease.** Starting a task claims it for the
  agent (and session) that started it. Two agents starting the same task at
  once can no longer both get it: state.json is written under a lock and a
  version check, across processes, and the loser is told who holds the task
  and until when. `roady next` renews the claims you hold (the session-start
  hook runs it, also after compaction), the write-guard hook renews them
  each time the agent writes a file, and `roady task renew` (MCP `roady_task` action `renew`) does it explicitly. A
  claim nobody renews lapses after `claim_lease` in `policy.yaml` (default
  `2h`, `off` disables): the task goes back to pending, `task.claim_expired`
  is recorded, and it no longer counts against WIP limits. state.json is
  now replaced atomically, so a reader never sees half a file.
- **`roady stats`: is roady doing its job here?** Three numbers from the
  local event log — plans captured automatically (the plan-approved hook,
  of all plan imports), verified tasks with a passing check, and sessions
  that resumed the task in progress rather than starting another. Plan
  imports now record how they arrived (`via`), and events carry
  `session_given` when the session ID came from `ROADY_SESSION_ID`, so a
  per-command CLI session is not mistaken for a conversation. MCP:
  `roady_status` with `stats: true`.
- **Every plan edit is an appended record, and `roady task history <id>`
  reads it back.** A capture's event (so every add, edit, split, move, goal
  and decide) now carries the fields it changed on each item, from → to, the
  full shape of anything it created, and a note of what it was for. `roady
  task history` (MCP `roady_task` action `history`) shows a task's story —
  created, edited, split, moved, started, checked, blocked, claims expired —
  oldest first, one line each.
- **Decision records.** `roady decide "<title>" --choice "…"` (MCP
  `roady_capture` with `decisions`) records a decision with its context and
  consequences, linked to the goals, features and requirements it
  constrains; `--supersedes` retires an older one. `roady next` shows the
  standing decisions behind the active task, so an agent does not reopen or
  quietly reverse them. `roady decide --list` lists them all.
- **Unplanned work has a place.** `roady add "<title>"` with no `--req` or
  `--feature` (and tasks in a capture without either) now succeeds: the
  task is unplanned work in the inbox, or under a roadmap goal with
  `--goal`, where the goal's progress counts it. Drift reports it as
  `UNPLANNED` with the new `info` severity, which no `--fail-on` gate trips,
  instead of as an orphan to prune; `plan prune` keeps it. A task whose
  feature was deleted is still an orphan.
- **An honest exit from impossible work.** `roady task block <id> --reason
  spec-conflict|cannot-complete -e "<what is wrong>"` (MCP `roady_task`
  block with `reason`) lets an agent say a task cannot be done as specified
  instead of forcing it done. The block is recorded with who and why; it is
  listed under "Needs a decision" in `roady status`, counted in the brief,
  and reported as `CONFLICT` drift (high) until a person changes the
  requirement, re-scopes the task or unblocks it. The brief and the agent
  instructions tell every agent the exit exists and never to weaken a check.
- **Drift catches regressions.** `roady drift detect --checks` (MCP
  `roady_drift` detect with `checks: true`) re-runs the acceptance check of
  every verified task against the current code. A check that fails now is
  reported as `REGRESSION` drift (high) with the task, command, the commit
  it failed at and the commit it last passed at, and logged as
  `task.regression`; each run lands in the task's check history.
- **Execution state is shared across worktrees.** In a git repository,
  claims and progress live in the common git directory
  (`.git/roady/<project>/state.json`), so agents in separate worktrees see
  each other's claims and completions immediately and cannot both take a
  task. `.roady/state.json` is still written as a mirror for commits; the
  shared file is seeded from it on first use. Outside git, or with
  `shared_state: false` in `policy.yaml`, state stays per checkout. `roady
  doctor` says where state lives. See docs/rfcs/0002-shared-execution-state.md.
- **ROADMAP.md is rendered from the goals.** `roady goal render` (MCP
  `roady_goal` action `render`) writes it with a first-line marker carrying a
  hash of the rest; `roady drift detect` reports a hand edit (`doc` drift)
  and a file the goals have moved past, and `render --check` fails for CI.
  A hand-edited file is not replaced without `--force`, which over MCP asks
  the user. Roady's own ROADMAP.md is now generated.

- **Setup for Codex, Gemini CLI, Cursor, OpenCode, Copilot and Kiro.** `roady
  setup <agent>` (or `all`) does for each what `setup claude-code` does,
  as far as the agent allows: the MCP server in its project config, the
  instruction block (`AGENTS.md` / `GEMINI.md`), the roady-planning skill in
  `.agents/skills`, and hooks — the brief at session start (and after
  compaction in Codex and OpenCode), the plan-file guard, and plan import on
  Gemini's `exit_plan_mode`. `roady hook --agent <agent>` reads each agent's
  payload (including file names inside a Codex `apply_patch`) and answers in
  its format; OpenCode gets a plugin that calls it. `setup openai` now sets
  up Codex instead of printing a Python snippet. See
  docs/mcp-integration.md.
- **`roady add`, `edit`, `split`, `move`: one task without a document.**
  Thin builders over capture — `roady add "Handle empty file" --req pdf-gen
  --after task-pdf-gen` — each validated like any capture and recorded as one
  event. `add` infers the feature from `--after` and is idempotent by title;
  `split` keeps the original task as the one its dependents wait on. See
  docs/capture.md.
- **Setup tells the agent where plans go.** `roady setup` keeps a marked
  block in `CLAUDE.md` (claude-code), `AGENTS.md` (opencode, openai) or
  `GEMINI.md` (gemini): plans live in roady, never ROADMAP.md / TODO.md /
  PLAN.md, and done means the check passes. Re-running updates the block in
  place and never duplicates it. Claude Code also gets a `roady-planning`
  skill with the capture format and the finish sequence. `--no-instructions`
  skips both.
- **`roady setup claude-code` installs hooks, so the plan reaches roady
  without anyone remembering to put it there.** In `.claude/settings.json`:
  SessionStart (including after compaction) injects the `roady next` brief;
  approving a plan in plan mode (PostToolUse on ExitPlanMode) saves it to
  `.roady/plans/` and imports it as tasks; writing `ROADMAP*.md`, `TODO*.md`
  or `plan*.md` in the project is refused with a pointer to `roady capture`
  (`plan_files_allow` in policy.yaml keeps files on purpose). Other hooks in
  the file are preserved and re-running setup changes nothing. See
  docs/mcp-integration.md#hooks.
- **`roady plan import` / `roady_plan_import`: take the plan the agent already
  wrote.** Reads Claude Code / Cursor / Gemini CLI markdown plans, Kiro
  `tasks.md` (sub-tasks become dependencies of their parent) and Codex
  ExecPlans (the Progress checklist), and records each step as
  `task-<plan>-<step>` citing its file and line, chained in plan order unless
  `--parallel`. Checked-off steps are skipped unless `--include-done`. Applied
  as a capture, so it is all or nothing and re-importing an edited plan
  updates the same tasks. See docs/plan-import.md.
- **`roady next` / `roady_next`: a brief to push into the agent.** The task
  you are on — or the highest-priority ready task when none is — with why it
  exists (and its doc:line), what done means and the last check result, what
  it depends on and unblocks, what comes after, and the working rules. About
  250 tokens for a typical task and bounded however long the requirement, so
  it can be injected at session start, after compaction, or every few steps.
  Agents rarely ask for their plan; showing it to them is what keeps them on
  it.
- **`roady capture` / `roady_capture`: one write for intent of any size.**
  Features, requirements and tasks in one YAML or JSON document, from a single
  task to a whole plan, replacing the spec_add → plan_generate --ai →
  plan_update → approve round trip. Items are upserted by id and omitted
  fields keep their value, so the same shape edits. A requirement brings its
  task. The capture is all or nothing — spec rules, dependencies, cycles,
  priorities and checks are validated together and every rejection is
  reported — and re-sending the same document changes nothing. See
  docs/capture.md.
- **Acceptance checks: "done" can be shown, not only claimed.** A requirement
  in spec.yaml can carry a `check` — `run:` (a command; exit 0 passes) or
  `manual:` (a person confirms). `roady plan generate` copies it onto the task.
  `roady task check <id>` runs it and records the result on the task and in
  the audit log: pass or fail, exit code, commit, whether there were
  uncommitted changes outside `.roady/`, who ran it, and the output tail.
  `roady task verify` — and `roady_task_transition` with `verify` — re-runs a
  run check against the current code and refuses when it fails; a manual
  check needs a recorded `--confirm`, which is not available over MCP.
  `roady_task_check` runs a check over MCP. A check is part of the spec hash,
  so loosening one reads as spec drift; specs without checks keep their hash.
  See docs/acceptance-checks.md.
- **`roady spec analyze` reads a normal PRD.** It took every `##` heading as
  a feature and never produced a requirement, so a PRD with "## Overview" and
  "## Features" / "### …" sections became two features, Overview and
  Features, planned as "Implement Overview" and "Implement Features". Headings
  are now read as a tree: sections without sub-sections (or with their own
  bullets) are features, container sections like "## Features" are not, and
  top-level bullets are requirements, with nested bullets as their
  description. "Acceptance criteria" / "Requirements" / "User stories"
  sub-sections feed their feature; Overview-like sections become the
  description or are skipped; "Non-functional requirements" become
  constraints; numbering is stripped from titles; priorities follow
  must/should/could wording; ids are unique across the spec and every item
  keeps its doc:line. Merging several documents de-duplicates requirements.
- **Loosening a check after work started is refused.** Removing or changing
  the acceptance check of a task that is in progress, blocked, done or
  verified is refused on every path that could make it stick: task edits
  (capture, plan_update), requirement edits (capture, plan generate), and
  re-locking a hand-edited spec.yaml (spec lock, drift accept, spec add) —
  the last being how a loosened check would stop showing as drift. Adding a
  check, or changing one before work starts, is free. `--change-checks` on the
  CLI permits it on the record: done or verified work reopens and each change
  is logged as `task.check_changed`. Not available over MCP or in watch mode.
- **`verify_requires_evidence`: verified means proven.** With the policy on,
  verify needs a passing acceptance check and a linked commit; missing
  evidence is reported before any check runs. A person can verify without it
  via `roady task verify <id> --override "<reason>"`, recorded in the audit
  log — never over a failing check, and not over MCP. `roady init` turns the
  policy on for new projects; existing projects are unaffected until they add
  it. Roady's own `.roady/policy.yaml` turns it on.

### Changed

- **The MCP server lists seven tools by default instead of seventy-four.**
  `roady_next`, `roady_capture`, `roady_plan_import`, `roady_task_transition`,
  `roady_task_check`, `roady_status` and `roady_query` — the whole working
  loop — cost about 2.5k tokens of every agent's prompt instead of ~19k.
  Every other tool is still registered and callable by name, so the SDK and
  scripted clients are unaffected; an agent simply does not see them.
  `ROADY_MCP_TOOLS=all` restores the full list, `essential,<group>` adds a
  group to it, and a group list (`core,debt`) keeps its old meaning.
- **Adding or editing tasks no longer un-approves the plan.** Any change —
  a new task, an edited estimate, a check attached to a task — returned an
  approved plan to pending, so every agent was blocked until someone
  re-approved work that had not changed scope. Under the new
  `plan_approval: scope` (the default) the approval stands when only tasks
  change; creating or editing a feature or requirement, including its check,
  still needs re-approval and the result says which item did it. Applies to
  `roady capture`, `roady plan generate` and `roady_plan_update`.
  `plan_approval: every_change` restores the previous behaviour.

### Fixed

- **`roady doctor` failed a log `roady audit verify` calls intact.** It
  counted every entry it could not check — unhashed, or hashed before
  `hash_algo` existed — as an integrity violation, so roady's own repository
  reported 86. It now judges as verify does: only findings that may mean
  alteration fail it; uncheckable history is noted.
- **A verified dependency read as unfinished.** The dependency policy rule
  accepted only `done`, so a task in progress whose dependency had been
  verified was reported as policy drift, and a cross-project dependency
  (`@project:task`) always was. Found by running `drift detect --checks` on
  roady itself.
- **`roady spec lock` noticed only structural changes.** It compared IDs and
  counts, so after a requirement's description or check changed it answered
  "already in sync" while `drift detect`, which compares hashes, kept
  reporting the mismatch that re-locking was meant to clear. It now uses the
  same hash as drift.

- **`roady git sync` links a commit to a task finished before it.** A
  `[roady:<id>]` marker on a task already done was skipped as an invalid
  transition, so completing a task and then committing left it with no linked
  commit. The commit is now recorded as evidence (once) without changing the
  task's status.

- **`roady audit verify` detects entries removed from the end of the log.**
  Nothing references the newest entries, so truncating the tail left the chain
  internally consistent and verification answered "intact". Verify now also
  checks that every entry of the log committed at a baseline revision is still
  present (`--baseline`, default `HEAD`; use `origin/main` in CI), reports
  missing ones as removed, and says when no committed baseline was available
  instead of implying it checked. `roady_audit_verify` takes the same optional
  `baseline` and returns what it compared against. The trail and
  docs/audit-grc.md no longer claim completeness the chain alone cannot show.

- **`roady setup claude-code` registers the MCP server where Claude Code
  reads it.** It wrote `mcpServers` to `~/.claude/settings.local.json`, which
  Claude Code does not read for MCP servers, and skipped silently when that
  file already existed — so the server was never registered while setup
  reported success. It now merges a `roady` entry into the project's
  `.mcp.json` (other servers and keys preserved, an invalid file refused
  rather than overwritten, re-runs are no-ops) and says what it changed.
  `claude mcp list` then shows the server pending its one-time approval.
  The PATH check uses `exec.LookPath` instead of running `roady`.

- **`roady audit verify` no longer reassures over a deleted entry.** Removing
  one event from the middle of events.jsonl was detected — as "referencing a
  removed parent" — and then summarised with *nothing here is evidence of
  alteration*, because the verdict only counted hash mismatches. A removed
  entry is what the chain exists to prove did not happen. Which findings
  evidence alteration now lives in the domain (`ViolationKind.EvidencesAlteration`),
  a missing parent is labelled as a removal, a duplicate withholds the
  reassurance as unexplained, and the reassurance is kept for logs whose only
  findings are history this build cannot check.

## [0.24.0] - 2026-09-27

A security and MCP-compliance release. The planning-tool work first described
under this version shipped in 0.25.0; v0.24.0 was tagged from `main` before
that work was merged, and a published Go module version cannot be moved.

### Added

- **`sdk.Client.Connect`**, the MCP 2026-07-28 handshake: it calls
  `server/discover` and falls back to `initialize` only for servers that predate
  it. roady's HTTP server is stateless Streamable HTTP, which retires
  `initialize`, so an SDK caller on HTTP could not connect at all with
  `Initialize`. `Initialize` remains and is deprecated.

### Fixed

- **MCP tool errors reach strict clients.** Tool results without a structured
  payload no longer carry `"structuredContent": null`, which strict clients
  rejected together with the error text (#92). Via go.klarlabs.de/mcp 1.28.1; roady takes 1.28.2, which also fixes the client's Initialize header.
  A test now drives a real tools/call over HTTP and reads the bytes a client
  receives, since the unit test on the result type had passed throughout.

### Security

- Built with a patched Go toolchain (#99); dependency and GitHub Actions
  remediation from nox (#97, #98, #100); npm advisories patched and a stale
  AI-028 baseline entry dropped (#105).

## [0.23.0] - 2026-08-10

### Changed

- **`roady audit verify` separates history it cannot check from evidence of
  alteration.** Every finding was reported as one undifferentiated
  "integrity violation", and running it on Roady's own trail printed
  `Found 86 integrity violations` — a number that reads as a compromised log
  and, read twice, teaches you to stop reading it.

  None of the 86 were evidence of anything. Thirteen were appended to
  events.jsonl by something other than Roady and carry no hash at all;
  seventy-three predate the `hash_algo` field added in v0.16.0, so the
  function that wrote their hash is no longer known and they can be neither
  confirmed nor convicted. Zero failed under an algorithm this build can
  verify.

  Findings now carry a reason alongside the prose, and the command prints a
  breakdown plus, when it applies, the line that was missing: *no entry
  failed under an algorithm this build can verify — nothing here is evidence
  of alteration.* An entry that names a known algorithm and still does not
  reproduce is now reported as altered rather than as one more line of old
  history, so a single tampered event sorts to the top of the summary instead
  of hiding among eighty-six that merely got old.

  Nothing is suppressed: every violation is still listed and the command
  still exits 1. This is the same defect v0.16.0 set out to fix — three
  distinct causes reported as one — finished on the reporting side.

  Found by running `roady audit verify` on Roady while checking something
  else.

### Fixed

- **The tampering test was passing for the wrong reason.** Its fixtures built
  events without `hash_algo`, which both real writers stamp on everything
  they append, so the test exercised the unverifiable-legacy path rather than
  the tamper-detection path it named. Verified against the real behaviour
  afterwards: altering an event that carries `hash_algo` is reported as
  altered, and the summary's reassurance disappears.

## [0.22.1] - 2026-08-10

### Fixed

- **Tool results with no structured payload no longer fail strict client
  schema validation.** Every error result encoded
  `"structuredContent": null`, which matches no object schema, so a strict
  client rejected the whole result — including the text content explaining
  what happened. A caller could not distinguish "the operation failed" from
  "the response could not be encoded", and for a mutating tool that is the
  difference between knowing a write applied and guessing (#92).

  The defect was in `go.klarlabs.de/mcp`, whose `StructuredResult` encoded a
  nil payload as `null` rather than omitting the field; fixed upstream in
  v1.24.1 and picked up here. roady needed no code change, but it now asserts
  the wire format itself — roady is what emits these results, and a future
  dependency change reintroducing the null would otherwise stay invisible
  until a client rejected it.

  Worth noting for anyone who hit this: the two tools named in the report were
  not at fault. One call passed `status: "pending"`, which is not a valid
  value, and the handler's "Invalid status" message was correct — the encoding
  discarded it.

## [0.22.0] - 2026-08-09

Closes #87 in full: the MCP surface is now groupable, named after the CLI, and
honest about the project's health.

Breaking on the 0.x line, so this is a minor bump — twenty MCP tools are
renamed and no aliases are kept. See the table below before upgrading a client
with hardcoded tool names.

### ⚠ Breaking — MCP tool names now mirror the CLI

The CLI is organised by noun (`roady spec add`, `roady drift detect`,
`roady task assign`); the MCP surface was a flat verb-first list
(`roady_add_feature`, `roady_detect_drift`, `roady_assign_task`). Knowledge of
one did not transfer to the other, and an agent that knew the CLI could not
guess the tool name — or tell whether it existed at all (#87, item 4).

Twenty tools are renamed to `roady_<noun>_<verb>`. **No aliases are kept**:
this repo's own history shows why (`1a9894a` had to drop a previous set of
deprecated aliases, and #87 item 3 was filed because a superseded tool was
still advertised). A deprecation that is documented but still registered is
the thing being fixed, so shipping one here would be self-defeating.

| before | after |
| --- | --- |
| `roady_add_feature` | `roady_spec_add` |
| `roady_explain_spec` | `roady_spec_explain` |
| `roady_review_spec` | `roady_spec_review` |
| `roady_get_spec` | `roady_spec_get` |
| `roady_generate_plan` | `roady_plan_generate` |
| `roady_approve_plan` | `roady_plan_approve` |
| `roady_update_plan` | `roady_plan_update` |
| `roady_get_plan` | `roady_plan_get` |
| `roady_suggest_priorities` | `roady_plan_prioritize` |
| `roady_detect_drift` | `roady_drift_detect` |
| `roady_accept_drift` | `roady_drift_accept` |
| `roady_explain_drift` | `roady_drift_explain` |
| `roady_record_semantic_drift` | `roady_drift_record_semantic` |
| `roady_transition_task` | `roady_task_transition` |
| `roady_assign_task` | `roady_task_assign` |
| `roady_dispatch_task` | `roady_task_dispatch` |
| `roady_get_state` | `roady_state_get` |
| `roady_get_snapshot` | `roady_snapshot_get` |
| `roady_get_usage` | `roady_usage_get` |
| `roady_check_policy` | `roady_policy_check` |

Every new name matches an existing CLI verb where one exists —
`roady_plan_prioritize` from `roady plan prioritize`, not the more literal
`roady_priorities_suggest`.

### Added

- **`ROADY_MCP_TOOLS` selects which tool groups the MCP server advertises.**
  All seventy tools were registered on every session, and a client pays for
  each one in its prompt whether or not the project has a rate card or a debt
  ledger (#87, item 2). `ROADY_MCP_TOOLS=core` advertises 30 instead of 70;
  groups are `core`, `cost`, `team`, `org`, `debt`, `deps`, `plugin`, `sync`,
  `analytics`, `audit`. Unset (or `all`) registers everything, so trimming is
  opt-in and no existing client loses a tool it already calls. An unknown
  group name fails startup rather than quietly starting a smaller server.

### Fixed

- **An MCP handler's diagnosis reached the client as a bare `-32603 internal
  error`.** The cause was computed and then discarded, so a caller was told
  something failed but never what — which is how an invalid `spec.yaml`
  presented as a broken server (#84, #86).
- **`roady_status` answered normally while `spec.yaml` was unparseable.** It
  reads `plan.json` and `state.json` and never unmarshals the spec, so the
  server looked healthy while exactly one tool looked flaky, and the reporter
  concluded roady was broken rather than their file. Status now carries the
  spec's health and names `roady_spec_validate` as the remedy (#87 item 5,
  #89).

### Security / CI

- **The nox scanner was running degraded and reporting success.** nox runs
  only the plugins named in `plugins.required`; the list was absent, so the
  taint-analysis and reachability plugins never ran and their findings were
  absent rather than clean. Required plugins are now declared, a missing one
  fails the run, and the findings the working scanner surfaced are cleared
  (#78, #79).
- **The security gate disarmed itself.** A repository that waived every
  finding cleanly ended up with nothing to compare against, so the gate
  stopped firing at exactly the point it was meant to start protecting (#81).
- **`secrets: inherit` passed nothing across the owner boundary**, so the
  remediation workflow ran without `NOX_TOKEN` and could not push. Passed
  explicitly (#80).
- Added a changed-files gate on pull requests (#82); restored scanning of
  `stderr.go`, excluded only because taint fingerprints were unstable before
  nox 0.7.3 (#83); pinned the scanner to a SHA-pinned action release (#88).

### Changed

- `go.klarlabs.de/statekit` v1.8.0 → v1.13.2 (#90).

### Documentation

- CLAUDE.md corrected where it had drifted from the code: the MCP tool list
  named sixteen tools when the server had grown to seventy — every one of the
  sixteen still correct, and the list four-fifths incomplete, which reads the
  same as complete. Replaced with the command that asks the code (#85).

## [0.21.0] - 2026-08-03

Adopting Roady in an existing project left its derived state describing the
template it was initialised from, and every check said fine.

A minor release rather than a patch: it adds `roady spec lock`, `roady_spec_lock`,
and MCP schema 3.5.0.

### Fixed — derived state was never reconciled when the spec was replaced (#77)

`roady init` writes `spec.yaml`, `spec.lock.json` and `state.json` together, so
they agree by construction. The ordinary way to adopt Roady in an existing
project is then to replace the generated spec — and nothing re-derived the
other two. The lock kept the template's identity while being the baseline every
drift check compares against, so drift was measured against a spec the project
never had, and `spec validate` answered "Spec is valid and correctly formatted."

- **New: `roady spec lock`** and `roady_spec_lock`. Re-captures the baseline
  from the current spec and reconciles `state.json`'s `project_id`. A no-op
  when they already agree, so it is safe in a script or an agent loop. There
  was previously no supported way to do either — the reporter regenerated the
  lock by hand with a Python one-liner.
- **`spec validate` now says what it did not check.** It validates shape, which
  is a defensible split, but a bare success read as "everything here is fine".
  It now warns when the lock or the execution state disagrees with the spec,
  and names the remedy. The command still succeeds: disagreement is drift's
  verdict to render, and `roady drift detect` reports it as `spec/MISMATCH`.

MCP schema 3.5.0.

## [0.20.0] - 2026-08-03

One audit-chain verifier instead of two that disagreed, and the surfaces
telling the truth about what Roady does.

Nothing here is a new capability. It is the set of places where Roady said one
thing and did another: two verifiers giving opposite verdicts on the same log,
a tool reading a different source than the command it mirrors, a metric that
could not distinguish "none" from "not measured", and help text describing a
model integration removed two releases ago.

### Fixed — the CLI and docs advertised a model integration that was removed

Roady stopped calling language models in v0.15.0 and lost its web dashboard in
v0.14.0. The code changed; the things that tell people what Roady does did not.

In the binary:

- `--ai` read "Use AI to decompose the spec into tasks". It prints a prompt for
  you to run. `plan prioritize`, `plan smart-decompose` and `spec review` all
  claimed to be "AI-powered", as did three MCP tool descriptions — so agents
  were told the same thing.
- `--reconcile` advertised "Use AI to semanticly deduplicate and reconcile the
  spec". That flag now only returns an error explaining it was removed, so its
  help described a capability that cannot run.

In the docs:

- `installation.md` documented `ROADY_AI_PROVIDER`, `OPENAI_API_KEY`,
  `ANTHROPIC_API_KEY` and an Ollama setup. Following it configured nothing —
  none of those variables has a reader.
- `mcp-guide.md` told MCP users to export provider settings and pointed at
  `docs/ai-configuration.md`, which does not exist. It now lists the variables
  that are actually read, each checked against the source.
- `advanced.md` and `governance-checklist.md` described provider overrides and
  a `roady ai configure` command that never existed.
- `ddd-insights.md` and `ddd-refactor-phase4.md` propose that removed design at
  length; marked historical rather than rewritten, since they are records of a
  decision and their structural observations still hold.

### Fixed — roady_timeline read a different source than the CLI

`roady status timeline` reads the raw event log; `roady_timeline` read the
event-sourced projection, which carries different fields. The two surfaces
described the same history differently — introduced by the change that claimed
to close the parity gap. Both now read the same source.

### Removed — dead AI telemetry

`GetAITelemetry` existed twice, on both audit services, and was called from
nowhere. It aggregates token counts from event types Roady stopped producing in
0.15.0, so on any project since it returns zeros regardless of what happened —
a metric that cannot distinguish "no usage" from "not measured". Removed rather
than reconciled.

### Fixed — one audit-chain verifier, not two

Two services write to `events.jsonl` and both answer "is this log intact?".
They disagreed. `AuditService` verified it as a hash-linked graph;
`EventSourcedAuditService` still required each entry to follow the previous
line and so reported tampering for the branch-and-merge shape concurrent
appends legitimately produce — the case `AuditService` was fixed for in 0.14.0
and this copy never received. On the same file at the same moment the CLI said
"intact and verified" while MCP reported a violation.

An audit chain whose verdict depends on which code path asked is not evidence
of anything.

- The graph semantics now live once, in `domain.VerifyChain`. Both services map
  their event type into `domain.ChainEntry` and delegate; hashing stays with
  each type, since they hash different fields.
- `events.BaseEvent` gains `HashMatches` and `Verifiable`, so the event-sourced
  side can also tell an unknown hash algorithm from tampering rather than
  calling both "possible tampering".
- The old copy also built finding indices with `string(rune('0'+i))`, which
  emits punctuation past index 9.
- Pinned by tests that a branching and an out-of-order log verify clean, and
  that a removed parent still does not — mutation-checked by restoring the
  linear requirement, which fails them.

## [0.19.0] - 2026-08-02

Semantic drift, and the surfaces reaching parity.

Roady could tell you a task was missing or an id orphaned; it could not tell
you whether the code that exists still does what the requirement asked for.
That question needs a reader, so Roady now frames it and the caller's model
answers it. Alongside that, an enumeration of every CLI command against the
tool surface closed the operations an agent could not reach — it could read a
project but not maintain one.

Three of the fixes below came from comparing the CLI and MCP against each
other rather than from either one failing.

### Added — semantic drift

The structural checks decide by comparing artifacts: a task is missing, an id
is orphaned, a file does not exist. None of them can tell whether code that
exists still does what the requirement asked for. "Sessions expire after 30
minutes" is structurally satisfied by an implementation that expires them after
thirty days.

Answering that needs a reader, so Roady frames the question and hands it over —
the requirement's own words, where the work landed, the doc:line to check
against — and the caller's model answers it. Roady runs no inference; the
caller has the working tree in view and Roady does not.

- `roady drift semantic` and `roady_semantic_drift` build the request and
  return the requirements it covers.
- `roady_record_semantic_drift` takes the judgements back. Divergences become
  drift issues under the new `SEMANTIC` category; agreement records nothing,
  because this reports drift rather than a tally of what was checked.
- A judgement naming a requirement that was never asked about is discarded — a
  model returning ids it invented is a known failure — and a divergence
  reported without an explanation is refused, since it cannot be acted on.
- Only requirements something claims to implement are asked about. A
  requirement with no task is structural drift the other checks already report.
- The issue hint discloses that a language model reached the verdict, so nobody
  reads it as mechanically established.

### Added — MCP parity with the CLI

An enumeration of all 105 CLI commands against the tool surface found 12
operations an agent could not reach. Eleven are now tools; the rest are
inherently local (shell completion, the TUI, the server itself). An agent could
read a project but not maintain one: approve a plan and never reject it, prune
nothing, validate nothing, recover from nothing.

- `roady_report` — the stakeholder progress report as markdown, self-contained
  html, or json. This is the answer to "keep leadership informed", and an agent
  could not produce one.
- `roady_spec_analyze` — build the spec from a directory of documents. An agent
  could read, amend and explain a spec but never create one, so the entry point
  to the whole workflow was unreachable.
- `roady_plan_prune`, `roady_plan_reject`, `roady_audit_verify`,
  `roady_spec_validate`, `roady_spec_import`, `roady_state_rebuild`,
  `roady_timeline`, `roady_debt_history`, `roady_debt_score`.
- Every registered tool is asserted to carry behaviour annotations, so nothing
  ships without telling a client whether it writes.

MCP schema 3.4.0; 69 tools.

### Fixed — the CLI and MCP gave different answers

Three places where one question had two implementations, found by comparing the
surfaces rather than by either one failing.

- **Audit chain verification.** `roady_audit_verify` first used
  `EventSourcedAuditService`, which still checks the log as a strict linear
  sequence and so reports tampering for the branch-and-merge shape concurrent
  appends legitimately produce — the case `AuditService` was fixed for in
  0.14.0. On the same project at the same moment the CLI said "intact and
  verified" while MCP reported a violation. The handler now uses the verifier
  the CLI uses, and a test asserts the two agree. (`EventSourcedAuditService`
  still carries the stale copy; that is recorded, not yet fixed.)
- **The `since` window.** The CLI parsed with `fmt.Sscanf`, which stops at the
  first non-digit and reports no error, so `--since 7xd` silently meant seven
  days there while the identical string was rejected over MCP. Both now use
  `application.ParseSince`, which refuses malformed input rather than guessing.
- **Report titles.** A relative `project_path` titled the report `.`.

### Fixed — plan/STALE read a timestamp nothing maintained (#76)

`plan.json` carries an `updated_at` that drift reads to decide whether the
repository has left the plan behind. Every writer had to set it by hand and
approving a plan did not, so a plan could be rewritten while its timestamp
stayed months old. A field only some writers maintain is a field that lies.

- Stamped in `SavePlan`, the one funnel every plan mutation passes through, so
  no present or future writer can forget. `CreatedAt` is untouched; reads do
  not disturb it.
- The message reported what it could not know. "The plan has not changed in N
  days" was disprovable by looking at a file you had just edited; it now says
  what it measured — last updated N days ago, M commits since.
- The hint offered one remedy, regenerating, which is the one action a curated
  plan must not take: the reconciler keeps tasks it did not propose but
  replaces any task whose id matches a spec requirement, so hand-written titles
  and descriptions on those are lost. The non-destructive routes come first
  now, and regenerating is stated with its cost.
- Not taken: the reported suggestion to fall back to the file's mtime. A fresh
  clone rewrites mtimes, so that would read as "updated now" on every checkout
  and suppress the detector exactly where it matters most.

### Fixed — .gitignore hid the workspace Roady says you should commit

Roady's own `.gitignore` carried a blanket `.roady/` rule. The state files were
tracked only because they predated it; anything written afterwards —
`policy.yaml`, `rates.yaml`, a sub-project under `projects/` — would have been
swallowed silently, in the one repository where that should be caught first.
Only genuinely machine-local files are ignored now.

### Added — workspace member repositories

`.roady/org.yaml` has carried a `repos:` list since the type was introduced
and nothing ever read it. A workspace could declare its members and Roady
would quietly walk the tree instead — missing any repository outside the root,
silently including any scratch checkout inside it, and answering a different
question from the one asked.

- A declared list is now authoritative, and can name repositories outside the
  workspace directory, which is the reason to declare them at all. Relative
  and absolute paths both work.
- Discovery remains the behaviour when nothing is declared, so a workspace
  that never needed the distinction does not have to start.
- `roady org status` and `roady org drift` enumerate from the membership,
  covering each member's root project and its sub-projects.
- A declared member that cannot be reached — missing, not a directory, or
  holding no Roady project — is reported with the reason and how to fix it,
  and carried on the reports as a warning. A cross-repo view that silently
  omits a repository looks like coverage, which is the failure declaring
  members exists to prevent.
- New: `roady org members`, and `roady_org_members` over MCP.

## [0.18.0] - 2026-08-02

Five bugs found by running Roady on a real 118-feature project, all reported
against 0.13.2. Four of them shared a shape: Roady knew enough to get the
answer right, and stored or reported something else without saying so.

### Fixed — generated ids are safe to use as ids (#74)

Ids were derived by lowercasing a title and replacing spaces, which passed
through everything else — including `/`, `+`, `(`, `)` and the em-dash. 84 of
118 feature ids in the reported spec were affected. A feature id becomes a
path component under `.roady/projects/<name>/`, a URL segment, and an argument
typed into a shell, so `/` was a latent path-traversal shape and
`phase-a-—-pilot-finalization-(2-weeks)` could not be pasted into
`roady task start` without quoting.

- Letters and digits survive; everything else becomes a separator. Latin
  diacritics fold to ASCII so `Prüfung` and `Prufung` are one id rather than
  two, scripts with no ASCII equivalent are kept, and length is bounded
  because ids reach filenames.
- A title of pure punctuation falls back to a hash of the title rather than an
  empty id colliding with every other such feature.
- **Existing ids are preserved.** Because ids derive from titles, fixing the
  derivation would have renamed every affected feature on the next
  `spec analyze` and orphaned its tasks — trading the bug for a worse one.
  Re-analysis matches features by title and keeps the id a feature already
  has; only new features take the current form.

### Fixed — plan writes resolve the feature they name (#73)

Drift matches tasks to features by id, so a task whose `feature_id` held a
title was reported as an orphan the moment it was stored: the plan was born
drifted and nothing said so. 31 of 49 tasks in the reported plan were affected.

- Plan writes now resolve each link against the spec, accepting a feature's
  id, its title, or either one slugified — which also repairs ids written
  before the slugifier was fixed.
- A link matching nothing is left exactly as written, because guessing would
  attach the task to the wrong feature and that is harder to notice than an
  orphan. It is returned to the caller instead, since the agent that wrote it
  is the one able to correct it and is about to move on.

### Fixed — add_feature writes to the project, not the working directory (#71)

`roady_add_feature` resolved `docs/backlog.md` relative to the process working
directory while honouring `project_path` for everything else. The MCP server
runs from wherever it was started, so a call naming one repository wrote that
repository's spec correctly and its feature documentation into an unrelated
working tree.

- The backlog path resolves against the project root.
- The call no longer reports success unconditionally. The sync failure went to
  stderr and was dropped; `AddFeature` now returns what it actually did, and
  both the CLI and the MCP tool report the sync only when it happened.

### Changed — roady_tasks pages and projects its results (#75)

A 96-task plan serialised to 84,258 characters and exceeded the MCP client's
tool-result limit — poor behaviour from the tool most likely to be called at
the start of a session, in a system whose claim is surviving context resets.
The same plan now answers in 5,742.

- Descriptions are omitted from listings unless `detail=true`. They were the
  bulk of the payload, and a caller listing tasks wants to identify one and
  then read that one.
- `limit` and `offset`, defaulting to 50 and capped at 200.
- The response is a page rather than a bare array: a truncated array tells the
  caller it has seen the whole plan, which is worse than the oversized
  response it replaces. It carries the total, what was returned, whether more
  exists, and a sentence saying how to get it.
- **Breaking:** `status=all` returns one flat list rather than `ready` /
  `in_progress` / `blocked` buckets. Each task carries its own status, so
  nothing is lost and one set of counts describes the whole answer.

### Fixed — MCP transition errors reach the agent (#72)

Already shipped in 0.15.0 and recorded here for completeness: domain errors
from `roady_transition_task` reached the client as a bare
`MCP error -32603: internal error` rather than the CLI's actionable message.

### Added — per-task subagent dispatch

`roady task dispatch <id> --agent <name> [--session <id>]`, and
`roady_dispatch_task` over MCP.

An agent told to "work on task-42" has to reconstruct why the task exists,
what counts as finished, and how to report back. Roady already holds all
three, so a dispatch hands them over: the originating feature and requirement,
the `doc:line` citation, and the exact call that closes the task.

- The completion contract carries the agent and session, because work a
  subagent does that never lands as a recorded transition is invisible — the
  task stays in progress and nothing attributes it.
- The claim is recorded under the subagent's identity too, so one piece of
  work does not split across two sessions in the audit trail.
- Only ready tasks dispatch, and a refusal says which case applies: already
  done, already claimed and by whom, blocked, or waiting on a named dependency.
- `--dry-run` builds the brief without claiming; `--json` emits it for an
  agent to consume.
- Gaps are surfaced rather than papered over: a task with no citation, no
  acceptance criteria, or nothing but a title warns on stderr.

MCP schema 3.2.0.

### Added — drift as a CI gate

- `roady drift detect --fail-on <severity>` controls what makes the command
  exit non-zero. Without it any drift fails the build, including a
  low-severity note nobody intends to act on this week — and a gate that
  blocks a merge on noise gets switched off, which makes it no gate at all.
- Everything found is still printed; the threshold changes only the exit code.
  When drift is found below the threshold the command says so, rather than
  exiting zero silently and leaving the operator unsure the threshold applied.
- An unrecognised severity string still counts at the lowest threshold, so a
  typo cannot quietly remove an issue from every gate.
- `docs/spec-to-pr.md` documents a pull-request gate and a merge-time job that
  opens a follow-up issue instead of failing a build nobody sees.

### Added — cross-project task dependencies

An org-level plan can express that a task waits on work in another
sub-project: `@feature-auth:task-signup` in `DependsOn`.

- `planning.ParseDependencyRef` handles the canonical `@project:task` form and
  the sigil-less `project:task` that predates it, since rejecting the latter
  would silently reinterpret a real cross-project edge as a dangling local one.
- Readiness resolves external edges against the named sub-project's state.
  Previously an external reference was passed to the *local* state lookup,
  which reported "pending" because no such local task existed — pinning the
  task as blocked forever with no way to resolve it.
- Unresolvable and incomplete external dependencies both block, and the
  resolver distinguishes them: a reference that cannot be found is a broken
  plan, not work in progress.
- DAG cycle detection now skips external edges deliberately rather than by
  accident — the previous code tolerated them only because it silently ignores
  any dependency it cannot resolve.

## [0.17.0] - 2026-08-01

Audit trails become answerable by the agents they were built for.

### Added

- MCP tool `roady_audit_trail`. The evidence trail was CLI-only, so the agents
  the GRC work was built for could not ask for one without shelling out.
  Accepts `task_id`, `agent`, and `session_id` (combinable) plus a `since`
  window. MCP schema is now 3.1.0.
- `sdk.Client.AuditTrail` exposes it to SDK consumers.
- `AuditTrailService` is wired into `AppServices` rather than constructed
  inline by the CLI, so both surfaces share one instance.

### Fixed

- `roady status` printed `(v)` for a project whose spec carries no version,
  and would render a non-numeric version as `vplanned`. The parenthetical is
  now omitted when there is no version to show.

## [0.16.0] - 2026-08-01

Found by running Roady against itself. Every item here was invisible to a
green build and a passing test suite.

**Behaviour change worth reading before upgrading:** `roady drift detect` can
now report drift — and exit non-zero — on projects that previously reported
clean, because it detects plans the repository has left behind. If you gate CI
on its exit code, expect stale-plan projects to start failing. That is the
feature working; refresh the plan or archive it.

### Fixed — `plan prune` left orphaned execution state

`roady plan prune` removed tasks from `plan.json` and left their entries in
`state.json`, so the two files disagreed about what the project consisted of
and nothing reconciled them. Roady's own repository carried 113 such entries.
Prune now drops state for tasks it removed — the history lives in
`events.jsonl` and is untouched — and writes nothing when there is nothing to
drop, so a no-op prune does not bump the state version and provoke a spurious
locking conflict. The audit event records how many tasks were pruned and
retained.

Both writers to `events.jsonl` now stamp `hash_algo`. Only `AuditService` did
initially, which left half the log unversioned and defeated the point of
versioning it. A test pins the two constants together across packages.

### Fixed — the audit chain could not verify its own history

Dogfooding `roady audit verify` on Roady's own repository found 105 integrity
violations in a log that had never been reported as broken. None were
tampering. Three separate causes:

- **Two hash functions wrote to one log.** `events.BaseEvent` hashes Type and
  AggregateID; `domain.Event` hashes Action. Any event carrying an aggregate
  ID verified under one and failed under the other. Verification now accepts
  either scheme.
- **A shell script appended raw JSON.** `scripts/release.sh` wrote entries
  with no hash and no `prev_hash` straight into the chained log — 12 of them
  over several months. It no longer does, and unhashed entries are reported
  as *outside the chain* rather than as tampering.
- **The hash algorithm changed under existing events.** Commit `fe1c290`
  folded `canonicalJSON` into the digest, so every earlier event with
  non-trivial metadata stopped reproducing its hash. 73 entries are affected
  and cannot be cryptographically verified.

Events now carry `hash_algo`, so the next algorithm change is recognised
rather than mistaken for an attack, and verification reports *cannot verify*
for an unknown algorithm. `docs/audit-grc.md` states plainly that pre-change
history is unverifiable, instead of implying the whole trail is sound.

### Added — staleness drift

`roady drift detect` now reports a plan the repository has left behind.

Every other check compares Roady's own artifacts against each other, so a
plan nobody edits stays internally consistent forever while the code moves
on. Roady's own repository demonstrated the blind spot: 55 commits and seven
releases past a plan marked 113/113 done, spec still titled "v0.11.0", and
drift detection reported *"No drift detected. Project is in a healthy
state."*

- New `drift.CategoryStale` and `DriftDetector.DetectStalenessDrift`.
- Judged by commits rather than file timestamps, since a fresh clone
  rewrites mtimes and would report every checkout as drift. Commits touching
  `.roady/` are excluded, so a project cannot stay "fresh" by only editing
  its own bookkeeping.
- Severity scales with divergence; a quiet repository is never stale, and
  when git is unavailable the check stays silent rather than guessing.

## [0.15.0] - 2026-08-01

Roady stops calling language models, and MCP tool failures become readable
to the agent that triggered them. Both are breaking.

MCP schema version is now **3.0.0** (see `docs/mcp-schema-changelog.md`);
`pkg/sdk` requires major 3. An SDK pinned to major 2 will refuse to connect,
by design.

No API key is needed for anything any more.

MCP schema version is now **3.0.0** (see `docs/mcp-schema-changelog.md`);
`pkg/sdk` moves to `SupportedSchemaMajor = "3"` to match.

### Removed — leftover AI configuration

End-to-end evaluation found `roady ai configure` and the AI half of
`roady config wizard` still writing `.roady/ai.yaml` — configuring a provider
that nothing reads any more. A user could set one up and never learn why it
had no effect. Both are gone, along with `internal/infrastructure/config`.

`CLAUDE.md` and `docs/integrations.md` still documented `pkg/ai/`, `ai.yaml`,
and `ROADY_AI_PROVIDER`. `CLAUDE.md` is the file agents read to work on this
repo, so it was actively misdirecting them.

### Fixed — MCP tool errors reach the agent

Every tool reported failures as JSON-RPC protocol faults, so the library
replaced Roady's message with `-32603 "internal error"` and logged the real
text to stderr where no agent could see it. An agent calling a tool without a
default rate configured was told "internal error" and had nothing to act on.

Tool-execution failures are now returned the way the MCP spec intends — a
normal result carrying `isError` with the message as readable content.
Protocol errors are reserved for malformed requests. 112 call sites, and 18
handlers had their return type widened to carry a result.

Validated by calling all 53 tools over stdio: 53/53 function, and every
failure message now arrives intact.

### Changed — BREAKING: Roady no longer calls language models

Roady embedded provider clients and ran inference itself. An agent invoking
Roady already has a model, a key, a budget, and more context than Roady can
reconstruct from files — so a second model meant a second credential, a
second bill, and a worse answer.

The model-assisted operations survive as prompt builders: Roady assembles
the context and returns it, the caller runs inference, and results come back
through the named write-back tool. See `docs/prompts.md`.

- **Removed** `pkg/ai` and the Anthropic / OpenAI / Gemini / Ollama clients,
  `pkg/domain/ai`, `AIPlanningService`, `.roady/ai.yaml`, `ROADY_AI_PROVIDER`
  / `ROADY_AI_MODEL`, and all API-key handling. No key is needed for anything.
- **Changed** `roady_plan_decompose`, `roady_explain_spec`, `roady_review_spec`,
  `roady_query`, `roady_suggest_priorities`, and `roady_explain_drift` to
  return a prompt request (`operation`, `system`, `prompt`, `expected_format`,
  `write_back`, `guidance`) instead of model output. These now work with no
  configuration at all.
- **Changed** the matching CLI commands to print the prompt on stdout and the
  framing on stderr, so it pipes cleanly. `--json` emits the whole request.
- **Removed** `roady_cost_estimate` — Roady spends no tokens and cannot
  project a bill for a model it does not call.
- **Removed** `roady spec parse` and `roady spec analyze --reconcile`, whose
  only purpose was having a model structure text.
- **Changed** `roady watch --auto-sync` to regenerate with the deterministic
  planner. An unattended file watcher is the last place that should silently
  spend tokens.
- `allow_ai: false` still refuses these operations; the intent behind it does
  not change because inference moved to the caller.

## [0.14.1] - 2026-08-01

Patch release so the published tag sits on a commit with green CI. No
behaviour change for anyone using the CLI or MCP server.

### Fixed

- `AuditTrailService.BuildTrail` dereferenced the event-sourced audit
  service unconditionally, while `NewAuditTrailService` documents every
  collaborator except plan as optional — passing nil panicked. Both audit
  implementations now reduce to a normalised entry shape, so a nil
  event-sourced service falls back to the plain `AuditService`, which holds
  the same events. The CLI always passed a non-nil service, so this was
  unreachable from the shipped binaries.
- `.gitignore`'s bare `dist/` rule matched
  `internal/infrastructure/mcp/dist/`, silently dropping new MCP App
  artifacts from the index. This is why `ui://roady/billing` shipped
  registered but missing.

### Added

- Test coverage for the service entry points and the four new command
  runners, restoring the coverage policy gate (application 83.2%,
  infrastructure 77.2%).

## [0.14.0] - 2026-08-01

Coordination and stakeholder reporting without a UI, agent-traceable audit
trails, and bidirectional tracker sync. Three breaking changes, all listed
below.

MCP schema version is now **2.0.0** (see `docs/mcp-schema-changelog.md`).
`pkg/sdk` moves to `SupportedSchemaMajor = "2"` to match; an SDK build
pinned to major 1 will refuse to talk to a v0.13 server, by design.

### Added — coordination

- `roady task mine`, `roady task assigned <name>`, and `roady task unassigned`
  make assignment readable. Previously `roady task assign` wrote an owner that
  nothing could query back, so "who is working on what" had no answer.
- MCP `roady_tasks` gains an `assignee` filter and an `unassigned` status.
- `policy.max_wip_per_owner` caps in-progress work per person. The existing
  project-wide `max_wip` let one person hold the entire allowance.
- `policy.enforce_team_roles` (default `false`) makes `.roady/team.yaml` a
  guard rather than documentation — a listed viewer can no longer transition
  tasks. Only actors present in the roster are checked, so unlisted actors and
  existing projects are unaffected.

### Added — stakeholder reporting

- `roady report` renders progress, forecast, risks, ownership, and a change
  log as Markdown, self-contained HTML (~5KB, no scripts or external
  requests, light/dark aware, printable), or JSON. `--since` accepts `7d`,
  `2w`, or an absolute date.
- `roady notify digest` sends one chat-sized progress summary through
  configured adapters instead of a message per domain event. Supports
  `--dry-run`, `--adapter`, and `--since`.
- Completion estimates are withheld below three velocity data points rather
  than printing a date nobody should plan around.

### Added — audit trails for GRC

- `roady audit trail [task-id] [--agent X] [--session Y] [--since 30d]`
  produces an evidence trail: chain-integrity status, findings, the task's
  evidence and spec citation, who acted, and every recorded event. Markdown
  or JSON. Exits non-zero when chain verification fails, so it can gate CI.
- Every event now records the agent and session behind it. Resolution:
  `ROADY_SESSION_ID` / `ROADY_AGENT`, then runtime detection (Claude Code,
  Cursor, Codex, Gemini CLI), plus the surface (`cli` / `mcp` / `plugin`).
  A session is minted once per process, so one MCP server run groups an
  agent's whole conversation. Previously every agent recorded as the literal
  string `ai-agent`, making "which agent did this?" unanswerable.
- MCP `roady_transition_task` accepts `session_id` and `agent`; a
  caller-supplied identity overrides the ambient process one.
- `docs/audit-grc.md` documents what a trail attests — **a tamper-evident
  record of what was asserted, not proof of identity**, since actor and agent
  are caller-supplied and unauthenticated.

### Removed — BREAKING

- Stale duplicate docs: `docs/roadmap.md` (superseded by `ROADMAP.md`,
  and whitespace-corrupted — 178 of 232 lines were blank) and
  `docs/small.md` (a truncated copy of `docs/vision.md`).
- The web dashboard is gone: `roady dashboard serve`, `roady dashboard
  open`, the `/kanban` and `/org/kanban` boards, `/api/*` endpoints, the
  SSE stream, action endpoints, and the shared-token auth. The whole
  `pkg/infrastructure/dashboard` package and `docs/dashboard.md` are
  removed.

  Rationale: an agent can render and update a human-readable view from
  the same data through Roady's MCP Apps, and people who are not in an
  agent client are better served by a document than by a server they
  have to reach. Replacements:

  - `roady report --format html -o status.html` — shareable progress
  - `roady notify digest` — push a summary to a channel
  - `roady dashboard` — the interactive TUI, unchanged

### Added — parallel collaboration

- `roady audit verify` treats the event log as a hash-linked graph instead
  of a strict sequence. Two people appending concurrently produced branches
  that union-merge cleanly but failed verification, which made parallel work
  impossible. Nothing is given up: each event's hash already covers its own
  content and its parent reference, so tampering and reparenting are still
  caught, and a removed event still leaves a dangling parent.
- `.gitattributes` marks `events.jsonl` `merge=union` so git merges it
  instead of conflicting.
- `LoadEvents` deduplicates by event ID so a line reproduced by a union
  merge cannot double-count in velocity, cost, or task projections.
  Verification reads the raw log via `LoadEventsRaw` and still reports
  duplicates.
- `roady state rebuild [--dry-run]` reconstructs `state.json` by replaying
  the log. `state.json` is a whole-file document and still conflicts in git;
  it is derived data, so the resolution is to keep either side and replay.
  The replay is idempotent and order-independent.

### Changed — MCP agent experience

- Every MCP tool now carries behaviour annotations (`readOnlyHint`,
  `destructiveHint`, `idempotentHint`, `openWorldHint`). None did before,
  and the spec's defaults are pessimistic — an unannotated tool is assumed
  not read-only and potentially destructive, so ~30 pure read tools were
  telling every client that reading a plan might destroy something.
  Classification is accurate rather than convenient: the AI tools are
  deliberately *not* marked read-only because they record token usage to
  the audit log, and plan generation / drift acceptance are marked
  destructive because they overwrite state that cannot be recovered.
- Tests fail the build if a tool is registered without a classification,
  if a classification outlives its tool, or if the judgement calls above
  are reversed.

### Removed — BREAKING (MCP)

- The five deprecated tool aliases from v0.10.0 are gone:
  `roady_get_ready_tasks`, `roady_get_blocked_tasks`,
  `roady_get_in_progress_tasks` (use `roady_tasks` with `status`),
  `roady_sticky_drift` (use `roady_drift_recurring`), and
  `roady_smart_decompose` (use `roady_plan_decompose`).
  Tool definitions cost context in every agent session: the surface was
  ~11,000 tokens, of which these five were ~900. Duplicate tools also
  degrade tool-selection accuracy. Now 54 tools, ~10,200 tokens.
  `pkg/sdk` is repointed at the canonical tools; its method signatures are
  unchanged, so SDK consumers need no edit.

### Added — bidirectional tracker sync

- `roady sync` now writes Roady's status back to the external tracker.
  `Syncer.Push` was implemented by all seven plugins but called from
  nothing, so sync was read-only despite the docs claiming otherwise.
  `--no-push` restores pull-only behaviour.
- Inbound sync honours all five statuses. Previously only `done` and
  `in_progress` were mapped and `blocked`/`pending`/`verified` were
  silently dropped, so a task blocked in Jira stayed pending in Roady.
- `planning.EventForTransition` / `planning.PathToStatus` reverse-map the
  FSM, so a status the tracker reports is reached by walking real
  transitions rather than being written past the state machine.

### Fixed

- All 14 committed MCP App artifacts were stale, built against older
  dependencies. Rebuilt, and CI now rebuilds them on every run and fails
  on drift — nothing previously verified that the committed HTML matched
  `app/src`, which is how they went stale unnoticed.
- The website still advertised the removed web dashboard (`roady
  dashboard serve`, a "Live Kanban" feature card, and a `/org/kanban`
  reference). Replaced with `roady report` and `roady audit trail`.
- `ui://roady/billing` was registered as an MCP App but its built file was
  never committed, so every request for it failed at runtime. The app is
  now built and shipped, with a test asserting every registered app
  resource is readable.
- Plugin provider inference matched only github/jira/linear, so trello,
  asana, and notion all filed task links under `external` and collided in
  `ExternalRefs`. All six are recognised, and custom plugins derive a
  stable name from their binary.

- Service-load warnings printed to stdout, corrupting `--json` output on every
  command that offers it. They now go to stderr.
- `roady task start` resolved the actor from `USER` while `roady task mine`
  used `ROADY_USER` then `git user.name`; ownership and the new per-owner
  guards disagreed about identity. Both now share one resolver.

## [0.12.0] - 2026-05-16

Four polish features on top of v0.11.3's Kanban. All backward-compatible.

### Added — Reopen action + DnD transition

- New `TaskService.ReopenTask` + `POST /actions/task/reopen` move a Done or Verified task back to Pending.
- Done cards on `/kanban` get a **↺ Reopen** button.
- DnD adds Done → Backlog and Done → Ready transitions (both call reopen).

### Added — Live updates over Server-Sent Events

- New `GET /events` SSE stream emits a `task-changed` event after every successful task transition. The board reloads within ~200 ms of the change instead of waiting on the meta-refresh.
- Live indicator in the header reflects connection state.
- Meta-refresh kept as fallback (now 60 s) for browsers without `EventSource`.
- 25 s heartbeat keeps the stream alive through proxies (Cloudflare, nginx).

### Added — Cross-project Kanban actions (DnD on `/org/kanban`)

- Cards on `/org/kanban` are now draggable. Drops route the mutation to the right sub-project's `TaskService` via the new `OrgTaskActions` resolver.
- Action endpoints accept optional `project_path` and `project` form fields; absent → defaults to the server-default `TaskActions`, present → routes through `OrgTaskActions.ResolveTaskActions`.
- Wired automatically by `roady dashboard serve`.

### Added — Dashboard auth token

- New `--auth-token <value>` flag on `roady dashboard serve|open` (env: `ROADY_DASHBOARD_TOKEN`) protects every dashboard request with a shared bearer token.
- Token accepted three ways: `Authorization: Bearer <t>`, `Cookie: roady_token=<t>`, or `?token=<t>` (one-time handshake: sets the cookie, redirects to strip the secret from the URL bar).
- Constant-time comparison; secure cookie on TLS / X-Forwarded-Proto.
- Empty token = public (backward-compatible).

## [0.11.3] - 2026-05-16

### Added — Drag-and-drop on the Kanban board

- Cards on `/kanban` are now draggable between columns. Drop a card on the target column to transition the task — no need to hunt for the right button.
- Valid transitions (mapped to existing POST endpoints): Ready → In Progress (start), In Progress → Done (complete), In Progress → Blocked (block), Blocked → In Progress (unblock).
- Visual feedback: target column outlines green for allowed drops, red for disallowed transitions (e.g. dragging a Done card onto Blocked is a no-op).
- Buttons remain available — drag-and-drop is additive, not a replacement. Server reloads on drop so the board reflects the new authoritative state.
- Vanilla HTML5 DnD; no client library. Only renders when task actions are wired (`Server.EnableTaskActions`); read-only boards stay read-only.

## [0.11.2] - 2026-05-16

### Added — Interactive Kanban (task action buttons)

- The `/kanban` board is no longer read-only. Cards now render contextual buttons by column: **Ready → Start**, **In Progress → Complete / Block**, **Blocked → Unblock**.
- New POST endpoints: `/actions/task/start`, `/actions/task/complete`, `/actions/task/block`, `/actions/task/unblock`. Form-encoded, sender redirected back to the referring page.
- Wired automatically by `roady dashboard serve` via the existing `TaskService`. No extra flags.
- Backward-compatible: if a custom server is constructed without `EnableTaskActions`, the action routes stay unregistered and the board is read-only.

## [0.11.1] - 2026-05-16

Adds the cross-project Kanban view that ties together v0.11.0's nested
sub-projects + per-project Kanban features. One agent, many feature
streams, one live board.

### Added — Cross-project Kanban (`/org/kanban`)

- New `/org/kanban` route on the dashboard renders every project under the workspace root — the root project plus every sub-project under `.roady/projects/<name>/` — merged into one five-column board.
- Cards are tagged with their origin project label so it's clear which row each task belongs to.
- New `/api/org/kanban` JSON endpoint exposes the same board for external tools.
- Header strip lists every discovered project with task and done counts.
- Auto-refreshes every 30s.
- Wired automatically by `roady dashboard serve`; no extra flags.

## [0.11.0] - 2026-05-16

Adds two user-facing surfaces that lay the groundwork for an agent
managing many parallel feature streams in one repo: nested sub-projects
and a live Kanban view. Both are fully backward-compatible.

### Added — Nested sub-projects

- A single repository can now host multiple Roady projects side-by-side under one `.roady/` directory by placing each named sub-project at `.roady/projects/<name>/`. See `docs/rfcs/0001-nested-projects.md`.
- New global CLI flag `--project / -P <name>` (env: `ROADY_PROJECT`) scopes every command to a named sub-project. With no flag, commands target the repo's root project, exactly as before.
- New MCP request field `project` (optional, alongside the existing `project_path`) routes tool calls to a sub-project. `AppServices` are cached per `(path, project)` key.
- `roady discover` and `roady org status` now surface sub-projects in addition to root projects.
- New storage constructor `storage.NewFilesystemRepositoryForProject(root, name)` plus helpers `ProjectBase()`, `SubProject()`, `IsSubProject()`. The legacy `NewFilesystemRepository(root)` continues to return a root-project repository unchanged.
- New `OrgService.DiscoverProjectsWithSub()` returns both root projects and sub-projects; legacy `DiscoverProjects()` is kept and unchanged in shape.
- Backward-compatible: existing flat `.roady/` repos continue to work unchanged. No data migration required.

### Added — Kanban dashboard view

- New `/kanban` route on the web dashboard (`roady dashboard serve`) renders the project's tasks across five status columns: **Backlog · Ready · In Progress · Blocked · Done**. Auto-refreshes every 30s.
- "Ready" computes dependency satisfaction so unblocked pending tasks surface separately from backlog items waiting on upstream work. "Done" rolls Verified into Done.
- New JSON endpoint `/api/kanban` returns the same board for external tools / IDE plugins / CI.
- Nav bar across dashboard pages gains a Kanban link.

## [0.10.1] - 2026-05-03

Patch release. No user-facing feature changes. Closes audit gaps flagged before the public launch wave.

- Plugin builds (`asana`, `github`, `mock`, `notion`, `trello`) added to GoReleaser. Every plugin now ships in the bundled release archive (previously only `linear` and `jira` shipped).
- CI gains a `golangci-lint` job. Full repo on main pushes; `--new-from-rev=origin/main` on PRs to avoid drowning new contributions in pre-existing warnings.
- New `release-smoke-test` CI job downloads the freshly published Linux/amd64 archive, runs `roady --version` and `roady demo` against it, fails the workflow on any error.
- Cloud waitlist form replaced its hidden-localStorage backend with a transparent `mailto:` fallback. No more form-without-a-server pattern.
- New GitHub Pages workflow (`.github/workflows/website.yml`) auto-deploys the Astro site on every main push affecting `website/`, `README.md`, or `docs/`.
- This `CHANGELOG.md` extended through v0.10.
- `fix(ci)`: website deploy uses Node 22 for Astro 5+ compatibility.
- `fix(ci)`: pin golangci-lint to `@latest` for go 1.26 compatibility.

## [0.10.0] - 2026-05-03

Bundles the v0.9 + v0.10 cycles. v0.9 was cut as a soft release and never tagged.

### Added — v0.9.0 Activation & Clarity

- `roady --help` grouped by user intent (Get Started / Track & Report / Integrate / Admin) via cobra command groups.
- `roady init` defaults to interactive wizard in a TTY (proper isatty check); `--non-interactive` flag for CI; next-step CTA on completion.
- `roady demo` command — scaffolds a pre-seeded sample with intentional spec/lock divergence, runs drift detect. Sub-second aha for first-time visitors.
- `roady status` empty-state ladder (`uninitialised` / `no-spec` / `no-plan`) with actionable next-step hints.

### Added — v0.10.0 AI Quality & Telemetry

- Eval harness (`evals/`) over the planning pipeline: golden fixtures (cli-tool / web-api / multi-feature), AI planner contract via programmable mock, drift precision/recall corpus. Opt-in real-provider matrix via `-tags evals_ai`.
- `Task.Origin` provenance (`heuristic | ai | human`) with source-doc citations propagated end-to-end (`from doc:line` shown in `roady status`).
- Native streaming via `OnToken` callback on `ai.CompletionRequest`. Real SSE / NDJSON wiring for Anthropic, OpenAI, Gemini, Ollama. AI service auto-routes via `ai.WithOnToken` context helper. CLI prints streamed tokens live; MCP forwards as progress notifications.
- `Confidence` and `Sources` on `CompletionResponse`. Real providers populate `Confidence` from natural stop signal.
- MCP tool consolidation: parameterised `roady_tasks` (status enum) supersedes the three legacy `roady_get_*_tasks` tools, kept as deprecation aliases. Canonical `roady_plan_decompose` and `roady_drift_recurring` aliases for off-pattern names.
- `roady_cost_estimate` MCP tool — pre-flight token + USD projection with pricing table for Anthropic / OpenAI / Gemini.
- Unified `roady notify` namespace (add/list/test/remove). `roady messaging` and `roady webhook notif` retained as deprecation aliases.
- AI command progress + clean cancellation via shared `withAIProgress` wrapper across the five AI CLI surfaces.

### Changed — v0.11 Positioning

- New positioning: "planning memory for AI coding agents" (treated as hypothesis pending real ICP validation; see `docs/positioning.md`).
- README rewritten around a single 5-step workflow.
- `docs/positioning.md`, `docs/vs.md`, `docs/advanced.md`, `ROADMAP.md` shipped.
- Astro website hero / definition / features / commands / MCP / integrations sections realigned with the new positioning.

### Fixed

- TTY detection used `os.ModeCharDevice` which returned `true` for `/dev/null` on Linux, breaking the e2e test on CI by silently triggering the interactive wizard. Switched to `go-isatty` for proper termios check.
- Pre-existing `readStdin` bug in `cli/spec.go` that always returned `""`.
- 40 `errcheck` lint warnings on writer outputs across v0.10 additions.

### Security

- All open dependabot advisories closed (postcss XSS, astro XSS, astro allowlist bypass).

### Breaking

- None. Every deprecated MCP tool name continues to work.

## [0.9.2] - 2026-03-24

Patch release. See [GitHub release notes](https://github.com/felixgeelhaar/roady/releases/tag/v0.9.2).

## [0.9.1] - 2026-03-24

Patch release. See [GitHub release notes](https://github.com/felixgeelhaar/roady/releases/tag/v0.9.1).

## [0.9.0] - 2026-03-21

See [GitHub release notes](https://github.com/felixgeelhaar/roady/releases/tag/v0.9.0).

## [0.8.0] - 2026-03

See [GitHub release notes](https://github.com/felixgeelhaar/roady/releases/tag/v0.8.0).

## [0.7.3] - 2026-02-17

See [GitHub release notes](https://github.com/felixgeelhaar/roady/releases/tag/v0.7.3).

## [0.7.0] - 2026-02

See [GitHub release notes](https://github.com/felixgeelhaar/roady/releases/tag/v0.7.0).

## [0.6.3] - 2026-02-08

### Fixed

- Propagate actual error details in `roady_transition_task` and `roady_assign_task` MCP handlers instead of returning generic messages ([#3](https://github.com/felixgeelhaar/roady/issues/3))
- Initialize task status to `pending` when `SetTaskOwner`, `AddEvidence`, or `SetExternalRef` creates a new entry in the task states map, preventing broken transitions on tasks assigned before their first status write

## [0.6.2] - 2026-02-03

### Fixed

- Fix undefined label in spec MCP app visualization (title vs name mismatch)
- Fix undefined `has_drift` field in drift MCP app (derive from issues array length)

## [0.6.1] - 2026-02-01

### Fixed

- Fix burndown chart dipping below zero on completed projects
- Enable Vue runtime compiler and remove TypeScript syntax from templates

## [0.6.0] - 2026-02-01

### Added

- Org-level dashboard aggregating status across multiple Roady projects
- fsnotify-based file watching replacing polling
- Plugin contract testing for Syncer interface
- Reliable webhook delivery with retry
- Org policy inheritance with child project overrides
- Cross-project drift detection
- Plugin registry with versioning and health monitoring
- Pluggable messaging adapters (Slack support)
- Realtime event streaming via SSE
- Selective watch patterns with include/exclude globs
- Auto-sync workflows on file changes
- Shell completions for bash/zsh/fish/powershell
- Structured CLI error types with actionable hints
- Interactive config wizard for `ai.yaml` and `policy.yaml`
- Guided onboarding with starter templates (minimal, web-api, cli-tool, library)
- Versioned MCP tool schema with backward-compatible evolution
- Public Go SDK client package (`pkg/sdk/`)
- OpenAPI 3.0 spec generation from MCP tools
- Typed SDK request/response helpers
- Task assignment with owner field
- Role-based access control (`team.yaml`)
- Optimistic locking for concurrent state modifications
- Git-based workspace sync (push/pull)
- AI spec quality review with completeness scoring
- AI priority suggestions from dependency analysis
- Context-aware task decomposition with codebase scanning
- Natural language query interface for project status
- Interactive D3.js MCP app visualizations (org, sync, forecast, git-sync, and 10 others)

### Fixed

- Move roady-sync example out of workflows to prevent CI execution

## [0.5.0] - 2026-01-30

### Added

- Event-sourced audit in production with `FileEventStore` and `InMemoryEventPublisher`
- Domain event dispatcher with `LoggingHandler`, `DriftWarningHandler`, and `TaskTransitionHandler`
- Live velocity projection subscribing to event publisher for real-time updates
- D3.js interactive visualizations across 10 MCP apps (donut, force-directed graph, arc gauge, horizontal bars, line chart, collapsible tree, swimlane)
- Vue 3 + D3.js app source with Vite build pipeline and `apps.go` embed directive

### Changed

- `InitService` and `DebtService` now accept `domain.AuditLogger` interface instead of concrete `*AuditService`
- `BaseEvent` includes `Action` field for backward-compatible JSON serialization
- `FileEventStore` defers directory creation to first write, avoiding interference with `IsInitialized()` checks
- Deduplicated `BuildAppServices` into shared `buildServicesWithProvider` helper

### Fixed

- User-friendly MCP errors replacing raw Go error strings
- FlexBool/FlexInt types accepting both native and string JSON values
- Embedded MCP app dist files committed for CI `go:embed` compatibility

## [0.4.1] - 2026-01-19

### Fixed

- Patch release with minor fixes (see [v0.4.0...v0.4.1](https://github.com/felixgeelhaar/roady/compare/v0.4.0...v0.4.1))

## [0.4.0] - 2026-01-16

### Added

- GitHub Actions CI integration
- Web dashboard for plan visualization
- Event sourcing for audit trail
- gRPC transport for plugin communication and MCP
- Push method on Syncer interface for bidirectional sync
- Notion, Asana, and Trello plugins
- Push support for Linear, GitHub, Jira, and mock plugins
- Interactive TUI for plugin configuration with auto-install
- Per-plugin configuration file support
- HTTP webhook server for real-time sync
- Marketing website migrated to Astro with Vue

### Changed

- MCP wiring refactored with split AI config
- Phase 3 and Phase 4 code quality improvements

### Fixed

- CI builds binary to `dist/` for e2e tests
- Website `.nojekyll` for GitHub Pages compatibility

## [0.3.0] - 2026-01-13

### Added

- Drift accept command for acknowledging intentional spec divergence

## [0.2.1] - 2026-01-13

### Changed

- Expose core packages in `pkg/` to enable library usage
- Inject version flags in goreleaser config

## [0.2.0] - 2026-01-13

### Added

- Jira plugin for bidirectional sync
- Linear plugin with external task linking
- External refs on task state for plugin integration
- Interactive dashboard (`roady dashboard`) TUI for visualizing plans and drift
- Dynamic policy engine with configurable `.roady/policy.yaml`
- Plugin architecture with gRPC-based Syncer interface
- Smart plan injection via `roady_update_plan` MCP tool
- GoReleaser for multi-platform builds and Homebrew distribution
- Release automation for GitHub and Homebrew

## [0.1.0] - 2026-01-13

### Added

- Core domain models: Spec, Plan, Task, Drift
- Spec ingestion from Markdown (`roady spec import`)
- Spec locking (`.roady/spec.lock.json`) for immutable planning boundaries
- Plan reconciliation merging new specs without destroying existing task state
- Drift detection for Spec vs Plan and Plan vs Code
- Audit trail with structured logging to `.roady/events.jsonl`
- MCP server (`roady mcp`) exposing core tools to AI agents
- Resilience via `fortify` integration for filesystem retries
- State management via `statekit` FSM for task transitions

[Unreleased]: https://github.com/felixgeelhaar/roady/compare/v0.30.1...HEAD
[0.30.1]: https://github.com/felixgeelhaar/roady/compare/v0.30.0...v0.30.1
[0.30.0]: https://github.com/felixgeelhaar/roady/compare/v0.29.1...v0.30.0
[0.29.1]: https://github.com/felixgeelhaar/roady/compare/v0.29.0...v0.29.1
[0.29.0]: https://github.com/felixgeelhaar/roady/compare/v0.28.0...v0.29.0
[0.28.0]: https://github.com/felixgeelhaar/roady/compare/v0.27.3...v0.28.0
[0.27.3]: https://github.com/felixgeelhaar/roady/compare/v0.27.2...v0.27.3
[0.27.2]: https://github.com/felixgeelhaar/roady/compare/v0.27.1...v0.27.2
[0.27.1]: https://github.com/felixgeelhaar/roady/compare/v0.27.0...v0.27.1
[0.27.0]: https://github.com/felixgeelhaar/roady/compare/v0.26.1...v0.27.0
[0.26.1]: https://github.com/felixgeelhaar/roady/compare/v0.26.0...v0.26.1
[0.26.0]: https://github.com/felixgeelhaar/roady/compare/v0.25.0...v0.26.0
[0.25.0]: https://github.com/felixgeelhaar/roady/compare/v0.24.0...v0.25.0
[0.24.0]: https://github.com/felixgeelhaar/roady/compare/v0.23.0...v0.24.0
[0.10.0]: https://github.com/felixgeelhaar/roady/compare/v0.9.2...v0.10.0
[0.9.2]: https://github.com/felixgeelhaar/roady/compare/v0.9.1...v0.9.2
[0.9.1]: https://github.com/felixgeelhaar/roady/compare/v0.9.0...v0.9.1
[0.9.0]: https://github.com/felixgeelhaar/roady/compare/v0.8.0...v0.9.0
[0.8.0]: https://github.com/felixgeelhaar/roady/compare/v0.7.3...v0.8.0
[0.7.3]: https://github.com/felixgeelhaar/roady/compare/v0.7.0...v0.7.3
[0.7.0]: https://github.com/felixgeelhaar/roady/compare/v0.6.3...v0.7.0
[0.6.3]: https://github.com/felixgeelhaar/roady/compare/v0.6.2...v0.6.3
[0.6.2]: https://github.com/felixgeelhaar/roady/compare/v0.6.1...v0.6.2
[0.6.1]: https://github.com/felixgeelhaar/roady/compare/v0.6.0...v0.6.1
[0.6.0]: https://github.com/felixgeelhaar/roady/compare/v0.5.0...v0.6.0
[0.5.0]: https://github.com/felixgeelhaar/roady/compare/v0.4.1...v0.5.0
[0.4.1]: https://github.com/felixgeelhaar/roady/compare/v0.4.0...v0.4.1
[0.4.0]: https://github.com/felixgeelhaar/roady/compare/v0.3.0...v0.4.0
[0.3.0]: https://github.com/felixgeelhaar/roady/compare/v0.2.1...v0.3.0
[0.2.1]: https://github.com/felixgeelhaar/roady/compare/v0.2.0...v0.2.1
[0.2.0]: https://github.com/felixgeelhaar/roady/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/felixgeelhaar/roady/releases/tag/v0.1.0
