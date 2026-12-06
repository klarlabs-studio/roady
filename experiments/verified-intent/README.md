# Verified intent experiments

Reproducible fixtures for the validation plan in
[Verified Intent-to-Delivery](../../docs/strategy/verified-intent-to-delivery.md).
M0 ran these against the installed release. M2 reuses the definitions to
compare tools.

- [`fixtures.md`](fixtures.md): tool-neutral definitions of fixtures F1–F6
  and the personal journey, with ground truth.
- `roady/`: Roady's adapter, one script per fixture, plus `issues.sh`, which
  exercises the outcomes of #144, #149, #151 and #154.
- `lib/common.sh`: workspace, assertion and result helpers.
- `lib/mcp_client.py`: a stdio MCP client (standard library only) that can
  accept, decline or ignore the server's confirmation requests.
- [`../../docs/validation/m0-evidence-matrix.md`](../../docs/validation/m0-evidence-matrix.md):
  what M0 found.

## Running

```bash
experiments/verified-intent/run-all.sh                        # roady on PATH
ROADY=$PWD/dist/roady experiments/verified-intent/run-all.sh  # a local build
SIZES="1000 10000" experiments/verified-intent/run-all.sh     # add the 10k run
bash experiments/verified-intent/roady/f5-concurrency-isolation.sh  # one fixture
```

You need bash, git, python3 and the binary under test. Each fixture works in
its own `mktemp -d` directory, with `HOME` pointed inside it, so nothing
touches your real configuration. The directory is removed on exit; set
`KEEP=1` to inspect it.

## Reading the results

Each expectation prints `[PASS]` or `[FAIL]` and appends a row to a TSV:
fixture, requirement, id, result and description.

The fixtures assert the behaviour the spec asks for, not what the current
release does, so a known gap shows as `FAIL` until it is fixed. A failing
expectation is a finding, and the scripts still exit 0. For an M1 fix, the
corresponding `FAIL` turning into `PASS` is the acceptance signal. Port it
into a Go test next to the code.

F5 starts processes concurrently on purpose. Run fixtures one at a time:
`run-all.sh` does.
