#!/usr/bin/env python3
"""Package verified binaries and source without including build caches."""
import argparse
import hashlib
import json
from pathlib import Path
import tarfile
import zipfile

ROOT = Path(__file__).resolve().parents[1]


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('directory', nargs='?', type=Path, default=ROOT / 'dist')
    args = parser.parse_args()
    out = args.directory.resolve()
    manifest = json.loads((out / 'manifest.json').read_text())
    if manifest.get('source'):
        parser.error('this packager is for interpreter releases, not --source application builds')
    go_files = sorted(list(ROOT.glob('*.go')) + list((ROOT / 'internal').rglob('*.go')) + list((ROOT / 'cmd').rglob('*.go')) + [ROOT / 'go.mod', ROOT / 'go.sum'] + [p for p in (ROOT / 'vendor').rglob('*') if p.is_file()])
    fingerprint = hashlib.sha256()
    for path in go_files:
        fingerprint.update(str(path.relative_to(ROOT)).encode() + b'\0' + path.read_bytes())
    if fingerprint.hexdigest() != manifest['source_sha256']:
        parser.error('source changed since the binaries were built')
    source = go_files + [ROOT / 'README.md', ROOT / 'Makefile', ROOT / '.gitignore']
    source += [p for p in (ROOT / 'examples').rglob('*') if p.is_file() and p.suffix in ('.php', '.css', '.html', '.txt', '.json')] + list((ROOT / 'scripts').glob('*.py'))
    source += list((ROOT / 'tests').rglob('*.json'))
    source_entries = [(path, str(path.relative_to(ROOT))) for path in sorted(source)]
    binary_entries = []
    for entry in manifest['targets']:
        if entry['status'] == 'failed':
            parser.error('resolve unexpected build failures before packaging')
        if entry['status'] != 'built':
            continue
        path = out / entry['file']
        if hashlib.sha256(path.read_bytes()).hexdigest() != entry['sha256']:
            parser.error('checksum mismatch: ' + str(path))
        binary_entries.append((path, 'dist/' + path.name))
    for name in ('manifest.json', 'SHA256SUMS', 'integrity.json', 'validation.json', 'tests.json', 'fuzz.log', 'vet.log', 'custom-integration.json', 'repl-server-integration.json', 'repl-export-integration.json', 'repl-editor-integration.json', 'explode-integration.json', 'runtime-extensions-integration.json', 'race.log'):
        path = out / name
        if path.exists():
            binary_entries.append((path, 'dist/' + name))
    binary_entries += [(path, 'dist/logs/' + path.name) for path in sorted((out / 'logs').glob('*.log'))]
    archives = []
    for name, entries in [('php53-source.tar.gz', source_entries), ('php53-all-targets.tar.gz', source_entries + binary_entries)]:
        output = out / name
        temporary = out / ('.' + name + '.tmp')
        with tarfile.open(temporary, 'w:gz', compresslevel=6) as archive:
            for path, relative in entries:
                archive.add(path, arcname='php53-go/' + relative)
        temporary.replace(output)
        digest = hashlib.sha256(output.read_bytes()).hexdigest()
        archives.append(f'{digest}  {name}\n')
        print(f'{output}: {output.stat().st_size:,} bytes')
    output = out / 'php53-source.zip'
    temporary = out / '.php53-source.zip.tmp'
    with zipfile.ZipFile(temporary, 'w', zipfile.ZIP_DEFLATED, compresslevel=6) as archive:
        for path, relative in source_entries:
            archive.write(path, arcname='php53-go/' + relative)
    with zipfile.ZipFile(temporary) as archive:
        if archive.testzip() is not None:
            raise SystemExit('source ZIP integrity check failed')
    temporary.replace(output)
    archives.append(f'{hashlib.sha256(output.read_bytes()).hexdigest()}  {output.name}\n')
    print(f'{output}: {output.stat().st_size:,} bytes')
    (out / 'ARCHIVE_SHA256SUMS').write_text(''.join(archives))


if __name__ == '__main__':
    main()
