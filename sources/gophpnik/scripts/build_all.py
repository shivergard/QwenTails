#!/usr/bin/env python3
"""Cross-build every target advertised by the installed Go toolchain.

Every attempted target has a manifest entry. SDK-dependent targets are recorded,
never represented by placeholders or binaries for the wrong platform.
"""
import argparse
import hashlib
import json
import os
from pathlib import Path
import platform
import shutil
import subprocess
import sys
import time

ROOT = Path(__file__).resolve().parents[1]


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--out', type=Path, default=ROOT / 'dist')
    parser.add_argument('--source', type=Path, help='build this PHP application for each target instead of the CLI')
    parser.add_argument('--targets', help='comma-separated GOOS/GOARCH targets; default: go tool dist list')
    parser.add_argument('--resume', action='store_true', help='reuse verified artifacts from an interrupted build of the same source')
    parser.add_argument('--jobs', type=int, default=2, choices=(1, 2), help='maximum concurrent Go compiler jobs')
    parser.add_argument('--strict', action='store_true', help='fail if any target requires an SDK as well as on unexpected failures')
    parser.add_argument('--cache-limit-mb', type=int, default=450, help='prune this script\'s private Go cache above this size between builds')
    args = parser.parse_args()
    out = args.out.resolve()
    out.mkdir(parents=True, exist_ok=True)
    logs = out / 'logs'
    logs.mkdir(exist_ok=True)
    cache = ROOT / '.build-cache'
    cache.mkdir(exist_ok=True)
    env = dict(os.environ, CGO_ENABLED='0', GOWORK='off', GOTOOLCHAIN='local', GOFLAGS='', GOMAXPROCS='2', GOCACHE=str(cache), GOMEMLIMIT='192MiB')
    targets = subprocess.check_output(['go', 'tool', 'dist', 'list'], text=True).split()
    if args.targets:
        requested = args.targets.split(',')
        invalid = set(requested) - set(targets)
        if invalid:
            parser.error('unsupported targets: ' + ', '.join(sorted(invalid)))
        targets = requested
    source_files = sorted(list(ROOT.glob('*.go')) + list((ROOT / 'internal').rglob('*.go')) + list((ROOT / 'cmd').rglob('*.go')) + [ROOT / 'go.mod', ROOT / 'go.sum'] + [p for p in (ROOT / 'vendor').rglob('*') if p.is_file()])
    if args.source:
        source_files.append(args.source.resolve())
    def source_digest():
        digest = hashlib.sha256()
        for path in source_files:
            label = path.relative_to(ROOT) if path.is_relative_to(ROOT) else path
            digest.update(str(label).encode() + b'\0' + path.read_bytes())
        return digest.hexdigest()
    initial_digest = source_digest()
    version = subprocess.check_output(['go', 'version'], text=True).strip()
    manifest = {'toolchain': version, 'host': platform.platform(), 'source': str(args.source.resolve()) if args.source else None, 'source_sha256': initial_digest, 'targets': []}
    host_cli = None
    if args.source:
        host_cli = out / ('php53-builder.exe' if os.name == 'nt' else 'php53-builder')
        host_env = {k: v for k, v in env.items() if k not in ('GOOS', 'GOARCH')}
        subprocess.run(['go', 'build', f'-p={args.jobs}', '-trimpath', '-buildvcs=false', '-ldflags=-s -w', '-o', str(host_cli), './cmd/php53'], cwd=ROOT, env=host_env, check=True)
    previous = {}
    if args.resume and (out / 'manifest.json').exists():
        old = json.loads((out / 'manifest.json').read_text())
        if old.get('source_sha256') != initial_digest or old.get('source') != manifest['source'] or old.get('toolchain') != version:
            parser.error('cannot resume: source, application, or Go toolchain changed')
        previous = {entry['target']: entry for entry in old['targets']}
    checksums = []
    for index, target in enumerate(targets, 1):
        if source_digest() != initial_digest:
            raise SystemExit('Source changed during release build; rerun to create a consistent release.')
        goos, goarch = target.split('/')
        name = 'app' if args.source else 'php53'
        suffix = '.exe' if goos == 'windows' else '.wasm' if goarch == 'wasm' else ''
        output = out / (name + '-' + target.replace('/', '-') + suffix)
        cached = previous.get(target, {})
        if cached.get('status') == 'built' and output.exists() and hashlib.sha256(output.read_bytes()).hexdigest() == cached.get('sha256'):
            manifest['targets'].append(cached)
            checksums.append(f"{cached['sha256']}  {output.name}\n")
            print(f'[{index}/{len(targets)}] {target}: verified existing artifact', flush=True)
            continue
        if cached.get('status') == 'sdk_required':
            manifest['targets'].append(cached)
            print(f'[{index}/{len(targets)}] {target}: SDK required (previous attempt)', flush=True)
            continue
        temporary = out / ('.' + output.name + '.tmp')
        log = logs / (target.replace('/', '-') + '.log')
        started = time.monotonic()
        print(f'[{index}/{len(targets)}] {target}', flush=True)
        target_env = dict(env, GOOS=goos, GOARCH=goarch)
        if args.source:
            cmd = [str(host_cli), 'compile', '-o', str(temporary), '-target', target, str(args.source.resolve())]
            target_env = {k: v for k, v in env.items() if k not in ('GOOS', 'GOARCH')}
        else:
            cmd = ['go', 'build', f'-p={args.jobs}', '-trimpath', '-buildvcs=false', '-ldflags=-s -w', '-o', str(temporary), './cmd/php53']
        with log.open('wb') as stream:
            result = subprocess.run(cmd, cwd=ROOT, env=target_env, stdout=stream, stderr=subprocess.STDOUT)
        entry = {'target': target, 'seconds': round(time.monotonic() - started, 2), 'log': str(log.relative_to(out))}
        if source_digest() != initial_digest:
            temporary.unlink(missing_ok=True)
            raise SystemExit('Source changed during release build; rerun to create a consistent release.')
        if result.returncode == 0:
            temporary.replace(output)
            digest = hashlib.sha256(output.read_bytes()).hexdigest()
            entry.update(status='built', file=output.name, bytes=output.stat().st_size, sha256=digest)
            checksums.append(f'{digest}  {output.name}\n')
            print(f'  built {output.name} ({entry["bytes"]:,} bytes)', flush=True)
        else:
            temporary.unlink(missing_ok=True)
            diagnostic = log.read_text(errors='replace').strip()
            sdk = goos in ('android', 'ios') and any(s in diagnostic for s in ('external', 'cgo', 'C compiler', 'SDK'))
            entry.update(status='sdk_required' if sdk else 'failed', error=diagnostic)
            print(f'  {entry["status"]}: {diagnostic[:500]}', flush=True)
        manifest['targets'].append(entry)
        (out / 'manifest.json').write_text(json.dumps(manifest, indent=2) + '\n')
        (out / 'SHA256SUMS').write_text(''.join(checksums))
        size = sum(p.stat().st_size for p in cache.rglob('*') if p.is_file())
        if size > args.cache_limit_mb * 1024 * 1024:
            shutil.rmtree(cache)
            cache.mkdir()
    (out / 'manifest.json').write_text(json.dumps(manifest, indent=2) + '\n')
    (out / 'SHA256SUMS').write_text(''.join(checksums))
    counts = {status: sum(e['status'] == status for e in manifest['targets']) for status in ('built', 'sdk_required', 'failed')}
    print(json.dumps(counts), flush=True)
    return 1 if counts['failed'] or args.strict and counts['sdk_required'] else 0


if __name__ == '__main__':
    sys.exit(main())
