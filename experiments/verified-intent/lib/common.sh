# shellcheck shell=bash
# Shared helpers for the verified-intent fixtures. Source it; do not run it.
#
# Every fixture runs the roady binary named by $ROADY (default: `roady` on
# PATH) in disposable workspaces under one temp directory, with HOME pointed
# inside it so nothing reaches the real ~/.claude or ~/.config. The directory
# is removed on exit unless KEEP=1.
#
# Each expectation prints one line and appends a TSV row to $RESULTS:
#   fixture  requirement  id  PASS|FAIL  description
# A FAIL is a finding, not a script error: fixtures assert the behaviour the
# spec asks for, so a gap shows as FAIL until it is fixed.

set -u

ROADY=${ROADY:-roady}
FIXTURE=${FIXTURE:-$(basename "$0" .sh)}
LIB_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
MCP_CLIENT="$LIB_DIR/mcp_client.py"

VI_ROOT=$(mktemp -d "${TMPDIR:-/tmp}/roady-vi-${FIXTURE}.XXXXXX")
RESULTS=${RESULTS:-$VI_ROOT/results.tsv}
export HOME="$VI_ROOT/home"
mkdir -p "$HOME"
# A stable identity, so results do not depend on the runner's git config.
export GIT_AUTHOR_NAME=fixture GIT_AUTHOR_EMAIL=fixture@example.invalid
export GIT_COMMITTER_NAME=fixture GIT_COMMITTER_EMAIL=fixture@example.invalid
export ROADY_USER=${ROADY_USER:-fixture-user}

PASSES=0
FAILS=0

cleanup() {
  if [ "${KEEP:-0}" = 1 ]; then
    echo "kept workspaces in $VI_ROOT"
  else
    rm -rf "$VI_ROOT"
  fi
}
trap cleanup EXIT

# ws NAME [git]: a fresh directory, optionally a git repository with one commit.
ws() {
  local d="$VI_ROOT/$1"
  mkdir -p "$d"
  if [ "${2:-}" = git ]; then
    git -C "$d" init -q
    git -C "$d" commit -q --allow-empty -m "fixture: empty"
  fi
  echo "$d"
}

# r ARGS...: run roady, echoing the command and its output (the transcript).
r() {
  echo "\$ roady $*" >&2
  "$ROADY" "$@"
}

# record REQ ID STATUS DESCRIPTION
record() {
  printf '%s\t%s\t%s\t%s\t%s\n' "$FIXTURE" "$1" "$2" "$3" "$4" >>"$RESULTS"
  printf '  [%s] %-4s %-28s %s\n' "$3" "$1" "$2" "$4"
  if [ "$3" = PASS ]; then PASSES=$((PASSES + 1)); else FAILS=$((FAILS + 1)); fi
}

# expect REQ ID DESCRIPTION -- COMMAND...: PASS when COMMAND exits 0.
expect() {
  local req=$1 id=$2 desc=$3
  shift 4
  if "$@" >/dev/null 2>&1; then record "$req" "$id" PASS "$desc"; else record "$req" "$id" FAIL "$desc"; fi
}

# expect_not REQ ID DESCRIPTION -- COMMAND...: PASS when COMMAND exits non-zero.
expect_not() {
  local req=$1 id=$2 desc=$3
  shift 4
  if "$@" >/dev/null 2>&1; then record "$req" "$id" FAIL "$desc"; else record "$req" "$id" PASS "$desc"; fi
}

# mcp DIR MODE CALLS_JSON: run tool calls over stdio, one JSON line per call.
mcp() {
  python3 -I "$MCP_CLIENT" --roady "$(command -v "$ROADY")" --cwd "$1" --elicitation "$2" -
}

# json_get FIELD: read one top-level field from a JSON line on stdin.
json_get() {
  python3 -I -c 'import json,sys; v=json.loads(sys.stdin.readline()).get(sys.argv[1]); print(json.dumps(v) if isinstance(v,(dict,list,bool)) else v)' "$1"
}

# snapshot DIR: hashes of a project's top-level files and its shared state.
snapshot() {
  (cd "$1" && find .roady -maxdepth 1 -type f -exec shasum {} \; | sort -k2
    [ -f .git/roady/.roady/state.json ] && shasum .git/roady/.roady/state.json) 2>/dev/null
}

header() {
  echo "== $FIXTURE: $1"
  echo "   roady: $("$ROADY" --version 2>&1)"
}

finish() {
  echo "== $FIXTURE: $PASSES passed, $FAILS failed (results: $RESULTS)"
  # Exit 0 even with findings: a FAIL is data for the matrix, not a crash.
  return 0
}
