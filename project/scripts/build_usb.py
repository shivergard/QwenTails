#!/usr/bin/env python3
"""Create a fresh GPT/FAT USB image; never operate on a physical device.

Tails' persistence service requires one GPT system partition and free space.
An isohybrid ISO has ISO9660/overlapping partitions and cannot meet that contract.
Use the upstream Syslinux boot code and partition attributes, with a custom
GRUB EFI loader that preloads GPT/FAT support. No persistence keys ship in this file.
"""
import json
import os
from pathlib import Path
import shutil
import stat
import subprocess

B = Path(os.environ.get('QWENTAILS_BUILD', '/home/ubuntu/qwentails-build'))
T = B / 'iso-tree'
OUT = Path(os.environ.get('QWENTAILS_USB_OUTPUT', str(B / 'QwenTails-usb-candidate.img')))
if OUT.exists() or OUT.is_symlink(): raise SystemExit('Output must be a new regular file')
if not OUT.parent.is_dir(): raise SystemExit('Output directory does not exist')
GIB = 1024 ** 3

def run(*args, **kwargs):
    return subprocess.run([str(x) for x in args], check=True, **kwargs)

with OUT.open('xb') as f: f.truncate(4 * GIB + 4 * 1024 ** 2)
assert stat.S_ISREG(OUT.stat().st_mode)
run('sgdisk', '--clear', '--disk-guid=17B81DA0-8B1E-4269-9C39-FE5C7B9B58A3',
    '--new=1:2048:+4G', '--typecode=1:EF00', '--change-name=1:Tails', OUT)
for bit in [0, 2, 60, 62, 63]: run('sgdisk', '--attributes=1:set:' + str(bit), OUT)
# Preserve the GPT protective MBR, including its partition entries.
with OUT.open('r+b') as f:
    f.write((B / 'root/usr/lib/SYSLINUX/gptmbr.bin').read_bytes()[:440])
    f.seek(34 * 512); f.write(os.urandom(512))
loop = subprocess.check_output(['losetup', '--find', '--show', '--partscan', str(OUT)], text=True).strip()
mount = B / 'usb-mount'; mount.mkdir(exist_ok=True)
mounted = False
try:
    partition = loop + 'p1'
    run('udevadm', 'settle')
    # Match the upstream first-boot resizer's two-MiB FAT slack. Its sentinel
    # disk GUID enables backup-GPT relocation, unique UUIDs and expansion to
    # the real USB capacity; the destination must be at least 8 GB.
    run('mkfs.vfat', '-F', '32', '-n', 'Tails', partition, str(4094 * 1024))
    run('mount', partition, mount); mounted = True
    # FAT cannot preserve POSIX permissions or symlinks. The ISO tree is public
    # media content; copy file data only and install boot code separately.
    for source in T.iterdir():
        dest = mount / source.name
        if source.is_dir(): shutil.copytree(source, dest, copy_function=shutil.copyfile)
        else: shutil.copyfile(source, dest)
    (mount / 'isolinux').rename(mount / 'syslinux')
    cfg = mount / 'syslinux/isolinux.cfg'
    bios = cfg.read_text().replace('/isolinux/', '/syslinux/')
    # The upstream first-boot script calls plymouth under `set -e`; disabling
    # its daemon aborts disk preparation before the resize or UUID randomization.
    bios = bios.replace('plymouth.enable=0 ', '')
    bios = bios.replace('boot=live config ', 'boot=live config live-media=removable ')
    bios = '\n'.join(line + ('\n sysappend 0x40000' if line.startswith(' append ') else '') for line in bios.splitlines()) + '\n'
    (mount / 'syslinux/syslinux.cfg').write_text(bios)
    cfg.unlink()
    grub = mount / 'EFI/debian/grub.cfg'
    text = 'probe --set rootuuid --fs-uuid ($root)\n' + grub.read_text()
    text = text.replace('plymouth.enable=0 ', '')
    text = text.replace('boot=live config ', 'boot=live config live-media=removable FSUUID=${rootuuid} ')
    grub.write_text(text)
    # Preload GPT/FAT support for real USB media. The ISO loader searches an
    # ISO9660 filesystem instead; do not rely on its module autoload behavior.
    bootstrap = B / 'usb-bootstrap.cfg'
    bootstrap.write_text('serial --unit=0 --speed=115200\nterminal_input console serial\n'
                         'terminal_output console serial\ninsmod part_gpt\ninsmod fat\n'
                         'search --file --no-floppy --set=root /QWENTAILS\n'
                         'configfile /EFI/debian/grub.cfg\n')
    run('grub-mkstandalone', '-O', 'x86_64-efi', '--locales=', '--fonts=',
        '--modules=part_gpt fat search search_fs_file normal configfile linux serial probe',
        '-o', mount / 'EFI/BOOT/BOOTX64.EFI', 'boot/grub/grub.cfg=' + str(bootstrap))
    run('sync')
    run('umount', mount); mounted = False
    installer = B / 'syslinux-installer'
    shutil.copyfile(T / 'utils/linux/syslinux', installer); installer.chmod(0o755)
    run(installer, '--install', '--directory', 'syslinux', partition)
finally:
    if mounted: run('umount', mount)
    run('losetup', '--detach', loop)
run('sgdisk', '--verify', OUT)
if os.environ.get('SUDO_UID'):
    os.chown(OUT, int(os.environ['SUDO_UID']), int(os.environ['SUDO_GID']))
print(json.dumps({'usb_image': str(OUT), 'bytes': OUT.stat().st_size, 'system_partition_bytes': 4 * GIB,
                  'partition_table': 'gpt', 'persistent_storage_precreated': False}))
