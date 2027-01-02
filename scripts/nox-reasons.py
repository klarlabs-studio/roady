#!/usr/bin/env python3
"""Fail on every nox finding without a recorded reason.

Every finding is fixed, or recorded with why it is accepted: a baseline entry
with a reason in .nox/baseline.json, or a "nox:ignore RULE -- reason" at the
site. nox itself waives on both without one, and a finding
does not carry its reason, so it is looked up where it was recorded. The same
rule as nox-require-reasons in klarlabs-studio/.github, less what roady does not
use: a baseline elsewhere and VEX waivers fail here.

Run from the repository root; reads nox-results/findings.json. Findings nox never produces (scan.exclude,
disabled rules) are not seen here.
"""
import datetime, json, os, re, sys

def stop(message):
    print('::error::' + message)
    sys.exit(1)

def read_json(path):
    try:
        with open(path, encoding='utf-8') as f:
            return json.load(f)
    except (OSError, ValueError) as error:
        stop(f'cannot read {path}: {error}')

findings = read_json('nox-results/findings.json')
findings = findings.get('findings') if isinstance(findings, dict) else None
if not isinstance(findings, list):
    stop('nox-results/findings.json has no list of findings')

said = lambda v: isinstance(v, str) and v.strip() != ''

def live(entry):
    end = entry.get('expires_at')
    if not end:
        return True
    end = datetime.datetime.fromisoformat(end.replace('Z', '+00:00'))
    return end > datetime.datetime.now(datetime.timezone.utc)

baseline_path = '.nox/baseline.json'
reasoned = set()
if os.path.exists(baseline_path):
    for entry in read_json(baseline_path).get('entries') or []:
        if said(entry.get('reason')) and live(entry):
            reasoned.add(entry.get('fingerprint'))

directive = re.compile(r'(?://|#|--|/\*|<!--)\s*nox:(?:ignore|disable)\s+([\w-]+(?:[,\s]+\w+-[\w-]+)*)\s*(?:--(?!>)\s*(.*))?')
comment = ('//', '#', '--', '/*', '<!--')

def site_reason(path, line, rule):
    try:
        with open(path, encoding='utf-8', errors='replace') as f:
            lines = f.read().split('\n')
    except OSError:
        return False
    # The finding's own line, then the directive comments above it.
    at = line - 1
    while 0 <= at < len(lines):
        text = lines[at].strip()
        found = directive.search(text)
        if found and rule in re.split(r'[,\s]+', found[1]):
            reason = re.sub(r'expires:\d{4}-\d{2}-\d{2}', '', found[2] or '')
            reason = re.sub(r'(\*/|-->)\s*$', '', reason.strip())
            if said(reason):
                return True
        at -= 1
        if at < 0:
            break
        above = lines[at].strip()
        if above and not (above.startswith(comment) and directive.search(above)):
            break
    return False

missing = []
for f in findings:
    status = f.get('Status') or ''
    where = f.get('Location') or {}
    path, line, rule = where.get('FilePath', ''), where.get('StartLine', 0), f.get('RuleID', '')
    if status == 'baselined':
        prints = [f.get('Fingerprint')] + (f.get('AliasFingerprints') or [])
        why = '' if reasoned.intersection(prints) else 'its baseline entry records no reason'
    elif status == 'suppressed':
        why = '' if site_reason(path, line, rule) else 'its nox:ignore records no reason (-- why)'
    elif status in ('vex_not_affected', 'vex_fixed'):
        why = 'VEX waivers are not read here; record it in the baseline or at the site'
    else:
        why = 'nothing waives it'
    if why:
        missing.append(' '.join(f"{f.get('Severity')} {rule} {path}:{line} - {why}".split()))

print(f'findings: {len(findings)}, without a recorded reason: {len(missing)}')
if missing:
    for row in missing:
        print('  ' + row)
    stop('Fix these, or record why each is accepted: nox baseline add -reason, '
         'or a "nox:ignore RULE -- reason" at the site.')
