#!/usr/bin/env python3
"""Verify actual ISO payload bytes, critical ownership, and absence of onion keys."""
import hashlib
import json
import os
from pathlib import Path
import subprocess

B = Path('/home/ubuntu/qwentails-build')
iso = Path(os.environ.get('QWENTAILS_PAYLOAD_ISO', str(B / 'final-iso')))
squash = iso / 'live/filesystem.squashfs'
checked = []
for source in (B / 'project/overlay').rglob('*'):
    if not source.is_file() or '__pycache__' in source.parts: continue
    name = str(source.relative_to(B / 'project/overlay'))
    actual = subprocess.check_output(['unsquashfs', '-cat', str(squash), name])
    assert actual == source.read_bytes(), name
    checked.append(name)
listing = subprocess.check_output(['unsquashfs', '-ll', str(squash)], text=True)
assert 'hs_ed25519_secret_key' not in listing
assert not any('etc/ssh/ssh_host_' in line or line.endswith('/auth.json') or '-onion.key' in line for line in listing.splitlines())
assert 'squashfs-root/usr/bin/screen' in listing
assert '/run/screen/S-' not in listing and '/tmp/qwentails-screen-' not in listing
assert 'squashfs-root/etc/systemd/system-generators/systemd-ssh-generator -> /dev/null' in listing
for scope, names in [('user', ['tails-upgrade-frontend.service', 'tails-security-check.service']),
                     ('system', ['apt-daily.timer', 'apt-daily.service', 'apt-daily-upgrade.timer', 'apt-daily-upgrade.service'])]:
    for name in names:
        assert f'squashfs-root/etc/systemd/{scope}/{name} -> /dev/null' in listing
for name in ['usr/local/bin/Blackout', 'usr/local/lib/qwentails-blackout', 'usr/local/lib/qwentails-blackout-control', 'usr/local/lib/qwentails-blackout-display', 'usr/local/bin/codex', 'usr/local/bin/codex-clearnet', 'usr/local/lib/qwentails-codex-clearnet', 'usr/local/lib/qwentails-ssh-authorize', 'usr/local/lib/qwentails-release-usb']:
    line = next(line for line in listing.splitlines() if line.endswith(' squashfs-root/' + name))
    assert line.startswith('-rwxr-xr-x root/root'), line
torrc = subprocess.check_output(['unsquashfs', '-cat', str(squash), 'etc/tor/torrc'])
assert torrc == (B / 'root/etc/tor/torrc').read_bytes()
assert 'multi-user.target.wants/qwentails-blackout.service' not in listing
assert 'squashfs-root/run/qwentails-blackout/active' not in listing
root = next(line for line in listing.splitlines() if line.endswith(' squashfs-root'))
assert root.startswith('drwxr-xr-x root/root'), root
for name in checked:
    if name.startswith('var/www/'): continue
    line = next(line for line in listing.splitlines() if line.endswith(' squashfs-root/' + name))
    assert ' root/root ' in line, line

def sha(path):
    with path.open('rb') as f: return hashlib.file_digest(f, 'sha256').hexdigest()

for name in ['vmlinuz', 'initrd.img']:
    assert sha(iso / 'live' / name) == sha(B / 'iso/live' / name)
for name in ['isolinux/isolinux.cfg', 'EFI/debian/grub.cfg']:
    menu = (iso / name).read_text()
    assert 'autotest_never_use_this_option' not in menu
    assert 'QwenTails in RAM (release boot USB)' in menu
    assert 'toram qwentails.ram' in menu
    assert 'QwenTails 7.18 with Qwen' in menu
    assert 'QwenTails 7.18 without Qwen (lower RAM)' in menu
    assert 'qwentails.no-qwen quiet' in menu
    assert ('default live' if name.startswith('isolinux') else 'set default=0') in menu
watchdog = 'lib/systemd/system/tails-shutdown-on-media-removal.service'
assert subprocess.check_output(['unsquashfs', '-cat', str(squash), watchdog]) == (B / 'root' / watchdog).read_bytes()
process = subprocess.Popen(['unsquashfs', '-cat', str(squash), 'opt/qwentails/models/qwen3-0.6b-q8.asmbin'], stdout=subprocess.PIPE)
digest = hashlib.file_digest(process.stdout, 'sha256').hexdigest()
assert process.wait() == 0
assert digest == '14dc92c18dfd4182be6627558f716b9e7c5ebf9bc657b0ff700304e5a6502796'
toolchains = json.loads((B / 'project/validation/toolchains.json').read_text())
for name, expected in toolchains.items():
    process = subprocess.Popen(['unsquashfs', '-cat', str(squash), 'opt/qwentails/' + name], stdout=subprocess.PIPE)
    actual = hashlib.file_digest(process.stdout, 'sha256').hexdigest()
    assert process.wait() == 0 and actual == expected, name
result = {'overlay_files_match': len(checked), 'system_files_owned_by_root': True,
          'base_kernel_and_initrd_unchanged': True, 'no_baked_onion_private_keys': True,
          'tails_tor_configuration_unchanged': True,
          'no_baked_ssh_or_codex_credentials': True,
          'toolchain_binary_hashes_match': True,
          'upstream_update_checks_disabled': True,
          'screen_preinstalled_without_saved_sessions': True,
          'ram_boot_option_and_stock_removal_guard': True,
          'blackout_installed_and_off_at_boot': True,
          'model_sha256': digest, 'passed': True}
(B / 'validation/payload.json').write_text(json.dumps(result, indent=2) + '\n')
print(json.dumps(result))
