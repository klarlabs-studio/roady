# Private tasks

Some work should not be in a public repository: a security finding, a name, a
deadline. A private task is kept outside the repository:

    roady add "Rotate the leaked key" --private --priority high --label security
    roady triage accept private-1a2b3c4d
    roady task start private-1a2b3c4d

It has a random id, which `roady task …`, `roady edit` and `roady triage` take.
`roady task list` shows it, marked `(private)`; `--public` leaves private tasks
out. With `--json` it is the other way round, because scripts pass on what they
read: private tasks are in it only with `--private`, and otherwise a line on
stderr says how many are missing. `roady task accept --all-done` leaves them out
too: name them.

- **Keep its id, title and text out of commits, branches and pull requests.**
  roady does not ask for a commit marker. Complete it with `--evidence <sha>`
  when the policy wants a linked commit.
- **It belongs to no feature, requirement or goal,** and can only wait for other
  private tasks. It cannot be split, moved or handed to a subagent.
- **Labels and the policy are the project's.** Define a new label with `roady
  label`; everybody sees it.
- **Not yet:** `roady status`, `roady next` and the list of `roady triage` do not
  show private tasks, and MCP does not know them.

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
