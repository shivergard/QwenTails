#!/usr/bin/env python3
"""Boot the released ISO via BIOS/UEFI and retain serial/screen evidence."""
import argparse
import json
import os
from pathlib import Path
import shutil
import socket
import subprocess
import time

p = argparse.ArgumentParser()
p.add_argument('--firmware', choices=['bios', 'uefi'], default='bios')
p.add_argument('--bus', choices=['cdrom', 'usb'], default='cdrom')
p.add_argument('--seconds', type=int, default=540)
p.add_argument('--network', action='store_true')
p.add_argument('--no-qwen', action='store_true', help='Verify boot without Qwen autostart or inference')
p.add_argument('--ram', action='store_true', help='Boot RAM diagnostics and disconnect the boot USB before application checks')
p.add_argument('--disk', help='Optional writable ext4 QWENTAILS_DATA test image')
p.add_argument('--tag', help='Distinct validation artifact name')
p.add_argument('--native-persistence', choices=['create', 'unlock'], help='Only a disposable writable 16-GiB USB image')
a = p.parse_args()
if a.no_qwen: assert not a.ram and not a.network
if a.ram: assert a.bus == 'usb' and not a.native_persistence and not a.network
B = Path('/home/ubuntu/qwentails-build')
out = B / 'validation'; out.mkdir(exist_ok=True)
tag = a.firmware + '-' + a.bus
if a.network: tag += '-network'
if a.tag: tag = a.tag
sock = out / (tag + '.qmp'); sock.unlink(missing_ok=True)
serial = out / (tag + '.serial')
prefix = Path('/home/ubuntu/fable-os-build-tools/qwen-test')
firm = Path('/home/ubuntu/qwentempleos-tui-build/firmware')
drop = "import os,pwd,grp,sys;u=pwd.getpwnam('ubuntu');os.setgroups([u.pw_gid,grp.getgrnam('kvm').gr_gid]);os.setgid(u.pw_gid);os.setuid(u.pw_uid);os.environ['LD_LIBRARY_PATH']=sys.argv[1];os.execvpe(sys.argv[2],sys.argv[2:],os.environ)"
iso = os.environ.get('QWENTAILS_TEST_ISO', '/home/ubuntu/qwentails-releases/QwenTails-7.18-amd64.iso')
cmd = ['sudo', '-n', 'python3', '-c', drop, str(prefix / 'lib'), str(prefix / 'bin/qemu-system-x86_64'),
       '-machine', 'pc', '-accel', 'kvm', '-cpu', 'host', '-m', '6G' if a.ram else '4G', '-smp', '2',
       '-L', str(firm), '-display', 'none', '-vga', 'std',
       '-serial', 'file:' + str(serial), '-monitor', 'none',
       '-qmp', 'unix:' + str(sock) + ',server=on,wait=off', '-no-reboot', '-device', 'qemu-xhci,id=xhci']
if a.network: cmd += ['-netdev', 'user,id=net0', '-device', 'e1000,netdev=net0,romfile=']
else: cmd += ['-nic', 'none']
if a.native_persistence:
    assert a.bus == 'usb' and Path(iso).stat().st_size == 16 * 1024 ** 3
    cmd += ['-fw_cfg', 'name=opt/qwentails/persistence-test,string=' + a.native_persistence]
if a.disk:
    cmd += ['-drive', 'file=' + a.disk + ',format=raw,if=none,id=state',
            '-device', 'usb-storage,bus=xhci.0,drive=state,removable=on']
if a.firmware == 'bios': cmd += ['-bios', str(firm / 'bios-256k.bin')]
else:
    nvram = out / (tag + '.vars.fd'); shutil.copyfile(prefix / 'firmware/OVMF_VARS_4M.fd', nvram)
    cmd += ['-drive', 'if=pflash,format=raw,readonly=on,file=' + str(prefix / 'firmware/OVMF_CODE_4M.fd'),
            '-drive', 'if=pflash,format=raw,file=' + str(nvram)]
if a.bus == 'cdrom': cmd += ['-cdrom', iso, '-boot', 'd']
else: cmd += ['-drive', 'file=' + iso + ',format=raw,if=none,id=stick' + ('' if a.native_persistence or (a.ram and Path(iso).stat().st_size == 16 * 1024 ** 3) else ',readonly=on'),
              '-device', 'usb-storage,id=bootstick,bus=xhci.0,drive=stick,removable=on,bootindex=1' + (',serial=QWENTAILS_TEST_ONLY' if a.native_persistence else ',serial=QWENTAILS_RAM_TEST' if a.ram else '')]
