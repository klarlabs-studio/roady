#!/usr/bin/env bash
# F5 — two or more concurrent agents, an interrupted claim, and isolated
# projects and worktrees. Requirements R8 (concurrent claims), R6 (project
# isolation), R7 (MCP parity of the routing).
#
# Topologies, from strongest guarantee to none:
#   one checkout  — lock file + version check on state.json
#   git worktrees — the same, on the shared <git-common-dir>/roady state
#   independent clone / other machine — nothing shared: not coordinated
# Agents are separate processes told apart by ROADY_USER / ROADY_SESSION_ID.
export FIXTURE=f5-concurrency-isolation
. "$(dirname "$0")/../lib/common.sh"
header "concurrent claims and project isolation"
RACERS=${RACERS:-8}

M=$(ws main git)
cd "$M" || exit 1
r init race >/dev/null
sed -i.bak 's/^max_wip: .*/max_wip: 100/' .roady/policy.yaml && rm -f .roady/policy.yaml.bak
{
  echo "features:"; echo "  - id: f"; echo "    title: F"; echo "    requirements:"
  for i in $(seq 1 12); do echo "      - id: t$i"; echo "        title: T$i"; done
} >"$VI_ROOT/f5.yaml"
r capture -f "$VI_ROOT/f5.yaml" >/dev/null
r plan approve >/dev/null
git add -A && git commit -qm "plan"
git worktree add -q "$VI_ROOT/wt1" -b wt1
git worktree add -q "$VI_ROOT/wt2" -b wt2
git clone -q "$M" "$VI_ROOT/clone"

# race DIRS... : one racer per dir argument, all on task $TASK; prints winners.
race() {
  local i=0 d
  for d in "$@"; do
    i=$((i + 1))
    (cd "$d" && ROADY_USER="racer$i" ROADY_SESSION_ID="s$i" "$ROADY" task start "$TASK" >/dev/null 2>&1 && echo "racer$i") &
  done
  wait
}

TASK=task-t1
dirs=""; for i in $(seq 1 "$RACERS"); do dirs="$dirs $M"; done
# shellcheck disable=SC2086
winners=$(race $dirs | wc -l | tr -d ' ')
[ "$winners" = 1 ] && record R8 one-checkout-one-winner PASS "$RACERS racers in one checkout: one claim wins" \
  || record R8 one-checkout-one-winner FAIL "$RACERS racers in one checkout: one claim wins (winners: $winners)"

TASK=task-t2
winners=$(race "$M" "$M" "$VI_ROOT/wt1" "$VI_ROOT/wt1" "$VI_ROOT/wt2" "$VI_ROOT/wt2" | wc -l | tr -d ' ')
[ "$winners" = 1 ] && record R8 worktrees-one-winner PASS "6 racers across 3 worktrees: one claim wins" \
  || record R8 worktrees-one-winner FAIL "6 racers across 3 worktrees: one claim wins (winners: $winners)"

# Distinct tasks in parallel: no lost state updates.
for i in 3 4 5 6 7 8 9 10; do
  d=$M; [ $((i % 3)) = 1 ] && d=$VI_ROOT/wt1; [ $((i % 3)) = 2 ] && d=$VI_ROOT/wt2
  (cd "$d" && ROADY_USER="d$i" "$ROADY" task start "task-t$i" >/dev/null 2>&1) &
done
wait
n=$("$ROADY" task list --status in_progress | grep -c 'task-t')
[ "$n" = 10 ] && record R8 no-lost-state-updates PASS "8 parallel starts of distinct tasks all persist" \
  || record R8 no-lost-state-updates FAIL "8 parallel starts of distinct tasks all persist ($n of 10 in progress)"

# Plan writes in parallel: every successful capture must persist.
ok=0
for i in $(seq 1 12); do
  (ROADY_USER="c$i" "$ROADY" add "Parallel capture $i" >/dev/null 2>&1 && echo ok) &
done >"$VI_ROOT/adds"
wait
ok=$(grep -c ok "$VI_ROOT/adds")
kept=$(grep -c '"id": "task-parallel-capture' .roady/plan.json)
[ "$kept" = "$ok" ] && record R8 no-lost-plan-writes PASS "12 parallel captures: every reported success persists ($kept)" \
  || record R8 no-lost-plan-writes FAIL "12 parallel captures: every reported success persists ($ok succeeded, $kept in plan.json)"
expect R11 audit-intact-after-race "audit chain verifies after concurrent appends" -- r audit verify

# Independent clone: not coordinated. Roady should say so, not succeed silently.
out=$(cd "$VI_ROOT/clone" && ROADY_USER=cloned "$ROADY" task start task-t1 2>&1); rc=$?
if [ $rc -ne 0 ] || echo "$out" | grep -qi "not shared\|clone\|other checkouts\|not coordinated"; then
  record R8 clone-warns PASS "a claim in an independent clone is refused or warned as uncoordinated"
else
  record R8 clone-warns FAIL "a claim in an independent clone is refused or warned as uncoordinated (it succeeded silently)"
