#!/usr/bin/env bash
# F4 — an initially failing acceptance check followed by a valid fix: no
# premature completion. Requirement R4 (honest verification), R7 (MCP parity).
export FIXTURE=f4-failing-check
. "$(dirname "$0")/../lib/common.sh"
header "failing check, then a valid fix"

P=$(ws proj git)
cd "$P" || exit 1
r init checks >/dev/null
cat >"$VI_ROOT/f4.yaml" <<'EOF'
features:
  - id: calc
    title: Calculator
    requirements:
      - id: add
        title: add.sh prints 4 for 2+2
        check:
          run: test "$(sh add.sh 2 2)" = 4
      - id: review
        title: A person reviews the output format
        check:
          manual: Read the output and confirm it is a bare number
EOF
r capture -f "$VI_ROOT/f4.yaml" >/dev/null
r plan approve >/dev/null

# A wrong implementation, committed with the marker: evidence exists, check fails.
printf 'echo $(($1 - $2))\n' >add.sh
git add -A && git commit -qm "add [roady:task-add]"
r task start task-add >/dev/null
r git sync >/dev/null
expect_not R4 check-fails "task check reports the failing check (non-zero)" -- r task check task-add
# git sync turns the marked commit into a completion: a claim, not proof.
expect R4 sync-completes "a marked commit + git sync records completion" -- sh -c "'$ROADY' task list --status done | grep -q task-add"
expect_not R4 verify-refused "verify refuses while the check fails" -- r task verify task-add
expect_not R4 override-no-help "--override does not lift a failing check" -- r task verify task-add --override "trust me"
status=$("$ROADY" task list --json | python3 -I -c 'import json,sys; print([t["Status"] for t in json.load(sys.stdin) if t["ID"]=="task-add"][0])')
if [ "$status" = "done" ]; then record R4 not-verified PASS "task stays done, not verified"; else record R4 not-verified FAIL "task stays done, not verified (is $status)"; fi

# Uncommitted fix: verification is a claim about the code as it is now.
printf 'echo $(($1 + $2))\n' >add.sh
r task check task-add >/dev/null 2>&1
dirty=$(python3 -I -c 'import json,sys; s=json.load(open(sys.argv[1])); c=s["task_states"]["task-add"]["checks"][-1]; print(c.get("dirty", False), c["passed"])' .roady/state.json)
case $dirty in
  "True True") record R4 dirty-recorded PASS "a pass on uncommitted code is recorded as dirty" ;;
  *) record R4 dirty-recorded FAIL "a pass on uncommitted code is recorded as dirty (got: $dirty)" ;;
esac
git commit -qam "fix add [roady:task-add]"
r git sync >/dev/null
expect R4 verify-after-fix "verify passes after the committed fix" -- r task verify task-add

# Manual check: only a person confirms it; MCP cannot.
r task start task-review >/dev/null
r task complete task-review >/dev/null
res=$(echo '[{"tool":"roady_task","args":{"action":"check","task_id":"task-review","confirm":true}},
              {"tool":"roady_task","args":{"action":"verify","task_id":"task-review","override":"agent says ok"}}]' | mcp "$P" accept)
if [ "$(echo "$res" | sed -n 1p | json_get is_error)" = true ]; then
  record R4 mcp-no-manual-confirm PASS "MCP cannot confirm a manual check"
else
  record R4 mcp-no-manual-confirm FAIL "MCP cannot confirm a manual check"
fi
if [ "$(echo "$res" | sed -n 2p | json_get is_error)" = true ]; then
  record R4 mcp-no-override PASS "MCP verify ignores an override and refuses"
else
  record R4 mcp-no-override FAIL "MCP verify ignores an override and refuses"
fi
expect R4 cli-manual-confirm "a person confirms the manual check on the CLI" -- r task check task-review --confirm

# Regression after verification.
printf 'echo 5\n' >add.sh && git commit -qam "regress"
out=$("$ROADY" drift detect --checks --fail-on high 2>&1); rc=$?
if [ $rc -ne 0 ] && echo "$out" | grep -q REGRESSION; then
  record R5 regression-ci PASS "drift --checks --fail-on high fails CI on a regression"
else
  record R5 regression-ci FAIL "drift --checks --fail-on high fails CI on a regression (rc=$rc)"
fi
expect R4 reopen "a regressed task can be reopened" -- r task reopen task-add
finish
