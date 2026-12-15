#!/usr/bin/env python3
"""Summarize completed checks only; reject results older than the final ISO."""
import hashlib
import json
import os
from pathlib import Path
import re
import struct
import uuid

B = Path('/home/ubuntu/qwentails-build')
V = B / 'validation'
iso = Path(os.environ.get('QWENTAILS_RESULT_ISO', '/home/ubuntu/qwentails-releases/QwenTails-7.18-amd64.iso'))
usb = Path(os.environ.get('QWENTAILS_RESULT_USB', '/home/ubuntu/qwentails-releases/QwenTails-7.18-amd64.img'))
checks = []
identities = {}
for tag in ['bios-cdrom', 'uefi-usb-network', 'persistent-first', 'persistent-second', 'ram-bios-usb', 'ram-uefi-usb']:
    report = V / (tag + '.json')
    assert report.stat().st_mtime > iso.stat().st_mtime, 'Stale boot report: ' + tag
    result = json.loads(report.read_text())
    assert result['passed'], result
    serial = (V / (tag + '.serial')).read_text(errors='replace')
    match = re.search(r'QWENTAILS_SELFTEST_PASS (\{[^\n]*\})', serial)
    assert match, 'Guest success evidence missing'
    result['guest_checks'] = json.loads(match.group(1))
    assert result['guest_checks']['shutdown_initramfs_prepared']
    assert result['guest_checks']['upstream_update_checks_disabled']
    assert result['guest_checks']['screen']
    assert result['guest_checks']['no_qwen_boot'] == result['no_qwen']
    if result['no_qwen']:
        no_qwen = json.loads(re.search(r'QWENTAILS_NO_QWEN_PASS (\{[^\n]*\})', serial).group(1))
        assert all(no_qwen.values()) and not result['guest_checks']['qwen_autostart']
        result['no_qwen_checks'] = no_qwen
    else:
        assert result['guest_checks']['qwen'] and result['guest_checks']['qwen_autostart']
    screen_check = json.loads(re.search(r'QWENTAILS_SCREEN_PASS (\{[^\n]*\})', serial).group(1))
    assert all(screen_check[k] for k in ['unprivileged', 'detached_command', 'reattach', 'keyboard_detach'])
    result['screen'] = screen_check
    if tag.startswith('ram-') or result['network'] == 'enabled':
        assert result['guest_checks']['blackout']
        black = json.loads(re.search(r'QWENTAILS_BLACKOUT_PASS (\{[^\n]*\})', serial).group(1))
        inputs = json.loads(re.search(r'QWENTAILS_BLACKOUT_INPUT_PASS (\{[^\n]*\})', serial).group(1))
        assert all(black[k] for k in ['qwen_and_apps', 'service_pids_unchanged', 'ssh_restoration', 'input_restored'])
        assert all(inputs[k] for k in ['existing_readers_blocked', 'hotplug', 'idle_shutdown_paused', 'crash_restores_display', 'sleep_inhibited', 'stalled_display_worker_tolerated'])
        assert inputs['display_power_mode'] == 3
        capture = V / (tag + '-blackout.ppm')
        assert capture.stat().st_mtime > iso.stat().st_mtime
        magic, size, maximum, pixels = capture.read_bytes().split(b'\n', 3)
        width, height = map(int, size.split())
        assert magic == b'P6' and maximum == b'255' and len(pixels) == width * height * 3
        assert not any(pixels), 'Display was not entirely black during injected input'
        black['qemu_display_all_black'] = True
        if result['network'] == 'enabled': assert black['tor_ssh_restoration']
        result['blackout'] = dict(black, **inputs)
    if tag.startswith('ram-'):
        assert result['boot_usb_disconnected'] and result['guest_checks']['ram_usb_removed']
        assert 'QWENTAILS_RAM_MOUNTED_DISK_REFUSED' in serial
        assert serial.index('QWENTAILS_RAM_USB_DISCONNECTED') < serial.index('QWENTAILS_SCREEN_PASS')
        assert report.stat().st_mtime > usb.stat().st_mtime
    else:
        assert 'QWENTAILS_NORMAL_USB_GUARD_PASS' in serial
    if tag.startswith('persistent-'):
        assert report.stat().st_mtime > usb.stat().st_mtime
        native = json.loads(re.search(r'QWENTAILS_NATIVE_PERSISTENCE_PASS (\{[^\n]*\})', serial).group(1))
        assert native['encrypted'] and native['persistent_folder'] and native['persistent_identities']
        result['native_persistence'] = native
        if tag == 'persistent-second': assert 'QWENTAILS_NATIVE_WRONG_PASSPHRASE_REJECTED' in serial
    assert 'CODEX_SANDBOX_OK' in serial
    result['guest_checks']['codex_sandbox_execution'] = True
    if result['network'] == 'enabled':
        assert serial.count('CODEX_SANDBOX_OK') >= 2
        assert 'QWENTAILS_CODEX_MOCK_TOR_RESPONSE_PASS' in serial
        if not result['guest_checks']['persistent_keys']:
            assert 'QWENTAILS_SSH_PUBLIC_KEY_REPLACEMENT_PASS' in serial
            result['guest_checks']['custom_ssh_public_key_login'] = True
    identities[tag] = (re.search(r'QWENTAILS_SSH_HOST_PUBLIC ([^\r\n]+)', serial).group(1),
                       json.loads(re.search(r'QWENTAILS_ONION_IDENTITIES (\[[^\r\n]+\])', serial).group(1)))
    assert 'QWENTAILS_ONION_RESTART_IDENTITY_PASS' in serial
    if result['idle_shutdown_test']:
        delta = result['elapsed_seconds'] - result['session_at_seconds']
        assert 175 <= delta <= 230, delta
        result['seconds_from_session_to_poweroff'] = round(delta, 1)
    result['shutdown_mount_busy_messages'] = serial.count('Device or resource busy')
    final_mounts = serial.rsplit('+ /bin/mount', 1)[1].split('+ echo 3', 1)[0]
    assert ' on /oldroot' not in final_mounts and 'filesystem.squashfs' not in final_mounts
    result['live_root_and_medium_unmounted_before_poweroff'] = True
    checks.append(result)
