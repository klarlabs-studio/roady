# Roady MCP (Model Context Protocol) Guide

This guide documents how to integrate Roady with AI agents via the Model Context Protocol (MCP).

## Overview

Roady is a first-class MCP server that exposes deterministic project state, planning capabilities, and drift analysis to AI agents. All MCP tools share the same service layer as the CLI, ensuring consistent behavior and audit trails.

## Transport Options

Roady supports three MCP transport modes:

### 1. stdio (Default)

The standard transport for local AI tool integration. Recommended for Claude Desktop and similar applications.

```bash
# Start in stdio mode (default)
roady mcp
```

**Claude Desktop Configuration** (`~/.config/claude/claude_desktop_config.json`):
```json
{
  "mcpServers": {
    "roady": {
      "command": "roady",
      "args": ["mcp"]
    }
  }
}
```

### 2. HTTP

RESTful transport for web integrations and remote agents.

```bash
# Start HTTP server on port 8080
roady mcp --transport http --addr :8080

# Custom port
roady mcp --transport http --addr :3000
```

**Use Cases:**
- Remote AI agents accessing a central planning server
- Web-based dashboards
- CI/CD pipeline integrations
- Multi-project orchestration

### 3. WebSocket

Bidirectional transport for real-time streaming and long-running sessions.

```bash
# Start WebSocket server
roady mcp --transport ws --addr :8080
```

**Use Cases:**
- Interactive AI assistants requiring real-time updates
- Streaming drift detection results
- Long-running planning sessions with progress updates

---

## Available Tools

Every CLI command that works on a project has an MCP tool: one tool per CLI
noun, with the CLI verbs as its `action`. Eighteen tools.

