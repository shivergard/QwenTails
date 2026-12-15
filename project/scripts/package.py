#!/usr/bin/env python3
"""Package sources and evidence beside the already-tested standalone ISO."""
import hashlib
import json
import os
from pathlib import Path
import shutil
import tarfile

B = Path('/home/ubuntu/qwentails-build')
R = Path(os.environ.get('QWENTAILS_RELEASE', '/home/ubuntu/qwentails-releases'))
P = B / 'project'
R.mkdir(exist_ok=True)
for name in ['README.md', 'BUILDING.md', 'PROVENANCE.json', 'run.sh', 'Dockerfile']:
    shutil.copy2(P / name, R / name)
(R / 'run.sh').chmod(0o755)
v = R / 'validation'; v.mkdir(exist_ok=True)
for f in (B / 'validation').iterdir():
    if f.suffix in ('.json', '.serial', '.png', '.log', '.sha256') and not f.name.startswith('debug'):
        shutil.copy2(f, v / f.name)
for name in ['context.json', 'packages.json', 'toolchains.json']:
    shutil.copy2(P / 'validation' / name, v / name)
for name in ['gophp-tests.log', 'qwen-build.log', 'qwen-native.log', 'build-r6.log', 'build-usb.log', 'packages-r3.log']:
    shutil.copy2(B / 'logs' / name, v / name)

def filter_member(member):
    parts = Path(member.name).parts
    if member.name in ('project/RELEASE.json', 'project/SHA256SUMS', 'project/validation/RESULTS.json'): return None
    if member.name.startswith('project/validation/') and Path(member.name).name not in ('context.json', 'packages.json', 'toolchains.json'): return None
    if any(p in ('.git', '__pycache__', '.build-cache') for p in parts): return None
    if member.name.startswith('sources/llm.asm/build/'): return None
    if 'progress' in member.name: return None
    member.uid = member.gid = 0
    member.uname = member.gname = 'root'
    return member

archive = R / 'QwenTails-build-materials.tar.gz'
with tarfile.open(archive, 'w:gz') as tar:
    tar.add(P, arcname='project', filter=filter_member)
    tar.add(B / 'sources', arcname='sources', filter=filter_member)
    tar.add(B / 'toolchains', arcname='toolchains', filter=filter_member)
    tar.add(B / 'packages', arcname='packages', filter=filter_member)
    tar.add(v, arcname='validation', filter=filter_member)
# Read all regular-file members back to catch a damaged archive before delivery.
with tarfile.open(archive) as tar:
    for member in tar:
        if member.isfile():
            with tar.extractfile(member) as f:
                while f.read(1024 * 1024): pass
manifest = []
lines = []
for f in [R / 'QwenTails-7.18-amd64.iso', R / 'QwenTails-7.18-amd64.img', archive]:
    with f.open('rb') as stream: digest = hashlib.file_digest(stream, 'sha256').hexdigest()
    lines.append(f'{digest}  {f.name}\n')
    manifest.append({'file': f.name, 'bytes': f.stat().st_size, 'sha256': digest})
(R / 'SHA256SUMS').write_text(''.join(lines))
(R / 'RELEASE.json').write_text(json.dumps({'artifacts': manifest}, indent=2) + '\n')
print(json.dumps(manifest, indent=2))