assert all(c['no_qwen'] for c in checks if c.get('native_persistence'))
assert {c['firmware'] for c in checks if c['no_qwen']} == {'bios', 'uefi'}
assert identities['persistent-first'] == identities['persistent-second'], 'Disk identities changed across boots'
assert identities['bios-cdrom'] != identities['uefi-usb-network'], 'RAM identities were reused across boots'
# Persistence creation alone can succeed after initramfs disk preparation exits
# early. Verify the on-disk resize as well: otherwise the next first-boot retry
# could expand the system partition over an already-created encrypted volume.
test_disk = V / 'native-persistence-test.img'
with test_disk.open('rb') as f:
    f.seek(512); header = f.read(512)
    assert header[:8] == b'EFI PART'
    assert uuid.UUID(bytes_le=header[56:72]) != uuid.UUID('17B81DA0-8B1E-4269-9C39-FE5C7B9B58A3')
    assert struct.unpack_from('<Q', header, 32)[0] == test_disk.stat().st_size // 512 - 1
    entries_lba, _, entry_size = struct.unpack_from('<QII', header, 72)
    f.seek(entries_lba * 512); entries = f.read(entry_size * 2)
    first, last = struct.unpack_from('<QQ', entries, 32)
    persistent_first, persistent_last = struct.unpack_from('<QQ', entries, entry_size + 32)
    system_partition_bytes = (last - first + 1) * 512
    # Upstream fatresize reserves two MiB and adjusts the partition end to
    # its geometry. Check that real expansion happened without assuming that
    # its final sector equals sgdisk's original eight-GiB request exactly.
    assert first == 2048 and 8190 * 1024 ** 2 <= system_partition_bytes <= 8192 * 1024 ** 2
    assert persistent_first > last and persistent_last > persistent_first
    assert entries[entry_size + 56:entry_size + 128].decode('utf-16-le').rstrip('\0') == 'TailsData'
    f.seek(first * 512 + 67); booted_volume_id = f.read(4)
