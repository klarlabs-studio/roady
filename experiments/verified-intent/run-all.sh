#!/usr/bin/env bash
# Run every Roady fixture in sequence (never in parallel: F5 races processes
# on purpose and F6 is heavy) and summarise PASS/FAIL per requirement.
#
#   ./run-all.sh                    # roady on PATH, F6 at 1k tasks
#   ROADY=./dist/roady ./run-all.sh # a local build
#   SIZES="1000 10000" ./run-all.sh # include the 10k scale run
#   OUT=results.tsv ./run-all.sh    # keep the TSV
set -u
here=$(cd "$(dirname "$0")" && pwd)
OUT=${OUT:-$(mktemp "${TMPDIR:-/tmp}/roady-vi-results.XXXXXX")}
: >"$OUT"
export RESULTS=$OUT

echo "roady under test: $(${ROADY:-roady} --version 2>&1) ($(command -v "${ROADY:-roady}"))"
for f in f1-onboarding f2-multi-session f3-changed-requirement f4-failing-check \
         f5-concurrency-isolation f6-scale j3-personal issues; do
  bash "$here/roady/$f.sh" 2>/dev/null
done

echo
echo "Summary by requirement (PASS/FAIL):"
awk -F'\t' '{ k=$2; if ($4=="PASS") p[k]++; else f[k]++; seen[k]=1 }
  END { for (k in seen) printf "  %-6s %3d pass %3d fail\n", k, p[k], f[k] }' "$OUT" | sort
echo "Results: $OUT"
