# Private tasks

Some work should not be in a public repository: a security finding, a name, a
deadline. roady is getting private tasks for that. The place for them is there;
the commands follow.

**Private tasks are private from git, not from other programs of the same user.**
They are never written into the repository, and roady refuses to write their ids
there. But every program you run can read them, and every clone with the same
remote finds them. They are not encrypted.

## Where they are

In your data directory: `$XDG_DATA_HOME/roady/private`, by default
`~/.local/share/roady/private`, or `%LOCALAPPDATA%\roady\private` on Windows.
Only you can read it. Each project has a folder of its own there. roady does not
sync it, so another computer does not have it.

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
