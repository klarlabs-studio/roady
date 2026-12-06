#!/usr/bin/env bash
# F6 — large synthetic task lists: filtered ready view and compact handoff.
# Requirement R10 (bounded handoff), R7 (bounded MCP results).
# SIZES defaults to 1000; SIZES="1000 10000" adds the 10k run (heavier:
# about 3 s to capture and 13 MB of .roady files on a laptop).
export FIXTURE=f6-scale
. "$(dirname "$0")/../lib/common.sh"
header "large task lists"
SIZES=${SIZES:-1000}
REPEATS=${REPEATS:-5}
BRIEF_BUDGET=${BRIEF_BUDGET:-4096}      # bytes for roady next / roady_next
PAGE_BUDGET=${PAGE_BUDGET:-65536}       # bytes for any first page of a listing

# ms CMD...: wall time of one run in milliseconds.
ms() {
  python3 -I -c 'import subprocess,sys,time; t=time.monotonic(); subprocess.run(sys.argv[1:],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL); print(int((time.monotonic()-t)*1000))' "$@"
}

for n in $SIZES; do
  P=$(ws "n$n")
  cd "$P" || exit 1
  "$ROADY" init "scale$n" --non-interactive --template minimal >/dev/null 2>&1
  python3 -I - "$n" "$VI_ROOT/cap$n.json" <<'EOF'
import json, sys
n, out = int(sys.argv[1]), sys.argv[2]
feats = []
for k in range(n // 10):
    reqs = [{"id": f"r{k}-{j}", "title": f"Requirement {k}-{j}",
             "priority": ["low", "medium", "high"][j % 3]} for j in range(10)]
    for j in range(1, 10, 2):           # every second task waits on the one before
        reqs[j]["depends_on"] = [reqs[j - 1]["id"]]
    feats.append({"id": f"f{k}", "title": f"Feature {k}", "requirements": reqs})
json.dump({"features": feats}, open(out, "w"))
EOF
  echo "  capture $n tasks: $(ms "$ROADY" capture -f "$VI_ROOT/cap$n.json") ms"
  "$ROADY" plan approve >/dev/null

  times=""
  for _ in $(seq 1 "$REPEATS"); do times="$times $(ms "$ROADY" task list --status ready --limit 20)"; done
  p95=$(echo "$times" | tr ' ' '\n' | grep . | sort -n | tail -1)
  echo "  filtered ready query ($REPEATS runs, ms):$times"
  [ "$p95" -le 1000 ] && record R10 "ready-p95-$n" PASS "filtered ready query ≤1s at $n tasks (max ${p95} ms)" \
    || record R10 "ready-p95-$n" FAIL "filtered ready query ≤1s at $n tasks (max ${p95} ms)"

  ready_count=$("$ROADY" task list --status ready --limit 0 | grep -c 'task-')
  [ "$ready_count" = $((n / 2)) ] && record R3 "ready-set-$n" PASS "ready set is exactly the $((n / 2)) unblocked tasks" \
    || record R3 "ready-set-$n" FAIL "ready set is exactly the $((n / 2)) unblocked tasks (got $ready_count)"

  b=$("$ROADY" next --json | wc -c | tr -d ' ')
  [ "$b" -le "$BRIEF_BUDGET" ] && record R10 "brief-size-$n" PASS "roady next --json within $BRIEF_BUDGET bytes ($b)" \
    || record R10 "brief-size-$n" FAIL "roady next --json within $BRIEF_BUDGET bytes ($b)"
  b=$("$ROADY" task ready | wc -c | tr -d ' ')
  [ "$b" -le "$PAGE_BUDGET" ] && record R10 "cli-task-ready-bounded-$n" PASS "roady task ready output bounded ($b bytes)" \
    || record R10 "cli-task-ready-bounded-$n" FAIL "roady task ready output bounded ($b bytes, no limit flag)"

  res=$(echo '[{"tool":"roady_task","args":{"action":"list"}},
               {"tool":"roady_next","args":{}},
               {"tool":"roady_plan","args":{"action":"get"}},
               {"tool":"roady_spec","args":{"action":"get"}},
               {"tool":"roady_state","args":{"action":"get"}}]' | mcp "$P" none)
  i=0
  for name in task.list next plan.get spec.get state.get; do
    i=$((i + 1))
    b=$(echo "$res" | sed -n "${i}p" | json_get text | wc -c | tr -d ' ')
    t=$(echo "$res" | sed -n "${i}p" | json_get elapsed_s)
    [ "$b" -le "$PAGE_BUDGET" ] && record R10 "mcp-$name-bounded-$n" PASS "MCP $name first result ≤ $PAGE_BUDGET bytes ($b bytes, ${t}s)" \
      || record R10 "mcp-$name-bounded-$n" FAIL "MCP $name first result ≤ $PAGE_BUDGET bytes ($b bytes, ${t}s)"
  done
  echo "  .roady size: $(du -sh .roady | cut -f1)"
done
finish
