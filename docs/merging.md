# Merging branches

Git merges by line. Two branches that each add a task both append to
`plan.json` and raise its version, so git stops, although nothing disagrees.
When it does:

```bash
git merge topic          # stops on .roady/plan.json
roady git resolve        # merges roady's files and stages them
git commit
```

It works the same for a rebase and a cherry-pick. In a rebase git swaps the
sides: `theirs` is your own commit. Agents call `roady_git` with
`action: resolve`; which side is right they have to ask you.

## What it does

| Both sides | Result |
|---|---|
| add tasks | all of them |
| add the same task, or import the same issue | one task |
| import two issues with the same number, of two repositories | refused: give one of them another id by hand |
| change different fields of one task | both changes |
| add or remove dependencies and labels | each addition and removal |
| change the same field, or two labels of one group | a conflict |
| one removes a task, the other changes it | a conflict |
| accept the same task | the earlier decision |
| accept and decline the same task, or decline it for two reasons | a conflict |
| work on the same task | a conflict, unless they got to the same state |
| one finishes a task, the other changes its check | a conflict; unless the check it passed stays, the task is open again |
| one deletes a file, the other changes it | yours to settle with `git add` or `git rm` |

Conflicts are listed with both values. Nothing is written until you settle them
with `--prefer ours` or `--prefer theirs`, which applies to all of them. To mix,
take one side and change the rest with `roady edit` afterwards. `--dry-run` only
shows what would happen.

When git stops on `projects.json`, resolve keeps projects, milestones and
assignments by id. Changes to different fields of a project or milestone
are kept together. Projects added on separate branches with the same name
keep their own ids and both appear in the merge. Two different assignments
for one task are a conflict.
The resulting assignments must point to a project and, if set, a milestone
of that project.

The merged plan is approved when both sides were, or when one side is approved
and the other did not change anything. Otherwise it is pending.

Everything is worked out before the first file is written. If writing fails, the
conflicts are put back and you can run it again. Events recorded since git stopped stay in the log.

A file you settled yourself counts once you `git add` it, and roady leaves it as
it is. `state.json` is the exception: the worktrees share the real one, and the
file in the checkout only repeats it. After `git merge --squash` git does not say what it merged by itself, so
roady compares only the files it stopped on.

It refuses a result that does not hold: tasks that wait for each other, or for a
task the other side removed. It also refuses a plan that has one id twice.

`spec.yaml` and every other file stay yours to merge.

A merge takes over what the other branch says, also that a task is done. Look at
a branch from somebody else before you merge it, as with its code;
`roady audit verify` checks its log.

## Worktrees and clones

The worktrees of a repository share one state, so work finished in one is
finished in all of them, whatever is merged. The `state.json` you commit has the
states of the tasks in your branch's plan only; the shared one keeps the rest,
also through a `roady plan prune` while there are other worktrees. It also keeps what a merge brought
in when you give the merge up afterwards with `git merge --abort`. `roady state
rebuild` brings it back to what the log in this checkout says; look at it with
`--dry-run` first, because work of other worktrees is not in that log.

Two clones do not. When a pull merges cleanly, the tasks another clone finished
are in `events.jsonl` but not in the shared state. `roady state rebuild` brings
them in.