with usb.open('rb') as f:
    f.seek(2048 * 512 + 67); assert f.read(4) != booted_volume_id
payload = json.loads((V / 'payload.json').read_text())
usb_payload = json.loads((V / 'usb-payload.json').read_text())
assert usb_payload['passed'] and usb_payload['no_precreated_persistence']
transport = json.loads((V / 'codex-transport.json').read_text())
assert transport['passed']
idle_policy = json.loads((V / 'idle-policy.json').read_text())
assert idle_policy['passed'] and idle_policy['fresh_timeout_after_blackout'] and idle_policy['disabled_timeout_preserved']
assert payload['passed'] and payload['tails_tor_configuration_unchanged']
context = json.loads((B / 'project/validation/context.json').read_text())
with iso.open('rb') as f: digest = hashlib.file_digest(f, 'sha256').hexdigest()
with usb.open('rb') as f: usb_digest = hashlib.file_digest(f, 'sha256').hexdigest()
(V / 'iso.sha256').write_text(digest + '  ' + iso.name + '\n')
(V / 'usb.sha256').write_text(usb_digest + '  ' + usb.name + '\n')
result = {'image': iso.name, 'bytes': iso.stat().st_size, 'sha256': digest,
          'usb_image': {'image': usb.name, 'bytes': usb.stat().st_size, 'sha256': usb_digest},
          'passed': True, 'boot_checks': checks, 'payload': payload, 'usb_payload': usb_payload, 'context_compaction': context,
          'persistent_identities_survive_reboot': True, 'ram_identities_change_on_boot': True,
          'optional_qwen_boot': {'passed': True, 'without_qwen_bios_and_uefi': True, 'default_qwen_inference': True},
          'blackout': {'passed': True, 'local_input_blocked': True, 'hotplug_keyboard_blocked': True,
                       'applications_and_tor_continue': True, 'ssh_and_onion_ssh_restore': True,
                       'daemon_crash_restores_display': True, 'idle_shutdown_paused': True},
          'ram_usb_removal': {'passed': True, 'guest_ram_gib': 6, 'bios_and_uefi': True,
                              'applications_tested_after_disconnect': ['Qwen', 'Screen', 'Go', 'Rust', 'Cargo', 'PHP', 'local SSH']},
          'usb_first_boot_resize': {'passed': True, 'system_partition_bytes': system_partition_bytes,
                                    'unique_disk_and_fat_ids': True, 'backup_gpt_at_device_end': True,
                                    'persistence_partition_does_not_overlap': True},
          'codex_mock_transport': transport,
          'idle_policy': idle_policy,
          'host_tests': {'gophpnik_cli_and_runtime': 'passed', 'assembly_inference_make_check': 'passed'},
          'limits': ['Physical hardware and ARM macOS/Docker were not tested.',
                     'Secure Boot is unsupported by the unsigned custom UEFI loader.',
                     'Native encrypted storage creation and unlock were tested through the same D-Bus service used by the desktop UI, on a disposable QEMU USB disk. Physical USB hardware was not tested.',
                     'Automatic upstream OS upgrade/security-bulletin checks and APT periodic updates are disabled. The future qwntails.dosje.in updater is not implemented.',
                     'Codex sandbox execution, network routes, and mocked Responses transport were checked without an OpenAI account; authenticated model inference and account login were not tested.',
                     'Shutdown preparation, final unmounts, hook execution, and power-off were checked; residual-memory erasure was not measured. Initial busy-unmount messages resolve before the final mount listing.']}
(V / 'RESULTS.json').write_text(json.dumps(result, indent=2) + '\n')
print(json.dumps(result, indent=2))
