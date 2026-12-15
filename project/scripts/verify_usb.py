#!/usr/bin/env python3
"""Check the pristine USB image and its payload against the final mounted ISO."""
import hashlib
import json
import os
from pathlib import Path
import subprocess

B = Path('/home/ubuntu/qwentails-build')
usb = Path(os.environ.get('QWENTAILS_USB_OUTPUT', str(B / 'QwenTails-usb-candidate.img')))
iso = Path(os.environ.get('QWENTAILS_PAYLOAD_ISO', str(B / 'candidate-iso')))
def sha(path):
    with path.open('rb') as f: return hashlib.file_digest(f, 'sha256').hexdigest()
info = subprocess.check_output(['sgdisk', '--print', str(usb)], text=True)
assert '17B81DA0-8B1E-4269-9C39-FE5C7B9B58A3' in info
assert 'TailsData' not in info
loop = subprocess.check_output(['losetup', '--find', '--show', '--read-only', '--partscan', str(usb)], text=True).strip()
mount = B / 'verify-usb'; mount.mkdir(exist_ok=True)
mounted = False
try:
    subprocess.run(['udevadm', 'settle'], check=True)
    parts = json.loads(subprocess.check_output(['lsblk', '--tree', '-J', '-o', 'PATH,TYPE,FSTYPE,PARTLABEL', loop]))['blockdevices'][0]['children']
    assert len(parts) == 1 and parts[0]['fstype'] == 'vfat' and parts[0]['partlabel'] == 'Tails'
    subprocess.run(['mount', '-o', 'ro', loop + 'p1', str(mount)], check=True); mounted = True
    for name in ['vmlinuz', 'initrd.img', 'filesystem.squashfs']:
        assert sha(mount / 'live' / name) == sha(iso / 'live' / name)
    assert not (mount / 'luks-header-backup').exists()
    assert 'sysappend 0x40000' in (mount / 'syslinux/syslinux.cfg').read_text()
    assert 'FSUUID=${rootuuid}' in (mount / 'EFI/debian/grub.cfg').read_text()
    for name in ['syslinux/syslinux.cfg', 'EFI/debian/grub.cfg']:
        menu = (mount / name).read_text()
        assert 'toram qwentails.ram' in menu
        assert 'QwenTails 7.18 with Qwen' in menu
        assert 'QwenTails 7.18 without Qwen (lower RAM)' in menu
        assert 'qwentails.no-qwen quiet' in menu
    assert (mount / 'syslinux/ldlinux.sys').exists()
    assert (mount / 'EFI/BOOT/BOOTX64.EFI').exists()
finally:
    if mounted: subprocess.run(['umount', str(mount)], check=True)
    subprocess.run(['losetup', '--detach', loop], check=True)
result = {'passed': True, 'single_gpt_fat_system_partition': True, 'no_precreated_persistence': True,
          'upstream_first_boot_resize_enabled': True, 'payload_identical_to_iso': True,
          'bios_and_uefi_loaders_present': True}
(B / 'validation/usb-payload.json').write_text(json.dumps(result, indent=2) + '\n')
print(json.dumps(result))
