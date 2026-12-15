#!/usr/bin/env python3
"""Install Debian build tools, SSH and Screen without starting target services."""
from pathlib import Path
import hashlib, json, os, shutil, subprocess
B = Path(os.environ.get('QWENTAILS_BUILD', '/home/ubuntu/qwentails-build'))
R = B / 'merged'
# Overlayfs inherits the build directory's owner until explicitly corrected.
# Package postinst/tmpfiles checks reject a UID-1000 root above root-owned /run.
os.chown(R, 0, 0)
R.chmod(0o755)
def run(*args): subprocess.run([str(x) for x in args], check=True)
restore = {}
for rel in ('etc/resolv.conf', 'usr/sbin/policy-rc.d', 'etc/apt/apt.conf.d/80tails-additional-software', 'etc/apt/sources.list.d/qwentails-build.list'):
    p = R / rel
    restore[rel] = (p.read_bytes(), p.stat().st_mode & 0o777) if p.exists() else None
try:
    (R / 'etc/resolv.conf').write_bytes(Path('/etc/resolv.conf').read_bytes())
    p = R / 'usr/sbin/policy-rc.d'; p.write_text('#!/bin/sh\nexit 101\n'); p.chmod(0o755)
    (R / 'etc/apt/apt.conf.d/80tails-additional-software').write_text('// Disabled only during image construction.\n')
    # Tails' tagged snapshot contains only packages used in upstream Tails;
    # compiler and server packages come from its Debian trixie base instead.
    (R / 'etc/apt/sources.list.d/qwentails-build.list').write_text('deb https://deb.debian.org/debian trixie main\ndeb https://security.debian.org/debian-security trixie-security main\n')
    for name in ('dev', 'dev/pts', 'proc', 'sys'):
        run('mount', '--bind', '/' + name, R / name)
    apt = ['chroot', R, '/usr/bin/env', '-i', 'PATH=/usr/sbin:/usr/bin:/sbin:/bin',
           'DEBIAN_FRONTEND=noninteractive', 'apt-get.real', '-o', 'Acquire::http::Proxy=DIRECT',
           '-o', 'Acquire::https::Proxy=DIRECT', '-o', 'Acquire::Check-Valid-Until=false']
    if os.environ.get('QWENTAILS_OFFLINE') == '1':
        cached = R / 'tmp/qwentails-packages'; cached.mkdir(exist_ok=True)
        packages = sorted((B / 'packages').glob('*.deb'))
        if not packages: raise RuntimeError('No cached Debian packages')
        expected = {item['file']:item['sha256'] for item in json.loads((B / 'project/validation/packages.json').read_text())}
        if {package.name for package in packages} != set(expected):
            raise RuntimeError('Cached package set differs from the release manifest')
        for package in packages:
            with package.open('rb') as f: digest = hashlib.file_digest(f, 'sha256').hexdigest()
            if digest != expected[package.name]: raise RuntimeError('Package checksum mismatch: ' + package.name)
        for package in packages: shutil.copy2(package, cached / package.name)
        run('chroot', R, '/usr/bin/env', '-i', 'PATH=/usr/sbin:/usr/bin:/sbin:/bin',
            'DEBIAN_FRONTEND=noninteractive', 'dpkg', '-i',
            *['/tmp/qwentails-packages/' + package.name for package in packages])
        shutil.rmtree(cached)
    else:
        run(*apt, 'update')
        # Incremental builds must not upgrade existing applications merely
        # because another preinstalled utility is added to the image.
        run(*apt, '-y', '--no-install-recommends', '--no-upgrade', 'install', 'gcc', 'libc6-dev', 'make', 'pkg-config', 'openssh-server', 'ripgrep', 'screen')
    dest = B / 'packages'; dest.mkdir(exist_ok=True)
    for p in (R / 'var/cache/apt/archives').glob('*.deb'):
        shutil.copy2(p, dest / p.name); p.unlink()
    manifest = [{'file':p.name, 'sha256':hashlib.sha256(p.read_bytes()).hexdigest()} for p in sorted(dest.glob('*.deb'))]
    (B / 'project/validation/packages.json').write_text(json.dumps(manifest, indent=2) + '\n')
finally:
    for name in ('sys', 'proc', 'dev/pts', 'dev'):
        subprocess.run(['umount', str(R / name)], check=False)
    for rel, item in restore.items():
        p = R / rel
        if item: p.write_bytes(item[0]); p.chmod(item[1])
        else: p.unlink(missing_ok=True)
    # Debian's postinst creates host keys; a distributable image must never
    # contain those. Our boot service generates an independent identity.
    for p in (R / 'etc/ssh').glob('ssh_host_*'): p.unlink()
    for unit in ('ssh.service', 'ssh.socket'):
        p = R / 'etc/systemd/system' / unit
        p.unlink(missing_ok=True); p.symlink_to('/dev/null')
