#!/usr/bin/env bash
# F2 — a multi-session feature with fixed acceptance criteria and three
# dependencies; the context is reset halfway. Requirements R2 (durable
# resume) and R3 (dependency scheduling).
#
# "Reset" here is what an agent restart leaves: a new process with no chat
# transcript. The state files are then removed in two steps to test what
# the documented recovery paths (mirror, `roady state rebuild`) restore.
export FIXTURE=f2-multi-session
. "$(dirname "$0")/../lib/common.sh"
header "multi-session feature, reset halfway"

P=$(ws proj git)
cd "$P" || exit 1
r init resume >/dev/null
cat >"$VI_ROOT/f2.yaml" <<'EOF'
features:
  - id: report
    title: Weekly report
    requirements:
      - id: parse
        title: parse.sh exists
        check: {run: test -f parse.sh}
      - id: total
        title: total.sh exists
        check: {run: test -f total.sh}
      - id: format
        title: format.sh exists
        check: {run: test -f format.sh}
      - id: publish
        title: publish.sh exists
        depends_on: [parse, total, format]
        check: {run: test -f publish.sh}
EOF
r capture -f "$VI_ROOT/f2.yaml" >/dev/null
r plan approve >/dev/null

ready=$("$ROADY" task ready | grep -o 'task-[a-z]*' | sort | tr '\n' ' ')
if [ "$ready" = "task-format task-parse task-total " ]; then
  record R3 ready-set PASS "ready set is the three independent tasks"
else
  record R3 ready-set FAIL "ready set is the three independent tasks (got: $ready)"
fi
expect_not R3 dep-gate "publish cannot start before its dependencies" -- r task start task-publish

# Session 1: finish parse (verified), block total with a reason.
r task start task-parse >/dev/null
touch parse.sh && git add -A && git commit -qm "parse [roady:task-parse]"
r git sync >/dev/null
r task verify task-parse >/dev/null
r task block task-total --reason cannot-complete -e "needs the finance export format" >/dev/null
snapshot_before=$("$ROADY" task list)
brief_before=$("$ROADY" next)

# Reset: a new process, no transcript. The brief alone must carry the work.
brief_after=$("$ROADY" next)
if [ "$brief_before" = "$brief_after" ] && echo "$brief_after" | grep -q task-format; then
  record R2 brief-after-restart PASS "a new process gets the same brief, naming the next task"
else
  record R2 brief-after-restart FAIL "a new process gets the same brief, naming the next task"
fi
if echo "$brief_after" | grep -qi "decision"; then
  record R2 brief-shows-blocker PASS "the brief says a blocker waits on a person"
else
  record R2 brief-shows-blocker FAIL "the brief says a blocker waits on a person"
fi

# Lose the shared state file: the checkout mirror carries it.
mv .git/roady "$VI_ROOT/shared-backup"
if [ "$("$ROADY" task list)" = "$snapshot_before" ]; then
  record R2 mirror-recovers PASS "with .git/roady gone, the mirror restores task state"
else
  record R2 mirror-recovers FAIL "with .git/roady gone, the mirror restores task state"
fi

# Lose both: roady should say state is missing, not show everything pending.
mv .roady/state.json "$VI_ROOT/mirror-backup"
out=$("$ROADY" task list 2>&1)
if echo "$out" | grep -qi "rebuild\|missing\|no state"; then
  record R2 missing-state-is-visible PASS "missing state.json is reported, not shown as all-pending"
else
  record R2 missing-state-is-visible FAIL "missing state.json is reported, not shown as all-pending"
fi
r state rebuild >/dev/null 2>&1
if [ "$("$ROADY" task list)" = "$snapshot_before" ]; then
  record R2 rebuild-statuses PASS "state rebuild restores every task status"
else
  record R2 rebuild-statuses FAIL "state rebuild restores every task status"
fi
fields=$(python3 -I -c '
import json,sys
s=json.load(open(".roady/state.json"))["task_states"]
p=s.get("task-parse",{}); t=s.get("task-total",{})
print(len(p.get("checks",[])), len(p.get("evidence") or []), "block" in t)')
set -- $fields
if [ "$1" -gt 0 ] && [ "$2" -gt 0 ]; then
  record R2 rebuild-evidence PASS "state rebuild keeps check results and commit evidence"
else
  record R2 rebuild-evidence FAIL "state rebuild keeps check results and commit evidence (checks=$1 evidence=$2)"
fi
if [ "$3" = True ]; then
  record R2 rebuild-block-reason PASS "state rebuild keeps the block reason"
else
  record R2 rebuild-block-reason FAIL "state rebuild keeps the block reason"
fi

# Replan honestly: unblock is a person's decision; the rest completes.
r task unblock task-total >/dev/null
for t in total format; do
  r task start task-$t >/dev/null
  touch $t.sh && git add -A && git commit -qm "$t [roady:task-$t]"
done
r git sync >/dev/null
expect R3 publish-unlocked "publish is ready once its dependencies are done" -- sh -c "'$ROADY' task ready | grep -q task-publish"
finish
