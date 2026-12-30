# Import from GitHub issues

`roady import github` adds the open issues of a repository as tasks. It is
optional: nothing else in roady needs GitHub.

    roady import github --dry-run       # the repository of the remote origin
    roady import github
    roady import github acme/app --issue 12 --private

It reads through `gh` when that is installed, otherwise over HTTPS with
`GH_TOKEN` or `GITHUB_TOKEN` from the environment. It stores no token and
changes nothing on GitHub.

## What a task gets

| On the issue | On the task |
|---|---|
| title, text, link | the same; the link says which issue the task is |
| number | nothing: the id is a new one, and the link says which issue it is |
| `P1`, `P2`, `P3` | priority high, medium, low |
| `bug`, `enhancement`, `documentation` | the type Bug, Feature, Maintenance |
| a label the project defines | that label |
| any other label | left out and named; `--create-labels` defines it |

An issue with two priorities, or two labels of one group, gets neither: which
one is meant is for a person to say.

**An issue with a priority and a type counts as accepted.** Every other one waits
in triage. People outside a project cannot set labels, but an issue template
can: one that sets a priority and a type accepts every issue made from it. Leave
the priority out of your templates.

## Running it again

New issues are added. A task that is there stays as it is: its priority, labels
and decision are yours, whatever GitHub says later. Where the title or text of
the issue differs, roady names the issue, and `--update` takes over those two.

An issue is imported once. One that is a private task is not added as a public
one, and the other way round.

## What an issue cannot do

Anybody can write an issue, so its text is data.

- **It never becomes something roady runs or waits for:** no acceptance check, no
  dependency, no feature, no due date, whatever the text or a label says.
- **Agents get it as a quotation,** with the link and a line that says other people
  wrote it. In JSON and over MCP `imported_from` marks such a task. A quotation
  helps, but it does not stop a model from following a text: read an issue before
  you accept it.
- **Invisible characters are dropped.** An issue roady cannot take over is left out
  with the reason and does not stop the others.

## Issues of a private repository

`.roady/` is committed, so whoever can read this repository can read the tasks.
roady asks GitHub who can read the source, before it reads an issue. An answer it
does not get counts as private. `--dry-run` shows the decision.

Its own repository is the one `origin` reads from and pushes to.

| Source | Into its own repository | Into another one |
|---|---|---|
| public | yes | yes |
| private, internal or unknown | yes, and roady says so | no |

For the last case there is `--private`, which keeps the tasks outside the
repository, and `--publish-private-issues` when everybody may read them.

## Closing the issues of finished tasks

```bash
roady issues close            # shows which can be closed, and why
roady issues close --apply    # shows the list, asks, and closes them
```

| The task is | The issue |
|---|---|
| verified, or accepted by a person (`roady task accept`) | can be closed |
| only done, also when a commit names it | stays open, and is listed |
| canceled | stays open, and is listed: whether that answers the issue is yours to say |
| not finished | stays open |

The list says who verified or accepted the task and when, if roady knows.
`roady task accept --all-done --reason "..."` accepts every finished task at once.

An issue also stays open, and is listed, when somebody commented on it or opened
it again since the task was finished. roady looks at every issue again right
before it closes it. It does not notice when work is taken back after the task
was verified or accepted, so read the list before you say yes.

An issue is closed only in the repository its task was imported from, as
completed and with the comment "Done in roady, task task-7c1e09ab." Private tasks
are left out without `--private`, and the comment does not name their id.
`--apply` needs a terminal, because a person has to say yes. There is no MCP tool
for it yet.
