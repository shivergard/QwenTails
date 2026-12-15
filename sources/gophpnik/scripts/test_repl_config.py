#!/usr/bin/env python3
"""Verify home configuration and Ctrl+O using a real Unix terminal."""
import errno
import fcntl
import json
import os
from pathlib import Path
import pty
import re
import select
import subprocess
import sys
import tempfile
import termios
import time

binary = Path(sys.argv[1]).resolve()


def session(home, automatic):
    directory = home / ('automatic' if automatic else 'prompted')
    config = {'repl': {'save_directory': '~/' + directory.name,
                       'save_filename': 'session-{timestamp}.php', 'auto_save': automatic}}
    (home / '.gophpnik.json').write_text(json.dumps(config))
    master, slave = pty.openpty()
    original = termios.tcgetattr(slave)

    def attach():
        os.setsid()
        fcntl.ioctl(slave, termios.TIOCSCTTY, 0)

    process = subprocess.Popen([str(binary), 'repl'], stdin=slave, stdout=slave, stderr=slave,
                               cwd=home, env={'PATH': '', 'HOME': str(home),
                               'PHP53_HISTORY_FILE': str(home / 'history.jsonl')}, preexec_fn=attach)
    buffer = b''

    def expect(fragment):
        nonlocal buffer
        deadline = time.monotonic() + 10
        while fragment not in buffer:
            remaining = deadline - time.monotonic()
            assert remaining > 0 and select.select([master], [], [], remaining)[0], (fragment, buffer)
            try:
                data = os.read(master, 65536)
            except OSError as error:
                if error.errno != errno.EIO:
                    raise
                data = b''
            assert data, (fragment, buffer)
            buffer += data
        end = buffer.index(fragment) + len(fragment)
        result, buffer = buffer[:end], buffer[end:]
        return result

    try:
        expect(b'php > ')
        os.write(master, b'$n=7;\n')
        expect(b'php > ')
        os.write(master, b'echo $nX\x0f')
        if not automatic:
            expect(b'Enter=default, :cancel cancels): ')
            os.write(master, b'\n')
        saved = expect(b'php > echo $nX')
        assert b'Saved PHP input to ' in saved, saved
        files = list(directory.glob('*.php'))
        assert len(files) == 1, files
        assert re.fullmatch(r'session-\d{4}-\d\d-\d\d_\d\d-\d\d-\d\d\.\d{9}\.php', files[0].name), files
        assert files[0].read_text() == '<?php\n$n=7;\necho $nX\n'
        assert files[0].stat().st_mode & 0o777 == 0o600
        os.write(master, b'\x7f;\n')
        expect(b'\r\n7\r\nphp > ')
        os.write(master, b'\x0f')
        if not automatic:
            expect(b'Enter=default, :cancel cancels): ')
            os.write(master, b':cancel\n')
            assert b'Save cancelled.' in expect(b'php > ')
            assert len(list(directory.glob('*.php'))) == 1
        else:
            expect(b'php > ')
            files = list(directory.glob('*.php'))
            assert len(files) == 2, files
            assert any(f.read_text() == '<?php\n$n=7;\necho $n;\n' for f in files)
        os.write(master, b':quit\n')
        assert process.wait(timeout=5) == 0
        assert termios.tcgetattr(slave) == original
    finally:
        if process.poll() is None:
            process.kill()
            process.wait()
        os.close(master)
        os.close(slave)


with tempfile.TemporaryDirectory(prefix='gophpnik-config-') as directory:
    for automatic in (False, True):
        session(Path(directory), automatic)
print(json.dumps({'result': 'passed', 'binary': str(binary), 'empty_PATH': True,
                  'checks': ['home config discovery', 'timestamped automatic exports',
                             'Enter accepts configured default', ':cancel cancels',
                             'partial input and cursor preserved', 'unique successive saves',
                             'private file permissions', 'terminal state restored']}, indent=2))
