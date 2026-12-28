# Private tasks

Some work should not be in a public repository: a security finding, a name, a
deadline. A private task is kept outside the repository:

    roady add "Rotate the leaked key" --private --priority high --label security
    roady triage accept private-1a2b3c4d
    roady task start private-1a2b3c4d

It has a random id, which `roady task …`, `roady edit` and `roady triage` take.

`roady status`, `roady next`, `roady triage`, `roady task list` and its short
forms show private tasks, marked `(private)`; `--public` leaves them out. The
figures in `roady status` never count them. `roady next` puts the more important
task first, private or not. The brief an agent gets through the hooks names a
private task only when it is in progress. `roady task accept --all-done` leaves private tasks
out: name them.

**With `--json` private tasks are left out,** because scripts pass on what they
read. `private_left_out` says how many are missing; `--private` includes them.
`roady task list` and its short forms print a plain array, so there the number is
a line on stderr.

- **Keep its id, title and text out of commits, branches and pull requests.**
  roady does not ask for a commit marker. Complete it with `--evidence <sha>`
  when the policy wants a linked commit.
- **It belongs to no feature, requirement or goal,** and can only wait for other
  private tasks. It cannot be split, moved or handed to a subagent.
- **Labels and the policy are the project's.** Define a new label with `roady
  label`; everybody sees it.
- **A public label that is renamed** keeps its old name on a private task. Set the
  new one with `roady edit <id> --label`.
- **Not yet:** MCP does not know private tasks.

**Private tasks are private from git, not from other programs of the same user.**
They are never written into the repository, and roady refuses to write their ids
there. But every program you run can read them, and every clone with the same
remote finds them. They are not encrypted.

## Where they are

In your data directory: `$XDG_DATA_HOME/roady/private`, by default
`~/.local/share/roady/private`, or `%LOCALAPPDATA%\roady\private` on Windows.
Only you can read it. Each project has a folder of its own there. Nothing syncs
it, so another computer does not have it, and a backup of it is up to you.

- **Every clone with the same remote address sees the same private tasks.** The
  remote `origin` counts, or the only remote there is, exactly as it is written:
  a clone over ssh and one over https do not share private tasks.
- **An address that may hold a password or a token is refused,** because roady
  would store it. That includes any user name in an https address.
- **A remote from an included git config file does not count** (`include.path`).
  Clones set up like that each have private tasks of their own.
- **Without a remote,** or with a relative path as its address, the repository
  finds them itself, also after its folder was moved. A change from one relative
  path to another is not noticed.
- **When the remote changes,** roady says so, names both addresses and lets you
  decide whether the tasks come along.
- **Outside git** there are none: without a repository nothing is published.
