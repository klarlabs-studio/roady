# RFC 0001: Named Workspaces Under `.roady/projects/<name>/`

Status: Implemented. The selectors below follow [ADR 0005](../adr/0005-projects-and-initiatives.md).

## Summary

Allow a single repository to host separate plans under one `.roady/` directory by placing each named workspace at `.roady/projects/<name>/`. Existing flat repositories continue to work unchanged — their `.roady/` contents form an implicit "root project".

One coding agent can now manage several workspaces in one repository using `--workspace <name>` (CLI) or `workspace` (MCP) without changing directories.

## Motivation

Today, every Roady project owns its own directory. To track work for two related features in the same repository you either:

- Spin up two unrelated workspaces with two unrelated `.roady/` dirs, or
- Cram everything into one plan that mixes contexts.

For an AI coding agent operating across several features at once, neither option is ideal. Agents want a stable on-disk namespace that mirrors the way humans think about features (and that survives context resets).

## Layout

```
repo/
  .roady/                          # root project (unchanged)
    spec.yaml
    plan.json
    state.json
    events.jsonl
    policy.yaml
    rates.yaml
    time_entries.yaml
    projects/                      # named workspaces
      orchard/
        spec.yaml
        plan.json
        state.json
        events.jsonl
        policy.yaml
        ...
      nursery/
        spec.yaml
        plan.json
        ...
```

Workspace names must match `^[a-z0-9][a-z0-9._-]{0,63}$`. The literal name `projects` is reserved (collision with the parent directory).

## CLI surface

The global option `--workspace` / `-W` selects a workspace; `ROADY_WORKSPACE` is the environment fallback. With no flag and no env, commands target the root project.

```bash
# Initialise the repo's root project (unchanged).
roady init --template minimal

# Initialise a feature workspace.
roady -W orchard init --template minimal

# Work in the workspace context.
roady -W orchard spec show
roady -W orchard task ready
roady -W orchard task start <id>

# Or via environment.
export ROADY_WORKSPACE=orchard
roady status
```

## MCP surface

Every tool request struct that already takes `project_path` (path to the repo root) now also takes an optional `workspace` string (workspace name).

```json
{
  "name": "roady_task",
  "arguments": {
    "action": "list",
    "status": "ready",
    "project_path": "/path/to/repo",
    "workspace": "orchard"
  }
}
```

Behaviour:
- `project_path` empty + `workspace` empty → server's default services (root project at the server root).
- `project_path` set + `workspace` empty → root project at the given path.
- `project_path` set + `workspace` set → workspace at `<path>/.roady/projects/<name>/`.
- `project_path` empty + `workspace` set → workspace at `<server-root>/.roady/projects/<name>/`.

Service instances are cached per `(path, workspace)` key.

## Storage layer

`storage.FilesystemRepository` gained an optional workspace field. Two constructors:

```go
storage.NewFilesystemRepository(root)                            // root project
storage.NewFilesystemRepositoryForProject(root, workspaceName)   // workspace
```

Internal API:
- `ProjectBase() string` — returns the on-disk directory for this scope (`<root>/.roady` or `<root>/.roady/projects/<name>`).
- `SubProject() string`, `IsSubProject() bool` — introspection.
- `ResolvePath(filename)` — same contract as before; resolves under `ProjectBase()`.

All higher-level repository methods (SaveSpec, LoadPlan, SaveState, etc.) are unchanged — they delegate to `ResolvePath` which now honours the project base.

## Discovery

> `roady discover`, `roady org`, and `OrgService` were later removed. To select a workspace, use `--workspace` or `ROADY_WORKSPACE` in the CLI, or `workspace` in MCP.

`OrgService.DiscoverProjectsWithSub() ([]DiscoveredProject, error)` walks the tree, returns every `.roady/` it finds AND every workspace under `.roady/projects/<name>/`. The legacy `DiscoverProjects() ([]string, error)` is kept and now returns just the root-project paths.

`roady discover` and `roady org status` surface workspaces with a `(name)` suffix and the on-disk path of the workspace directory.

## Cache key

The MCP server caches `AppServices` per `(repo-root, workspace)` pair, so switching workspaces in flight does not rebuild the full stack for the root project.

## Migration

Add a workspace with the following command.

```bash
roady -W <new-name> init --template minimal
```

For scripts and MCP calls written before the rename, see the [migration notes](../mcp-schema-changelog.md#v700--workspaces).

## Out of scope

- Cross-project task dependencies (`@workspace:task-id` syntax). Tasks remain project-scoped. A follow-up RFC can introduce cross-project references via a new `Dependency` field on `planning.Task`.
- A single org-level dashboard collating workspace Kanban columns. Deferred.
- Renaming or moving workspaces via CLI (today: edit the directory name on disk).

## Backwards compatibility

| Surface | Compatibility |
|---|---|
| Existing flat `.roady/` repos | Unchanged. |
| `storage.NewFilesystemRepository(root)` | Unchanged signature; returns root-project repo. |
| `wiring.NewWorkspace(root)` | Unchanged signature; returns root-project workspace. |
| `wiring.BuildAppServices(root)` | Unchanged signature; targets root project. |
| MCP request structs | `project_path` selects the repository directory. `workspace` selects a named plan there. |


## Tests

- New package tests in `pkg/storage/filesystem_subproject_test.go` cover name validation, path scoping, isolation between root and workspaces, and traversal rejection.
- Updated `pkg/storage/filesystem_test.go` to clarify that nested filenames are still rejected on a root-project repo (workspaces are addressed by constructor, not by passing nested filenames).
- The full test suite remains green.