| Tool | Actions (CLI) |
|------|---------------|
| `roady_next` | — the task in progress, or the one to start: why it exists (doc:line), what done means, dependencies |
| `roady_capture` | — goals, features, requirements and tasks in one write, from one task to a whole plan (`roady capture`, `add`, `edit`, `split`, `move`) |
| `roady_task` | `start` `complete` `block` `unblock` `stop` `reopen` `verify` `check` `dispatch` `list` `renew` — `list` filters by `labels` (has all) and `without_labels` (has none), and `status: open` is everything not done; start claims the task with an expiring lease that `roady_next` renews; `block` with `reason: spec-conflict` or `cannot-complete` hands work that cannot be done as specified to a person — `submit` `return`: [work that waits to be read](coordination.md#waiting-for-review) |
| `roady_plan` | `get` `generate` `import` `prioritize` `decompose` · **`approve` `reject` `prune`** |
| `roady_spec` | `get` `add` `explain` `review` `validate` · **`analyze` `import` `lock`** |
| `roady_drift` | `detect` (`checks: true` re-runs verified tasks' checks) `explain` `semantic` `record` · **`accept`** |
| `roady_state` | `get` · **`rebuild`** |
| `roady_audit` | `verify` `trail` |
| `roady_triage` | `list` `accept` `decline` `snooze` — decide about new tasks; nobody works on one until someone accepts it |
| `roady_label` | `list` `add` `edit` `remove` — label groups and labels, with open and done task counts; put them on tasks with `roady_capture` |
| `roady_goal` | `list` `add` `edit` `render` (ROADMAP.md; replacing a hand edit needs the user) `import` (a hand-kept roadmap file into goals) — the roadmap: goals on now, next or later, shipped or out of scope, with the features serving them |
| `roady_project` | `add` `edit` `list` `show` `milestones` (`milestone_action`: `list` `add` `edit` `remove`) `update` — [projects](advanced.md#projects-and-milestones) and [their updates](advanced.md#project-updates); the text of an update is written into the repository. Put tasks into projects with `project_id` and `milestone_id` on the tasks of `roady_capture` |
| `roady_initiative` | `add` `edit` (with `add_project`, from the repository in `project_path`, and `remove_project`) `list` `show` `update` — [initiatives](advanced.md#initiatives), kept in the user's data directory and never written into a repository |
| `roady_policy` | `check` |
| `roady_git` | `sync` |
| `roady_status` | — progress and tasks; `snapshot: true` for the task ids in each lifecycle bucket; `figures: true` for the [figures](#figures) |
| `roady_query` | — project context for a question, for your model to answer |
| `roady_init` | — initialize planning in a repository |

### Figures

`roady_status` with `figures: true` gives the same answer as
`roady status --figures --json`: dates, counts and pace of tasks and projects,
to draw a timeline or progress from. roady draws nothing.

```json
{"figures": true, "since": "2027-01-04", "by": "week", "private_task_ids": ["private-5f0c2a91"]}
```

`project_id` (empty selects the tasks in no project), `labels` and `status`
narrow it, and `since` and `by` (`day` or `week`) set the period.
`initiative_ids` adds initiatives and cannot be combined with narrowing. Private
tasks and initiatives are in the answer only when asked for by exact id;
`private_included` and `initiatives` say whether they are. Other fields of
`roady_status` are refused with figures, and `since`, `by`, `project_id`,
`initiative_ids` and `private_task_ids` are refused without.

An answer lists at most 500 tasks. When it leaves some out it says how many in
`tasks_left_out`, with a `hint`; counts, pace and periods still include them.
The command line lists them all.

The call writes nothing to a repository. With `initiative_ids`, roady notes in
your data directory where their repositories were found, as the command line
does. [Figures format](adr/0005-projects-and-initiatives.md#figures)

### Select a repository

Pass `project_path` to choose a repository directory. The server uses its
own repository when you omit the field. Each repository has one plan.

```json
{"name":"roady_task","arguments":{"action":"list","status":"ready","project_path":"/path/to/orchard"}}
```

Schema 7.0.0 refuses calls that supply the old `project` selector. Run
`roady project adopt` in the repository to move its separate plans.
[Migration notes](mcp-schema-changelog.md#v700--one-plan-per-repository)

### Decisions need the user

The actions in bold are decisions: approving or rejecting a plan, pruning it,
accepting drift, re-baselining the spec, rebuilding state. An agent may ask
for them, but they run only when **the user** says yes. Roady asks the user
directly in their client (MCP elicitation), and the confirmation is recorded
in the audit log as `approval.confirmed` next to the operation it allowed.

If the user declines or cancels — or the client cannot ask — nothing changes,
and the agent gets a refusal naming the CLI command (`roady plan approve`) so
the decision still reaches a person. An agent can never approve its own plan
or accept its own drift on its own say-so.

`TestEveryCLICommandHasAnMCPTool` walks the CLI and fails when a command has
no MCP tool or action; `TestGatedActionsNeedTheUser` pins the gate. Host
commands — `setup`, `hook`, `mcp`, `completion`, `config`, `doctor` — are
about the machine, not the project, and stay CLI-only. So does
`project adopt`, which moves separate plans once.

---

## Tool Parameters

### roady_capture
```json
{
  "features": [
    {"id": "auth", "title": "Authentication", "requirements": [
      {"id": "jwt", "title": "JWT sessions", "priority": "high",
       "check": {"run": "go test ./auth -run TestJWT"}}
    ]}
  ],
  "tasks": [
    {"id": "docs", "title": "Document the login flow",
     "requirement": "jwt", "depends_on": ["task-jwt"]}
  ],
  "dry_run": false
}
```

roady gives each new task its id. `docs` above is a name for this call, and
`task-jwt` names the task of requirement `jwt`, listed in the same call. The
answer maps both to the real ids, and names the titles:
`{"ids": {"docs": "task-7c1e09ab", "task-jwt": "task-a0b31c55"}, ...}`. Use
those from then on. A title that a task has already is that task, so the same
call sent again changes nothing ([sending a task again](capture.md#sending-a-task-again)).

### roady_task
```json
{
  "action": "start",          // start|complete|block|unblock|stop|reopen|verify|check|dispatch|list
  "task_id": "task-a0b31c55",
  "evidence": "commit-sha"    // complete/verify: proof of completion
}
```

### roady_plan (a gated action)
```json
{"action": "approve"}
```
The user is asked in their client; the plan is approved only on their yes.

---

## Example Workflow

```python
# What am I doing, and what does done mean?
brief = await mcp.call("roady_next")

# Record the plan the agent made (all or nothing, idempotent)
captured = await mcp.call("roady_capture", {"features": [...], "tasks": [...]})
task = captured["ids"]["task-jwt"]

await mcp.call("roady_plan", {"action": "approve"})   # the user is asked; runs only on their yes

await mcp.call("roady_task", {"action": "start", "task_id": task})
# ... implement, commit with "JWT sessions [roady:<task>]" ...
await mcp.call("roady_git", {"action": "sync"})
await mcp.call("roady_task", {"action": "check", "task_id": task})
await mcp.call("roady_task", {"action": "complete", "task_id": task, "evidence": "abc123"})

# Has reality diverged from intent?
drift = await mcp.call("roady_drift", {"action": "detect"})
```

---

## Governance & Audit

All MCP tool invocations are logged to `.roady/events.jsonl` with:
- **Action**: The operation performed (e.g., `plan.approved`)
- **Actor**: `ai` for MCP calls, `cli` for command-line
- **Metadata**: Context-specific data (task IDs, spec hashes)
- **Timestamp**: ISO 8601 timestamp
- **Hash Chain**: Cryptographic verification

Example event:
```json
{
  "id": "evt-123",
  "action": "task.started",
  "actor": "ai",
  "metadata": {"task_id": "task-api", "owner": "claude"},
  "prev_hash": "abc...",
  "hash": "def...",
  "timestamp": "2025-01-15T10:30:00Z"
}
```

---

## Best Practices

1. **Start from `roady_next`** at the beginning of a session and after compaction
2. **Record new work with `roady_capture`**, never in a markdown file
3. **Run the acceptance check** (`roady_task` action `check`) before calling a task done
4. **Provide evidence** when completing tasks, and commit with `[roady:task-id]`
   ([where it goes](acceptance-checks.md#where-the-mark-goes))
5. **Let the user decide** — approval, drift acceptance and re-baselining run only on the user's confirmation

---

## Environment Variables

Roady calls no language model, so there is no provider or API key to configure.
The `ROADY_AI_PROVIDER` and `*_API_KEY` variables were removed in v0.15.0.

What an MCP session does read:

```bash
export ROADY_AGENT=claude-code            # who is acting, for the audit trail
export ROADY_SESSION_ID=run-7             # groups a conversation's events
export ROADY_USER="Ada Lovelace"          # task ownership
```

Agent and session are detected automatically for Claude Code, Cursor, Codex and
Gemini CLI when unset; setting them explicitly overrides the detection. See
`docs/audit-grc.md` for what a trail attests, and `docs/prompts.md` for the
operations that hand you a prompt instead of running one.
