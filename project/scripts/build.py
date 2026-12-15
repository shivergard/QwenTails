#!/usr/bin/env python3
"""Remaster verified Tails 7.18 into a separate BIOS/UEFI hybrid ISO.

Run on the build server, with the original ISO mounted at BUILD/iso and its
filesystem mounted at BUILD/root, plus a writable overlay mounted at BUILD/merged.
Run prepare_packages.py once before this script. No target services are started.
"""
import hashlib
import fcntl
import os
from pathlib import Path
import shutil
import subprocess

B = Path(os.environ.get('QWENTAILS_BUILD', '/home/ubuntu/qwentails-build'))
R = B / 'merged'
P = B / 'project'
T = B / 'iso-tree'
OUT = Path(os.environ.get('QWENTAILS_OUTPUT', '/home/ubuntu/qwentails-releases/QwenTails-7.18-amd64.iso'))
lock = (B / 'build.lock').open('w')
fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)

def run(*args):
    subprocess.run([str(x) for x in args], check=True)

def write(path, text):
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(text)

run('cp', '-a', str(P / 'overlay') + '/.', R)
# The source checkout belongs to the build user. Its ownership must never leak
# into root-run service scripts or sudoers inside the live system (UID 1000 is
# the live desktop user). Only the website below is intentionally user writable.
os.chown(R, 0, 0)
R.chmod(0o755)
for source in (P / 'overlay').rglob('*'):
    target = R / source.relative_to(P / 'overlay')
    os.chown(target, 0, 0, follow_symlinks=False)
    if source.is_dir(): target.chmod(0o755)
for path in list((R / 'usr/local/bin').glob('qwen*')) + list((R / 'usr/local/bin').glob('codex*')) + list((R / 'usr/local/lib').glob('qwentails-*')):
    path.chmod(0o755)
(R / 'usr/local/bin/tails-upgrade-frontend-wrapper').chmod(0o755)
(R / 'usr/local/bin/Blackout').chmod(0o755)
(R / 'usr/local/lib/persistent-storage/on-activated-hooks/90-qwentails-identities').chmod(0o755)
# The upstream upgrade checker cannot upgrade a custom derivative safely.
# Keep its manual desktop entry informative, and mask every automatic OS check.
for scope, names in [('user', ['tails-upgrade-frontend.service', 'tails-security-check.service']),
                     ('system', ['apt-daily.timer', 'apt-daily.service', 'apt-daily-upgrade.timer', 'apt-daily-upgrade.service'])]:
    for name in names:
        target = R / 'etc/systemd' / scope / name
        target.parent.mkdir(parents=True, exist_ok=True)
        target.unlink(missing_ok=True)
        target.symlink_to('/dev/null')
for path in (R / 'etc/sudoers.d').glob('zzz_qwentails-*'): path.chmod(0o440)
(R / 'opt/qwentails').mkdir(parents=True, exist_ok=True)
run('cp', '-a', str(B / 'toolchains') + '/.', R / 'opt/qwentails')
run('chown', '-R', 'root:root', R / 'opt/qwentails')
# rustup installs some SDK directories as 0700. Once owned by root in a live
# image that prevents amnesia from running rustc; all SDK assets are public.
run('chmod', '-R', 'a+rX,go-w', R / 'opt/qwentails')
for package, names in [('go', ['go', 'gofmt']), ('rust', ['rustc', 'rustdoc', 'cargo', 'rustfmt', 'cargo-fmt', 'clippy-driver', 'cargo-clippy'])]:
    for name in names:
        link = R / 'usr/local/bin' / name
        link.unlink(missing_ok=True)
        link.symlink_to(f'/opt/qwentails/{package}/bin/{name}')
# Go locates its trimmed SDK through /proc/self/exe. Match the boot environment
# for version checks, then unmount proc before making the filesystem image.
run('mount', '--bind', '/proc', R / 'proc')
try:
    for cmd in (['/usr/local/bin/go', 'version'], ['/usr/local/bin/rustc', '--version'],
                ['/usr/local/bin/cargo', '--version'], ['/opt/qwentails/codex/bin/codex', '--version'],
                ['/usr/bin/gcc', '--version'], ['/usr/bin/screen', '--version']):
        run('chroot', R, '/usr/sbin/runuser', '-u', 'nobody', '--', *cmd)
finally:
    run('umount', R / 'proc')
run('install', '-m', '755', B / 'php53', R / 'usr/local/bin/php53')
run('install', '-D', '-m', '755', B / 'sources/llm.asm/build/asm-llm', R / 'opt/qwentails/bin/asm-llm')
model = Path(os.environ.get('QWENTAILS_MODEL', '/home/ubuntu/fable-os-build-tools/qwen-test/qwen3-0.6b-q8.asmbin'))
run('install', '-D', '-m', '644', model, R / 'opt/qwentails/models' / model.name)
run('chown', '-R', '1000:1000', R / 'var/www/gophp')
for name in ('web', 'keys', 'sshd', 'onion-address', 'selftest'):
    link = R / f'etc/systemd/system/multi-user.target.wants/qwentails-{name}.service'
    link.unlink(missing_ok=True)
    if name == 'onion-address':
        link = R / f'etc/systemd/system/tor@default.service.wants/qwentails-{name}.service'
        link.parent.mkdir(parents=True, exist_ok=True)
        link.unlink(missing_ok=True)
    link.symlink_to(f'../qwentails-{name}.service')
