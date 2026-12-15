#!/usr/bin/env python3
"""Exercise REPL export using a real Unix PTY; optionally pass a CLI binary."""
import errno
import fcntl
import json
import os
from pathlib import Path
import pty
import select
import subprocess
import sys
import tempfile
import termios
import time

ROOT = Path(__file__).resolve().parents[1]
BINARY = Path(sys.argv[1]).resolve() if len(sys.argv) > 1 else ROOT / 'dist/php53'


def run_session(directory, ending):
    master, slave = pty.openpty()
    original = termios.tcgetattr(slave)
    def attach_terminal():
        os.setsid()
        fcntl.ioctl(slave, termios.TIOCSCTTY, 0)

    process = subprocess.Popen([str(BINARY), '-a'], stdin=slave, stdout=slave,
                               stderr=slave, cwd=directory, env={'PATH': '', 'PHP53_HISTORY_FILE': str(Path(directory) / 'history.jsonl')},
                               preexec_fn=attach_terminal)
    buffer = b''

    def expect(fragment):
        nonlocal buffer
        deadline = time.monotonic() + 5
        while fragment not in buffer:
            remaining = deadline - time.monotonic()
            if remaining <= 0 or not select.select([master], [], [], remaining)[0]:
                raise AssertionError(f'missing {fragment!r}; received {buffer!r}')
            try:
                data = os.read(master, 65536)
            except OSError as error:
                if error.errno != errno.EIO:
                    raise
                data = b''
            if not data:
                raise AssertionError(f'PTY ended; expected {fragment!r}; got {buffer!r}')
            buffer += data
        index = buffer.index(fragment) + len(fragment)
        result, buffer = buffer[:index], buffer[index:]
        return result

    def send(value):
        os.write(master, value)

    try:
        expect(b'php > ')
        send(b'$n=41;\n')
        expect(b'php > ')
        send(b'function answer($x){\nreturn $x+1;\n}\n')
        expect(b'php > ')
        # No Enter follows Ctrl+O: this catches canonical-mode/VDISCARD bugs.
        send(b'\x0f')
        expect(b'Save PHP as (blank cancels): ')
        send(b'session with spaces\n')
        expect(b'php > ')
        path = Path(directory) / 'session with spaces.php'
        expected = '<?php\n$n=41;\nfunction answer($x){\nreturn $x+1;\n}\n'
        assert path.read_text() == expected, path.read_text()
        # A save neither executes nor discards the currently edited line.
        send(b'echo answer($n)X\x0f')
        expect(b'Save PHP as (blank cancels): ')
        send(b'partial.php\n')
        expect(b'php > echo answer($n)X')
        assert (Path(directory) / 'partial.php').read_text() == expected + 'echo answer($n)X\n'
        send(b'\x7f;\n')
        expect(b'\r\n42\r\nphp > ')
        send(b'\x0f')
        expect(b'Save PHP as (blank cancels): ')
        send(b'\n')
        assert b'Save cancelled.' in expect(b'php > ')
        send(b':save session with spaces.php\n')
        assert b'file exists' in expect(b'php > ')
        assert path.read_text() == expected
        send(b':save complete.php\n')
        expect(b'php > ')
        assert (Path(directory) / 'complete.php').read_text() == expected + 'echo answer($n);\n'
        result = subprocess.run([str(BINARY), 'run', 'complete.php'], cwd=directory,
                                env={'PATH': '', 'PHP53_HISTORY_FILE': str(Path(directory) / 'history.jsonl')}, capture_output=True, check=True)
        assert result.stdout == b'42', result
        if ending == 'quit':
            send(b':quit\n')
        elif ending == 'eof':
            send(b'\x04')
        else:
            send(b'\x0f')
            expect(b'Save PHP as (blank cancels): ')
            send(b'\x03')
            expect(b'Save cancelled.')
            expect(b'php > ')
            assert process.poll() is None
            send(b':quit\n')
        assert process.wait(timeout=5) == 0
        assert termios.tcgetattr(slave) == original, 'terminal settings were not restored'
    finally:
        if process.poll() is None:
            process.kill()
            process.wait()
        os.close(master)
        os.close(slave)


for ending in ('quit', 'eof', 'interrupt'):
    with tempfile.TemporaryDirectory(prefix='php53-repl-export-') as directory:
        run_session(directory, ending)
print(json.dumps({'binary': str(BINARY), 'real_pty': True,
                  'checks': ['Ctrl+O without Enter', 'multiline PHP export',
                             'partial line preservation and editing', 'blank cancels',
                             'existing file preserved', 'export executes with empty PATH',
                             'terminal restored on quit, EOF, and Ctrl-C during save'],
                  'result': 'passed'}, indent=2))