fi

# Claims: only the holder moves a claimed task.
expect_not R8 non-holder-complete "a non-holder cannot complete a claimed task" -- env ROADY_USER=intruder ROADY_SESSION_ID=x "$ROADY" task complete task-t3
expect_not R8 non-holder-block "a non-holder cannot block a claimed task" -- env ROADY_USER=intruder ROADY_SESSION_ID=x "$ROADY" task block task-t4 --reason cannot-complete -e x

# Interrupted claim: expiry, takeover, renewal.
printf 'claim_lease: 3s\n' >>.roady/policy.yaml
r add "Lease probe" >/dev/null
ROADY_USER=alpha ROADY_SESSION_ID=a1 "$ROADY" task start task-lease-probe >/dev/null
expect R8 renew-same-session "the holder renews in its own session" -- env ROADY_USER=alpha ROADY_SESSION_ID=a1 "$ROADY" task renew task-lease-probe
expect R8 renew-after-restart "the holder renews after a restart (new session, same identity)" -- env ROADY_USER=alpha ROADY_SESSION_ID=a2 "$ROADY" task renew task-lease-probe
expect_not R8 claim-holds "another agent cannot take a live claim" -- env ROADY_USER=beta ROADY_SESSION_ID=b1 "$ROADY" task start task-lease-probe
sleep 4
expect R8 expired-takeover "after expiry another agent takes the task" -- env ROADY_USER=beta ROADY_SESSION_ID=b1 "$ROADY" task start task-lease-probe
expect_not R8 stale-holder-complete "the expired holder cannot complete the task it lost" -- env ROADY_USER=alpha ROADY_SESSION_ID=a1 "$ROADY" task complete task-lease-probe
expect R8 expiry-in-history "the expiry is in the task history" -- sh -c "'$ROADY' task history task-lease-probe | grep -q expired"

# Rebuild in one worktree sees only that checkout's events.
out=$(cd "$VI_ROOT/wt1" && "$ROADY" state rebuild --dry-run 2>&1)
if echo "$out" | grep -q "in_progress -> pending"; then
  record R8 worktree-rebuild-scope FAIL "state rebuild in a worktree keeps other worktrees' claims (dry run would release them)"
else
  record R8 worktree-rebuild-scope PASS "state rebuild in a worktree keeps other worktrees' claims"
fi

# Repository isolation through CLI and MCP.
N=$(ws orchard git)
"$ROADY" -C "$N" init "Orchard" --non-interactive --template minimal >/dev/null 2>&1
before=$(snapshot "$M")
expect R6 cli-goal-write "the CLI adds a goal in the selected repository" -- "$ROADY" -C "$N" goal add "Review the orchard"
expect R6 cli-task-write "the CLI adds a task in the selected repository" -- "$ROADY" -C "$N" add "Check the gate" --due 2026-12-31
calls=$(printf '[{"tool":"roady_capture","args":{"project_path":"%s","tasks":[{"id":"task-inspect-tree","title":"Inspect tree"}]}},
        {"tool":"roady_goal","args":{"project_path":"%s","action":"add","title":"Track seedlings"}}]' "$N" "$N")
if replies=$(mcp "$M" none <<<"$calls") && python3 -I -c '
import json, sys
replies = [json.loads(line) for line in sys.stdin]
raise SystemExit([r["tool"] for r in replies] != ["roady_capture", "roady_goal"]
                 or any(r["is_error"] for r in replies))
' <<<"$replies"; then
  record R6 mcp-writes PASS "both MCP writes succeed"
else
  record R6 mcp-writes FAIL "both MCP writes succeed"
fi
printf '%s\n' "$replies"
after=$(snapshot "$M")
[ "$before" = "$after" ] && record R6 root-untouched PASS "CLI and MCP writes in a second repository leave the current plan intact" \
  || record R6 root-untouched FAIL "CLI and MCP writes in a second repository leave the current plan intact"
if tasks=$("$ROADY" -C "$N" task list --status all --limit 0) && goals=$("$ROADY" -C "$N" goal list) &&
  grep -Fq 'Check the gate' <<<"$tasks" && grep -Fq 'task-inspect-tree' <<<"$tasks" &&
  grep -Fq 'Review the orchard' <<<"$goals" && grep -Fq 'Track seedlings' <<<"$goals"; then
  record R6 repository-has-writes PASS "the selected repository holds both CLI and MCP writes"
else
  record R6 repository-has-writes FAIL "the selected repository holds both CLI and MCP writes"
fi
S=$(ws standalone)
(cd "$S" && "$ROADY" init solo --non-interactive --template minimal >/dev/null 2>&1 && "$ROADY" add "Solo task" >/dev/null)
after2=$(snapshot "$M")
[ "$after" = "$after2" ] && record R6 standalone-isolated PASS "a standalone project beside it does not touch it" \
  || record R6 standalone-isolated FAIL "a standalone project beside it does not touch it"
finish