log = (out / (tag + '.qemu.log')).open('w')
vm = subprocess.Popen(cmd, stdout=log, stderr=log)
started = time.monotonic()
result = {'firmware': a.firmware, 'bus': a.bus, 'passed': False, 'network': 'enabled' if a.network else 'disabled', 'idle_shutdown_test': not (a.network or a.ram), 'ram_usb_test': a.ram, 'no_qwen': a.no_qwen}
q = None
try:
    while not sock.exists():
        if vm.poll() is not None: raise RuntimeError('QEMU stopped')
        time.sleep(.1)
    q = socket.socket(socket.AF_UNIX); q.settimeout(15); q.connect(str(sock))
    stream = q.makefile('rwb', buffering=0); stream.readline()
    def call(name, args=None):
        stream.write((json.dumps({'execute': name, 'arguments': args or {}}) + '\n').encode())
        while True:
            line = stream.readline()
            if not line: raise EOFError('QMP closed')
            message = json.loads(line)
            if 'error' in message: raise RuntimeError(message)
            if 'return' in message: return message['return']
    call('qmp_capabilities')
    def keys(*names):
        call('send-key', {'keys': [{'type': 'qcode', 'data': n} for n in names], 'hold-time': 50})
    menu = False; removed = False; last_capture = 0; last_login = 0; session_time = None
    blackout_injected = False
    while time.monotonic() - started < a.seconds:
        elapsed = time.monotonic() - started
        data = serial.read_text(errors='replace') if serial.exists() else ''
        if not menu and 'QwenTails' in data:
            time.sleep(.2); keys('down'); time.sleep(.2)
            if a.network: keys('down'); time.sleep(.2)
            if a.ram:
                for _ in range(3): keys('down'); time.sleep(.2)
            if a.no_qwen:
                for _ in range(5): keys('down'); time.sleep(.2)
            keys('ret'); menu = True
            print('DIAGNOSTICS_SELECTED', elapsed, flush=True)
        if a.ram and not removed and 'QWENTAILS_RAM_USB_RELEASE_READY' in data:
            call('device_del', {'id': 'bootstick'})
            removed = True
            print('BOOT_USB_DISCONNECTED', elapsed, flush=True)
        if not blackout_injected and 'QWENTAILS_BLACKOUT_READY' in data:
            call('device_add', {'driver': 'usb-kbd', 'id': 'blackoutkbd', 'bus': 'xhci.0'})
            time.sleep(2)
            keys('a'); keys('ret'); keys('ctrl', 'alt', 'f3')
            time.sleep(2)
            call('screendump', {'filename': str(out / (tag + '-blackout.ppm'))})
            blackout_injected = True
            print('BLACKOUT_INPUT_INJECTED', elapsed, flush=True)
        if elapsed > last_capture + 15 and vm.poll() is None:
            try:
                call('screendump', {'filename': str(out / (tag + '-progress.ppm'))})
            except (BrokenPipeError, ConnectionResetError, EOFError):
                # Shutdown can close QMP between poll() and screendump. Only
                # accept that race if QEMU actually exits; verify the guest's
                # final selftest/poweroff evidence below as usual.
                vm.wait(timeout=5)
            last_capture = elapsed
        if 'QWENTAILS_SESSION_STARTED' in data and session_time is None:
            session_time = elapsed
            shutil.copyfile(out / (tag + '-progress.ppm'), out / (tag + '-terminal.ppm'))
        if session_time is None and elapsed > 70 and elapsed > last_login + 20:
            keys('alt', 's'); last_login = elapsed
            if a.native_persistence == 'unlock':
                # The greeter asks for confirmation when storage is still
                # locked. Start without it so the diagnostic can test a wrong
                # passphrase and then Unlock/Activate through the real API.
                time.sleep(.5); keys('tab'); time.sleep(.2); keys('ret')
        if vm.poll() is not None:
            data = serial.read_text(errors='replace')
            result.update(exit_code=vm.returncode, elapsed_seconds=round(elapsed, 1),
                          selftest_passed='QWENTAILS_SELFTEST_PASS' in data,
                          session_at_seconds=session_time,
                          powered_off='Power down' in data or 'reboot: Power down' in data)
            result['passed'] = result['selftest_passed'] and result['powered_off'] and vm.returncode == 0
            if a.ram:
                result['boot_usb_disconnected'] = removed and 'QWENTAILS_RAM_USB_DISCONNECTED' in data
                result['passed'] = result['passed'] and result['boot_usb_disconnected']
            break
        time.sleep(1)
    else: raise TimeoutError('Guest did not finish tests and power off')
finally:
    if vm.poll() is None:
        try: call('quit')
        except Exception: vm.terminate()
    vm.wait(timeout=30)
    (out / (tag + '.json')).write_text(json.dumps(result, indent=2) + '\n')
    print(json.dumps(result), flush=True)
# A guest can power off cleanly after reporting a failed selftest. Propagate
# that failure to release scripts instead of relying on QEMU's exit status.
if not result['passed']: raise SystemExit(1)
