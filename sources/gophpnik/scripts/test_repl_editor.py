#!/usr/bin/env python3
"""Verify cursor editing and history across real Unix terminal sessions."""
import fcntl
import json
import os
from pathlib import Path
import pty
import select
import struct
import subprocess
import sys
import tempfile
import termios
import time

ROOT = Path(__file__).resolve().parents[1]
BINARY = Path(sys.argv[1]).resolve() if len(sys.argv) > 1 else ROOT / 'dist/php53'


class Shell:
    def __init__(self, directory):
        self.master, self.slave = pty.openpty()
        fcntl.ioctl(self.slave, termios.TIOCSWINSZ, struct.pack('HHHH', 24, 40, 0, 0))
        self.original = termios.tcgetattr(self.slave)
        self.buffer = b''

        def attach():
            os.setsid()
            fcntl.ioctl(self.slave, termios.TIOCSCTTY, 0)

        self.process = subprocess.Popen(
            [str(BINARY), '-a'], cwd=directory, stdin=self.slave,
            stdout=self.slave, stderr=self.slave, preexec_fn=attach,
            env={'PATH': '', 'PHP53_HISTORY_FILE': str(Path(directory) / 'history.jsonl')})
        self.expect(b'php > ')

    def send(self, text):
        os.write(self.master, text.encode())

    def expect(self, fragment):
        deadline = time.monotonic() + 5
        while fragment not in self.buffer:
            left = deadline - time.monotonic()
            if left <= 0 or not select.select([self.master], [], [], left)[0]:
                raise AssertionError(f'missing {fragment!r}; got {self.buffer!r}')
            self.buffer += os.read(self.master, 65536)
        index = self.buffer.index(fragment) + len(fragment)
        result, self.buffer = self.buffer[:index], self.buffer[index:]
        return result

    def close(self, interrupt=False):
        if interrupt:
            self.send('\x03')
            self.expect(b'^C\r\nphp > ')
            assert self.process.poll() is None
        self.send(':quit\n')
        assert self.process.wait(timeout=5) == 0
        assert termios.tcgetattr(self.slave) == self.original

    def cleanup(self):
        if self.process.poll() is None:
            self.process.kill()
            self.process.wait()
        os.close(self.master)
        os.close(self.slave)


with tempfile.TemporaryDirectory(prefix='php53-editor-') as directory:
    shell = Shell(directory)
    try:
        shell.send("$limbo='é界';\n")
        shell.expect(b'php > ')
        shell.send("echo implode('|',explode('', $limbo));\n")
        shell.expect('\r\né|界\r\nphp > '.encode())
        # Insert in the middle, move right, insert, and backspace at that cursor.
        shell.send("echo 'ac';" + '\x1b[D' * 3 + 'b\x1b[CX\x7f\n')
        shell.expect(b'\r\nabc\r\nphp > ')
        # Recall and execute the last command.
        shell.send('\x1b[A\n')
        shell.expect(b'\r\nabc\r\nphp > ')
        # Up/Down must restore both the draft and its mid-line cursor.
        shell.send("echo 'ac';" + '\x1b[D' * 3 + '\x1b[A\x1b[Bb\n')
        shell.expect(b'\r\nabc\r\nphp > ')
        # Delete at the cursor, followed by Home/End.
        shell.send("echo 'abcZ';" + '\x1b[D' * 3 + '\x1b[3~\x1b[H\x1b[F\n')
        shell.expect(b'\r\nabc\r\nphp > ')
        # A long line is horizontally scrolled; editing at both ends still works.
        shell.send("echo '" + 'x' * 100 + "';" + '\x1b[H' + '\x1b[C' * 6 + 'Y\x1b[F\n')
        shell.expect(b'\r\nY' + b'x' * 100 + b'\r\nphp > ')
        # Save while the cursor is in the middle, then continue editing there.
        shell.send("echo 'ac';" + '\x1b[D' * 3 + '\x0f')
        shell.expect(b'Save PHP as (blank cancels): ')
        shell.send('export.php\n')
        shell.expect(b'php > ')
        shell.send('b\n')
        shell.expect(b'\r\nabc\r\nphp > ')
        exported = (Path(directory) / 'export.php').read_text()
        assert exported.startswith('<?php\n') and exported.endswith("echo 'ac';\n")
        shell.close()
    finally:
        shell.cleanup()
    history_path = Path(directory) / 'history.jsonl'
    history = [json.loads(line) for line in history_path.read_text().splitlines()]
    assert history[-1] == "echo 'abc';"
    assert 'export.php' not in history and ':quit' not in history
    assert history_path.stat().st_mode & 0o777 == 0o600
    # A new process recalls history from the previous process without replaying it.
    shell = Shell(directory)
    try:
        shell.send('\x1b[A\n')
        shell.expect(b'\r\nabc\r\nphp > ')
        shell.send("echo 'persisted before close';\n")
        shell.expect(b'\r\npersisted before close\r\nphp > ')
        assert json.loads(history_path.read_text().splitlines()[-1]) == "echo 'persisted before close';"
        shell.close(interrupt=True)
    finally:
        shell.cleanup()
    shell = Shell(directory)
    try:
        shell.send('\x1b[A\n')
        shell.expect(b'\r\npersisted before close\r\nphp > ')
        shell.close()
    finally:
        shell.cleanup()

print(json.dumps({'binary': str(BINARY), 'real_pty': True, 'result': 'passed',
                  'checks': ['empty-delimiter explode with UTF-8 input',
                             'Left/Right insertion and Backspace/Delete',
                             'Home/End and long-line scrolling',
                             'Up/Down recall and draft cursor restoration',
                             'Ctrl+O preserves cursor and export',
                             'history persists across three processes, quit and Ctrl-C',
                             'history is written before exit with mode 0600',
                             'terminal settings restored']}, indent=2))
