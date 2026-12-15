#!/usr/bin/env python3
"""Verify cross-build artifacts without executing foreign-platform binaries."""
import argparse
import hashlib
import json
from pathlib import Path
import shutil
import subprocess


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('directory', type=Path, nargs='?', default=Path(__file__).resolve().parents[1] / 'dist')
    args = parser.parse_args()
    root = args.directory.resolve()
    manifest = json.loads((root / 'manifest.json').read_text())
    built = []
    unavailable = []
    formats = {}
    checksums = {}
    for line in (root / 'SHA256SUMS').read_text().splitlines():
        digest, name = line.split('  ', 1)
        checksums[name] = digest
    targets = set()
    for entry in manifest['targets']:
        target = entry['target']
        if target in targets:
            raise SystemExit(f'duplicate target: {target}')
        targets.add(target)
        if entry['status'] != 'built':
            unavailable.append({'target': target, 'status': entry['status'], 'error': entry.get('error', '')})
            continue
        path = root / entry['file']
        digest = hashlib.sha256(path.read_bytes()).hexdigest()
        if digest != entry['sha256'] or digest != checksums.get(entry['file']):
            raise SystemExit(f'checksum mismatch: {path}')
        if path.stat().st_size != entry['bytes'] or entry['bytes'] == 0:
            raise SystemExit(f'size mismatch: {path}')
        built.append(target)
        if shutil.which('file'):
            formats[target] = subprocess.check_output(['file', '-b', str(path)], text=True).strip()
    if len(checksums) != len(built):
        raise SystemExit('checksum list and manifest differ')
    report = {
        'source_sha256': manifest['source_sha256'],
        'verified_artifacts': len(built),
        'architectures': sorted({target.split('/')[1] for target in built}),
        'unavailable': unavailable,
        'formats': formats,
        'execution_tested': False,
    }
    (root / 'integrity.json').write_text(json.dumps(report, indent=2) + '\n')
    print(f'Verified {len(built)} artifacts, {len(report["architectures"])} CPU architectures; {len(unavailable)} unavailable targets.')
    for entry in unavailable:
        print(f'  {entry["target"]}: {entry["status"]}')
    return 1 if any(entry['status'] == 'failed' for entry in unavailable) else 0


if __name__ == '__main__':
    raise SystemExit(main())
