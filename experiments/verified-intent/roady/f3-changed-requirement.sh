#!/usr/bin/env bash
# F3 — a requirement changes after partial completion. Roady must tell an
# intentional intent change from an implementation difference, and from an
# unrecorded edit of the intent. Requirement R5 (drift and regression), R4.
export FIXTURE=f3-changed-requirement
. "$(dirname "$0")/../lib/common.sh"
header "changed requirement after partial completion"

P=$(ws proj git)
cd "$P" || exit 1
r init intent >/dev/null
cat >"$VI_ROOT/f3.yaml" <<'EOF'
features:
  - id: greet
    title: Greeting
    requirements:
      - id: hello
        title: hello.txt contains hello
        check: {run: grep -qx hello hello.txt}
      - id: bye
        title: bye.txt contains bye
        check: {run: grep -qx bye bye.txt}
EOF
r capture -f "$VI_ROOT/f3.yaml" >/dev/null
r plan approve >/dev/null
r task start task-hello >/dev/null
echo hello >hello.txt && git add -A && git commit -qm "hello [roady:task-hello]"
r git sync >/dev/null
r task verify task-hello >/dev/null
git add -A && git commit -qm "roady state" -q

# 2. Unrecorded edits of the intent: spec.yaml changed by hand.
sed -i.bak 's/title: bye.txt contains bye/title: bye.txt contains goodbye/' .roady/spec.yaml && rm -f .roady/spec.yaml.bak
if ! "$ROADY" drift detect >/dev/null 2>&1; then
  record R5 hand-edit-title PASS "a hand edit of a requirement title is reported as intent drift"
else
  record R5 hand-edit-title FAIL "a hand edit of a requirement title is reported as intent drift (title is not in the spec hash)"
fi
git checkout -q -- .roady
sed -i.bak 's/run: grep -qx bye bye.txt/run: "true"/' .roady/spec.yaml && rm -f .roady/spec.yaml.bak
drift=$("$ROADY" drift detect 2>&1); rc=$?
if [ $rc -ne 0 ] && echo "$drift" | grep -q MISMATCH; then
  record R5 hand-edit-check PASS "a hand-loosened check is reported as intent drift"
else
  record R5 hand-edit-check FAIL "a hand-loosened check is reported as intent drift"
fi
if echo "$drift" | grep -q "bye"; then
  record R5 drift-names-requirement PASS "the intent-drift finding names the changed requirement"
else
  record R5 drift-names-requirement FAIL "the intent-drift finding names the changed requirement"
fi
git checkout -q -- .roady

# 3. Unmapped requirement: added to the spec with no task.
python3 -I - <<'EOF'
import sys
p=".roady/spec.yaml"; s=open(p).read()
s=s.replace("        - id: bye", "        - id: wave\n          title: wave.txt exists\n        - id: bye", 1)
open(p,"w").write(s)
EOF
expect R5 unmapped-requirement "a requirement with no task is reported as MISSING" -- sh -c "'$ROADY' drift detect 2>&1 | grep -q MISSING"
git checkout -q -- .roady

# 4. Implementation difference: the code regresses, the intent did not move.
echo goodbye >hello.txt && git commit -qam "regress"
drift=$("$ROADY" drift detect --checks 2>&1)
if echo "$drift" | grep -q REGRESSION && ! echo "$drift" | grep -q MISMATCH; then
  record R5 regression-not-intent PASS "an implementation regression is REGRESSION, not intent drift"
else
  record R5 regression-not-intent FAIL "an implementation regression is REGRESSION, not intent drift"
fi
for lvl in low high critical; do
  "$ROADY" drift detect --checks --fail-on $lvl >/dev/null 2>&1
  echo "  fail-on $lvl -> exit $?"
done
echo hello >hello.txt && git commit -qam "fix the regression"

# 5. Intentional change, recorded through capture with a reason.
printf 'features:\n  - id: greet\n    requirements:\n      - id: hello\n        title: hello.txt contains HELLO in capitals\n' >"$VI_ROOT/change.yaml"
out=$("$ROADY" capture -f "$VI_ROOT/change.yaml" --reason "product wants capitals" 2>&1)
if echo "$out" | grep -q "pending"; then
  record R5 intent-change-reapproval PASS "an intent change returns the plan to pending, naming the requirement"
else
  record R5 intent-change-reapproval FAIL "an intent change returns the plan to pending, naming the requirement"
fi
expect R5 intent-change-reason "the reason is in the task history" -- sh -c "'$ROADY' task history task-hello | grep -q 'product wants capitals'"
status=$("$ROADY" task list | awk '/task-hello/ {print $1}')
drift=$("$ROADY" drift detect 2>&1)
if [ "$status" != "[verified]" ] || echo "$drift" | grep -q task-hello; then
  record R5 verified-against-old-intent PASS "a task verified against the old intent is flagged or reopened"
else
  record R5 verified-against-old-intent FAIL "a task verified against the old intent is flagged or reopened (status $status, drift: $(echo "$drift" | head -1))"
fi

finish
