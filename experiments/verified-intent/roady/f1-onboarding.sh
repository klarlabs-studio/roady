#!/usr/bin/env bash
# F1 — first installation: set up an agent, discover the commands, capture a
# task, query next, and verify it. Requirement R1 (and R7 for the MCP side).
# The agent-driven half (a fresh model discovering commands unaided) is M2;
# this checks that the documented path works with no undocumented step.
export FIXTURE=f1-onboarding
. "$(dirname "$0")/../lib/common.sh"
header "first installation and capture"

P=$(ws proj git)
cd "$P" || exit 1
expect R1 init "roady init creates a project" -- r init onboard
expect R1 setup-claude-code "setup claude-code succeeds" -- r setup claude-code
expect R1 setup-mcp-json "setup writes .mcp.json with the roady server" -- grep -q '"roady"' .mcp.json
if [ -z "$(find "$HOME" -type f 2>/dev/null)" ]; then
  record R1 setup-stays-in-project PASS "project setup writes nothing under HOME"
else
  record R1 setup-stays-in-project FAIL "project setup writes nothing under HOME (wrote: $(cd "$HOME" && find . -type f | tr '\n' ' '))"
fi
for t in codex gemini cursor opencode copilot kiro; do
  expect R1 "setup-$t" "setup $t succeeds" -- r setup "$t"
done
expect R1 doctor "roady doctor passes on a fresh project" -- r doctor

# The documented golden path: capture with a check, approve, next, prove, verify.
cat >"$VI_ROOT/f1.yaml" <<'EOF'
features:
  - id: greeting
    title: Greeting
    requirements:
      - id: greet
        title: hello.txt says hello
        check:
          run: grep -qx hello hello.txt
EOF
expect R1 capture "capture a requirement with a check" -- r capture -f "$VI_ROOT/f1.yaml"
expect R1 approve "a person approves the plan (CLI)" -- r plan approve
expect R1 next-names-task "roady next names the task to start" -- sh -c "'$ROADY' next | grep -q task-greet"
expect R1 start "start the task" -- r task start task-greet
echo hello >hello.txt && git add -A && git commit -qm "say hello [roady:task-greet]"
expect R1 complete "complete the task" -- r task complete task-greet
expect R1 git-sync "git sync links the marked commit" -- r git sync
expect R1 verify "verify passes with check + commit evidence" -- r task verify task-greet

# MCP: the server reports the version under test, and answers the core tools.
out=$(echo '[{"tool":"roady_next","args":{}}]' | python3 -I "$MCP_CLIENT" --roady "$(command -v "$ROADY")" --cwd "$P" --server-info -)
cli_version=$("$ROADY" --version | awk '{print $NF}')
mcp_version=$(echo "$out" | head -1 | python3 -I -c 'import json,sys; print(json.load(sys.stdin)["server_info"].get("version",""))')
if [ "$mcp_version" = "$cli_version" ]; then
  record R7 mcp-server-version PASS "MCP serverInfo.version matches roady --version ($cli_version)"
else
  record R7 mcp-server-version FAIL "MCP serverInfo.version matches roady --version (cli=$cli_version mcp=$mcp_version)"
fi
if echo "$out" | sed -n 2p | json_get is_error | grep -q false; then
  record R1 mcp-next PASS "roady_next answers over MCP"
else
  record R1 mcp-next FAIL "roady_next answers over MCP"
fi
finish
