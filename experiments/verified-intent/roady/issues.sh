#!/usr/bin/env bash
# The outcomes of the four dogfooding issues the spec names, exercised on
# the binary under test rather than taken from "closed":
#   #144 defer a task behind a later one, with a recorded reason
#   #149 MCP approval is bounded and falls back to the CLI
#   #151 first-class due dates in CLI and MCP
#   #154 selects the repository for each write
export FIXTURE=issues
. "$(dirname "$0")/../lib/common.sh"
header "closed issues #144 #149 #151 #154"

# ---- #144 ----------------------------------------------------------------
P=$(ws i144 git)
cd "$P" || exit 1
r init defer >/dev/null
cat >"$VI_ROOT/chain.yaml" <<'EOF'
features:
  - id: m
    title: Milestones
    requirements:
      - {id: a, title: A}
      - {id: b, title: B, depends_on: [a]}
      - {id: gate, title: M1 gate, depends_on: [b]}
      - {id: d, title: D in milestone 2}
EOF
r capture -f "$VI_ROOT/chain.yaml" >/dev/null && r plan approve >/dev/null
r task start task-a >/dev/null && r task complete task-a >/dev/null
expect_not "#144" gate-waits "the gate cannot start while B is open" -- r task start task-gate
printf 'tasks:\n  - {id: task-gate, depends_on: [task-a]}\n  - {id: task-b, depends_on: [task-d]}\n' >"$VI_ROOT/defer.yaml"
out=$("$ROADY" capture -f "$VI_ROOT/defer.yaml" --reason "B moves to milestone 2" 2>&1)
echo "$out" | grep -q "approval stands" && record "#144" approval-kept PASS "deferral keeps the approved plan approved" \
  || record "#144" approval-kept FAIL "deferral keeps the approved plan approved"
expect "#144" gate-ready "the gate is ready after the deferral" -- sh -c "'$ROADY' task ready | grep -q task-gate"
expect "#144" reason-recorded "the reason is in B's history" -- sh -c "'$ROADY' task history task-b | grep -q 'milestone 2'"
st=$("$ROADY" task list | awk '/task-b / {print $1}')
[ "$st" = "[pending]" ] && record "#144" not-blocked-not-done PASS "B is neither blocked nor done" \
  || record "#144" not-blocked-not-done FAIL "B is neither blocked nor done ($st)"
expect "#144" deferred-visible "B is shown as deferred (a first-class state or label)" -- sh -c "'$ROADY' task list | grep task-b | grep -qi defer"
expect "#144" decision-log "the CHANGELOG's 'decision log' holds the reason" -- sh -c "'$ROADY' decide --list | grep -q 'milestone 2'"
res=$(echo '[{"tool":"roady_capture","args":{"reason":"D waits on B again","tasks":[{"id":"task-d","depends_on":["task-a"]}]}}]' | mcp "$P" none)
[ "$(echo "$res" | json_get is_error)" = false ] && record "#144" mcp-reason PASS "MCP capture accepts a reason" \
  || record "#144" mcp-reason FAIL "MCP capture accepts a reason"

# ---- #149 ----------------------------------------------------------------
P=$(ws i149 git)
cd "$P" || exit 1
r init approve >/dev/null
r add "One task" >/dev/null
call='[{"tool":"roady_plan","args":{"action":"approve"}}]'
for mode in none ignore decline accept; do
  res=$(echo "$call" | mcp "$P" "$mode")
  err=$(echo "$res" | json_get is_error); t=$(echo "$res" | json_get elapsed_s)
  appr=$(grep -o '"approval_status": "[a-z]*"' .roady/plan.json | cut -d'"' -f4)
  echo "  client=$mode is_error=$err elapsed=${t}s plan=$appr"
  case $mode in
    accept) [ "$err" = false ] && [ "$appr" = approved ] && record "#149" "approve-$mode" PASS "user accepts: plan approved" \
              || record "#149" "approve-$mode" FAIL "user accepts: plan approved" ;;
    *) ok=$(python3 -I -c "print(1 if float('$t') <= 20 else 0)")
       if [ "$err" = true ] && [ "$appr" = pending ] && [ "$ok" = 1 ]; then
         record "#149" "approve-$mode" PASS "client=$mode: refused within 20s, nothing changed (${t}s)"
       else
         record "#149" "approve-$mode" FAIL "client=$mode: refused within 20s, nothing changed (${t}s, $appr)"
       fi ;;
  esac
done
expect "#149" confirmed-audited "the confirmation is in the audit log" -- grep -q approval.confirmed .roady/events.jsonl

