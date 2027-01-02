"""The reason check of the Security job, over made-up scan results."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

SCRIPT = Path(__file__).resolve().parent / 'nox-reasons.py'


def finding(status=None, fingerprint='f1', path='a.py', line=3, rule='SEC-001', **more):
    f = {'RuleID': rule, 'Severity': 'low', 'Fingerprint': fingerprint,
         'Location': {'FilePath': path, 'StartLine': line}}
    if status is not None:
        f['Status'] = status
    f.update(more)
    return f


def entry(fingerprint='f1', reason=None):
    e = {'fingerprint': fingerprint, 'rule_id': 'SEC-001'}
    if reason is not None:
        e['reason'] = reason
    return e


class TestReasons(unittest.TestCase):
    def check(self, findings, files=None, baseline=None, raw=None):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            for name, body in (files or {}).items():
                path = root / name
                path.parent.mkdir(parents=True, exist_ok=True)
                path.write_text(body)
            if baseline is not None:
                path = root / '.nox/baseline.json'
                path.parent.mkdir(parents=True, exist_ok=True)
                path.write_text(json.dumps({'entries': baseline}))
            if findings is not None or raw is not None:
                (root / 'nox-results').mkdir()
                (root / 'nox-results/findings.json').write_text(
                    raw if raw is not None else json.dumps({'findings': findings}))
            result = subprocess.run([sys.executable, '-I', str(SCRIPT)], cwd=d,
                                    text=True, capture_output=True, check=False)
            return result.returncode, result.stdout + result.stderr

    def passes(self, *args, **kwargs):
        status, out = self.check(*args, **kwargs)
        self.assertEqual(status, 0, out)
        return out

    def fails(self, *args, **kwargs):
        status, out = self.check(*args, **kwargs)
        self.assertNotEqual(status, 0, out)
        return out

    def test_no_findings_pass(self):
        self.passes([])

    def test_results_that_cannot_be_read_fail(self):
        self.fails(None)
        for raw in ['', 'nonsense', '{}', '{"findings": null}']:
            with self.subTest(raw=raw):
                self.fails([], raw=raw)

    def test_a_live_finding_fails_at_any_severity(self):
        for status in [None, '', 'new', 'vex_under_investigation', 'something-new']:
            with self.subTest(status=status):
                self.assertIn('SEC-001 a.py:3', self.fails([finding(status)]))

    def test_a_baseline_entry_needs_its_reason(self):
        found = [finding('baselined')]
        self.passes(found, baseline=[entry(reason='made up: a fixture value')])
        for baseline in [[entry()], [entry(reason='  ')], [entry('other', 'x')], [], None]:
            with self.subTest(baseline=baseline):
                self.fails(found, baseline=baseline)

    def test_an_expired_reason_does_not_cover_a_live_entry(self):
        old = dict(entry(reason='made up'), expires_at='2020-01-01T00:00:00Z')
        self.fails([finding('baselined')], baseline=[old, entry()])

    def test_a_baseline_entry_under_a_retired_fingerprint_counts(self):
        self.passes([finding('baselined', AliasFingerprints=['old'])], baseline=[entry('old', 'made up')])

    def test_a_directive_needs_its_reason(self):
        found = [finding('suppressed')]
        for body in ['a\nb\nkey  # nox:ignore SEC-001 -- made up\n',
                     'a\n# nox:ignore SEC-001 -- made up\nkey\n',
                     'a\n// nox:disable SEC-009,SEC-001 -- made up\nkey\n',
                     '# nox:ignore SEC-001 -- made up\n# nox:ignore SEC-002 -- other\nkey\n',
                     'a\nb\nkey  /* nox:ignore SEC-001 -- made up */\n']:
            with self.subTest(body=body):
                self.passes(found, files={'a.py': body})
        for body in ['a\nb\nkey  # nox:ignore SEC-001\n',
                     'a\n# nox:ignore SEC-001 --\nkey\n',
                     'a\nb\nkey  # nox:ignore SEC-001 -- expires:2030-01-01\n',
                     'a\nb\nkey  <!-- nox:ignore SEC-001 -->\n',
                     'a\nb\nkey  # nox:ignore SEC-002 -- another rule\n',
                     '# nox:ignore SEC-001 -- far away\nother code\nkey\n',
                     'a\nb\nkey\n']:
            with self.subTest(body=body):
                self.fails(found, files={'a.py': body})
        self.fails(found)

    def test_a_vex_waiver_is_not_a_record(self):
        for status in ['vex_not_affected', 'vex_fixed']:
            self.fails([finding(status)])


if __name__ == '__main__':
    unittest.main()
