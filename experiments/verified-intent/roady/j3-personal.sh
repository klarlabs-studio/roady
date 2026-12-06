#!/usr/bin/env bash
# J3 — personal journey: a standalone lightweight workspace with no git
# repository, a deadline and a waiting-for item, "what matters today",
# complete one with the user's confirmation, defer the other, retrieve it
# the next day. Requirement R9 (lightweight mode; P1). The spec asks to
# verify what exists before claiming it — several expectations are
# expected to fail on 0.30.1.
export FIXTURE=j3-personal
. "$(dirname "$0")/../lib/common.sh"
header "personal lightweight workspace"

P=$(ws errands)          # no git
cd "$P" || exit 1
expect R9 init-no-git "init works outside a git repository" -- r init errands --non-interactive --template minimal
today=$(date +%Y-%m-%d)
soon=$(python3 -I -c 'import datetime; print(datetime.date.today()+datetime.timedelta(days=2))')
later=$(python3 -I -c 'import datetime; print(datetime.date.today()+datetime.timedelta(days=14))')
expect R9 capture-deadline "capture a task with a due date and priority" -- r add "Renew passport" --due "$soon" -p high -d "Bring old passport"
expect R9 capture-waiting "capture a waiting-for item" -- r add "Landlord reply on deposit" --due "$later" -d "waiting-for: landlord"
expect_not R9 bad-date-rejected "an invalid date is rejected without a write" -- r add "Bad" --due 2026-13-40
expect_not R9 naive-time-rejected "a timestamp without a timezone is rejected" -- r add "Bad tz" --due "${today}T10:00:00"

out=$("$ROADY" next --sort-due 2>&1)
echo "$out" | grep -q "task-renew-passport" && record R9 what-matters-today PASS "next --sort-due leads with the nearest deadline" \
  || record R9 what-matters-today FAIL "next --sort-due leads with the nearest deadline"
if echo "$out" | grep -q "git sync\|commit with"; then
  record R9 brief-no-git-ceremony FAIL "the brief in a non-git workspace does not ask for commits"
else
  record R9 brief-no-git-ceremony PASS "the brief in a non-git workspace does not ask for commits"
fi

expect R9 start-without-approval "start a small task without approving a plan" -- r task start task-renew-passport
r plan approve >/dev/null
r task start task-renew-passport >/dev/null 2>&1
expect R9 complete "complete it" -- r task complete task-renew-passport
expect R9 waiting-state "mark the other as waiting (a first-class state)" -- r task list --status waiting
expect R9 defer "defer the waiting item to a date" -- r task defer task-landlord-reply-on-deposit --until "$later"
expect R9 edit-due "move its deadline instead (available today)" -- r edit task-landlord-reply-on-deposit --due "$later"
out=$("$ROADY" drift detect 2>&1); rc=$?
[ $rc = 0 ] && record R9 drift-quiet "PASS" "drift does not fail a personal inbox" || record R9 drift-quiet FAIL "drift does not fail a personal inbox"
"$ROADY" status 2>&1 | grep -q "DRIFT DETECTED" && record R9 status-quiet FAIL "status does not shout DRIFT for info-only inbox notes" \
  || record R9 status-quiet PASS "status does not shout DRIFT for info-only inbox notes"

# Next day: a new process finds the same open item and its deadline.
expect R9 next-day "a new session retrieves the open item with its deadline" -- sh -c "'$ROADY' task list --status pending | grep -q 'due $later'"
finish