# ---- #151 ----------------------------------------------------------------
P=$(ws i151)
cd "$P" || exit 1
r init due --non-interactive --template minimal >/dev/null 2>&1
expect "#151" cli-set "add --due sets a date" -- r add "Taxes" --due 2026-12-31
expect "#151" cli-update "edit --due updates it" -- r edit task-taxes --due 2026-12-30
expect "#151" cli-shows "task list shows the date" -- sh -c "'$ROADY' task list | grep -q 'due 2026-12-30'"
expect "#151" cli-clear "edit --due '' clears it" -- r edit task-taxes --due ""
expect "#151" cli-cleared "the cleared date is gone" -- sh -c "! '$ROADY' task list | grep -q 'task-taxes.*due'"
expect "#151" cli-tz "an RFC3339 timestamp with zone is accepted" -- r add "Call" --due 2026-12-20T09:00:00+01:00
expect_not "#151" cli-invalid "an invalid date is refused" -- r add "Bad" --due 31.12.2026
expect "#151" cli-overdue "status --due overdue lists overdue work" -- sh -c "'$ROADY' edit task-call --due 2020-01-01 >/dev/null && '$ROADY' status --due overdue | grep -q overdue"
before=$(wc -l <.roady/events.jsonl)
res=$(echo '[{"tool":"roady_capture","args":{"dry_run":true,"tasks":[{"id":"task-mcp-due","title":"MCP due","due_date":"2026-12-24"}]}},
             {"tool":"roady_capture","args":{"tasks":[{"id":"task-mcp-due","title":"MCP due","due_date":"2026-12-24"}]}},
             {"tool":"roady_capture","args":{"tasks":[{"id":"task-mcp-due","title":"MCP due","due_date":"2026-12-24"}]}},
             {"tool":"roady_capture","args":{"tasks":[{"id":"task-mcp-bad","title":"Bad","due_date":"tomorrow"}]}},
             {"tool":"roady_task","args":{"action":"list","status":"all","sort_due":true}}]' | mcp "$P" none)
[ "$(echo "$res" | sed -n 2p | json_get is_error)" = false ] && record "#151" mcp-set PASS "MCP capture sets due_date" || record "#151" mcp-set FAIL "MCP capture sets due_date"
echo "$res" | sed -n 3p | json_get text | grep -q '"applied":false\|unchanged' && record "#151" mcp-idempotent PASS "the same MCP capture again writes nothing" \
  || record "#151" mcp-idempotent FAIL "the same MCP capture again writes nothing"
echo "$res" | sed -n 4p | json_get text | grep -q '"applied":false' && ! grep -q task-mcp-bad .roady/plan.json && record "#151" mcp-invalid PASS "MCP refuses an invalid date without a write" \
  || record "#151" mcp-invalid FAIL "MCP refuses an invalid date without a write"
# The CLI exits non-zero on a rejected capture; MCP should flag it as an error too.
[ "$(echo "$res" | sed -n 4p | json_get is_error)" = true ] && record R7 mcp-rejection-is-error PASS "a rejected MCP capture sets isError, as the CLI exits non-zero" \
  || record R7 mcp-rejection-is-error FAIL "a rejected MCP capture sets isError, as the CLI exits non-zero"
echo "  events: $before -> $(wc -l <.roady/events.jsonl) (dry run + one real capture expected to add 1)"

# ---- #154 ----------------------------------------------------------------
P=$(ws i154 git)
cd "$P" || exit 1
r init root >/dev/null
Q=$(ws i154-separate git)
"$ROADY" -C "$Q" init "Garden notes" --non-interactive --template minimal >/dev/null 2>&1
before=$(snapshot "$P")
"$ROADY" -C "$Q" goal add "Track seedlings" >/dev/null
"$ROADY" -C "$Q" add "Check the seedlings" >/dev/null
after=$(snapshot "$P")
[ "$before" = "$after" ] && record "#154" root-unchanged PASS "writes in the selected repository leave the current plan intact" \
  || record "#154" root-unchanged FAIL "writes in the selected repository leave the current plan intact"
expect "#154" selected-plan "the selected repository holds the task" -- sh -c "'$ROADY' -C '$Q' task list | grep -q task-check-the-seedlings"
expect "#154" selected-goal "the selected repository holds the goal" -- sh -c "'$ROADY' -C '$Q' goal list | grep -q 'Track seedlings'"
expect "#154" selected-audit "the selected repository holds the audit entries" -- grep -q plan.capture "$Q/.roady/events.jsonl"
finish