torrc = (B / 'root/etc/tor/torrc').read_text()
write(R / 'etc/tor/torrc', torrc)
run('chroot', R, '/usr/sbin/visudo', '-c', '-f', '/etc/sudoers.d/zzz_qwentails-poweroff')
run('chroot', R, '/usr/sbin/visudo', '-c', '-f', '/etc/sudoers.d/zzz_qwentails-tools')
assert not list((R / 'etc/ssh').glob('ssh_host_*')), 'Image contains build-time SSH keys'
licenses = R / 'usr/share/doc/qwentails'
licenses.mkdir(parents=True, exist_ok=True)
shutil.copy2(B / 'sources/llm.asm/LICENSE', licenses / 'llm.asm-LICENSE')
for source in (B / 'sources/gophpnik').glob('LICENSE*'): shutil.copy2(source, licenses / ('GoPHPnik-' + source.name))
run('cp', '-a', P / 'licenses/.', licenses)

if not T.exists():
    shutil.copytree(B / 'iso', T)
    run('chmod', '-R', 'u+w', T)
squash = T / 'live/filesystem.squashfs'
# zstd bounds build time. The upstream Linux kernel supports this compressor.
if os.environ.get('QWENTAILS_REUSE_SQUASH') != '1':
    squash.unlink(missing_ok=True)
    run('mksquashfs', R, squash, '-noappend', '-comp', 'zstd', '-Xcompression-level', '5',
        '-processors', str(min(4, os.cpu_count() or 2)), '-mem', '1G', '-no-progress')
write(T / 'QWENTAILS', 'QwenTails 7.18 custom live system\n')
args = ('boot=live config nopersistence noprompt timezone=Etc/UTC noautologin module=Tails '
        'slab_nomerge slub_debug=FZ mce=0 vsyscall=none init_on_free=1 mds=full,nosmt '
        'page_alloc.shuffle=1 randomize_kstack_offset=on efi_pstore.pstore_disable=1 '
        'erst_disable spec_store_bypass_disable=on systemd.condition_needs_update=no proc_mem.force_override=ptrace')
# Keep the normal greeter: its network/bridge choices are part of Tails startup.
# Diagnostics runs identical services with an additional opt-in serial selftest.
entries = [('live', 'QwenTails 7.18 with Qwen', ' quiet'),
           ('diagnostics', 'QwenTails diagnostics (serial)', ' qwentails.selftest plymouth.enable=0 console=tty0 console=ttyS0,115200'),
           ('networktest', 'QwenTails onion network test', ' qwentails.selftest qwentails.network-test plymouth.enable=0 console=tty0 console=ttyS0,115200'),
           ('ram', 'QwenTails in RAM (release boot USB)', ' toram qwentails.ram quiet'),
           ('ramtest', 'QwenTails RAM USB removal test (serial)', ' toram qwentails.ram qwentails.selftest qwentails.ram-test console=tty0 console=ttyS0,115200'),
           ('noqwen', 'QwenTails 7.18 without Qwen (lower RAM)', ' qwentails.no-qwen quiet'),
           ('noqwentest', 'QwenTails without Qwen diagnostics (serial)', ' qwentails.no-qwen qwentails.selftest plymouth.enable=0 console=tty0 console=ttyS0,115200')]
bios = 'serial 0 115200\nui vesamenu.c32\nprompt 0\ntimeout 40\ndefault live\nmenu title QwenTails 7.18\n'
grub = 'serial --unit=0 --speed=115200\nterminal_input console serial\nterminal_output console serial\nset timeout=4\nset default=0\n'
for ident, label, extra in entries:
    bios += f'label {ident}\n menu label {label}\n kernel /live/vmlinuz\n append initrd=/live/initrd.img {args}{extra}\n'
    # Tails' shutdown preparation parses initrd= from /proc/cmdline. Loading
    # it with GRUB's initrd command alone boots but breaks memory-erasure setup.
    grub += f"menuentry '{label}' {{\n linux /live/vmlinuz initrd=/live/initrd.img {args}{extra}\n initrd /live/initrd.img\n}}\n"
write(T / 'isolinux/isolinux.cfg', bios)
write(T / 'EFI/debian/grub.cfg', grub)
write(B / 'bootstrap.cfg', 'search --file --set=root /QWENTAILS\nconfigfile /EFI/debian/grub.cfg\n')
efi = B / 'efi-tree/EFI/BOOT'
efi.mkdir(parents=True, exist_ok=True)
run('grub-mkstandalone', '-O', 'x86_64-efi', '-o', efi / 'BOOTX64.EFI',
    '--locales=', '--fonts=', 'boot/grub/grub.cfg=' + str(B / 'bootstrap.cfg'))
(T / 'boot').mkdir(exist_ok=True)
fat = T / 'boot/efi.img'
with fat.open('wb') as f: f.truncate(16 * 1024 * 1024)
run('mkfs.vfat', fat)
run('mcopy', '-i', fat, '-s', B / 'efi-tree/EFI', '::/')
OUT.unlink(missing_ok=True)
run('xorriso', '-as', 'mkisofs', '-r', '-J', '-joliet-long', '-V', 'QWENTAILS_7_18',
    '-isohybrid-mbr', '/usr/lib/ISOLINUX/isohdpfx.bin',
    '-b', 'isolinux/isolinux.bin', '-c', 'isolinux/boot.cat', '-no-emul-boot',
    '-boot-load-size', '4', '-boot-info-table', '-eltorito-alt-boot',
    '-e', 'boot/efi.img', '-no-emul-boot', '-isohybrid-gpt-basdat', '-o', OUT, T)
if os.environ.get('SUDO_UID') and os.environ.get('SUDO_GID'):
    os.chown(OUT, int(os.environ['SUDO_UID']), int(os.environ['SUDO_GID']))
print('BUILT', OUT, OUT.stat().st_size, flush=True)
