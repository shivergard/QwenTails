#!/usr/bin/env python3
"""Compare feature probes with a real PHP 5.3 CLI. This is not a conformance certification."""
import argparse
import collections
import json
import os
from pathlib import Path
import subprocess
import tempfile

ROOT = Path(__file__).resolve().parents[1]


def execute(command, case, directory, timeout):
    directory.mkdir()
    source = directory / 'case.php'
    source.write_text('<?php\n' + case['code'] + '\n')
    for relative, data in case.get('files', {}).items():
        target = directory / relative
        if not target.resolve().is_relative_to(directory.resolve()):
            raise ValueError('fixture path escapes case directory')
        target.parent.mkdir(parents=True, exist_ok=True)
        target.write_text(data)
    try:
        result = subprocess.run(command + [str(source)], cwd=directory, env=dict(os.environ, TZ='UTC'), capture_output=True, timeout=timeout)
        normalize = lambda data: data.decode('utf-8', errors='backslashreplace').replace(str(directory), '<case>')
        return {'exit_code': result.returncode, 'stdout': normalize(result.stdout), 'stderr': normalize(result.stderr)}
    except subprocess.TimeoutExpired:
        return {'timeout': True}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--reference', type=Path, required=True)
    parser.add_argument('--candidate', type=Path, required=True)
    parser.add_argument('--candidate-arg', action='append', default=[])
    parser.add_argument('--report', type=Path, default=ROOT / 'dist/compatibility.json')
    parser.add_argument('--timeout', type=float, default=10)
    args = parser.parse_args()
    reference = str(args.reference.resolve())
    version = subprocess.check_output([reference, '-n', '-r', 'echo PHP_VERSION;'], timeout=args.timeout, text=True)
    if not version.startswith('5.3.'):
        parser.error('reference must be PHP 5.3, got ' + version)
    cases = json.loads((ROOT / 'tests/compatibility/cases.json').read_text())
    results = []
    with tempfile.TemporaryDirectory(prefix='php53-compatibility-') as temporary:
        root = Path(temporary)
        for index, case in enumerate(cases):
            expected = execute([reference, '-n', '-d', 'date.timezone=UTC', '-d', 'short_open_tag=1'], case, root / f'{index}-reference', args.timeout)
            actual = execute([str(args.candidate.resolve())] + args.candidate_arg, case, root / f'{index}-candidate', args.timeout)
            if expected.get('exit_code') != 0:
                status = 'invalid_reference_fixture'
            elif actual == expected:
                status = 'matched'
            else:
                status = 'mismatch'
            result = {'name': case['name'], 'category': case['category'], 'status': status, 'reference': expected, 'candidate': actual}
            results.append(result)
            print(f'{status:26} {case["name"]}', flush=True)
    report = {'reference_version': version, 'candidate': str(args.candidate.resolve()), 'candidate_args': args.candidate_arg, 'summary': dict(collections.Counter(result['status'] for result in results)), 'fixtures': results, 'scope': 'Feature smoke tests, not the upstream PHP conformance suite.'}
    args.report.parent.mkdir(parents=True, exist_ok=True)
    args.report.write_text(json.dumps(report, indent=2) + '\n')
    print(json.dumps(report['summary']))
    return 0 if all(result['status'] == 'matched' for result in results) else 1


if __name__ == '__main__':
    raise SystemExit(main())
