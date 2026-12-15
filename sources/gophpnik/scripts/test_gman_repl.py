#!/usr/bin/env python3
"""Exercise the embedded GMan editor through a real Unix pseudo-terminal."""
import fcntl
import json
import os
from pathlib import Path
import pty
import select
import signal
import struct
import subprocess
import sys
import tempfile
import termios
import time

ROOT = Path(__file__).resolve().parents[1]
BINARY = Path(sys.argv[1]).resolve() if len(sys.argv) > 1 else ROOT / 'dist/php53'


class Shell:
    def __init__(self, directory, function_db="off"):
        self.master, self.slave = pty.openpty()
        fcntl.ioctl(self.slave, termios.TIOCSWINSZ, struct.pack('HHHH', 24, 80, 0, 0))
        self.original = termios.tcgetattr(self.slave)
        self.output = bytearray()

        def attach():
            os.setsid()
            fcntl.ioctl(self.slave, termios.TIOCSCTTY, 0)

        self.process = subprocess.Popen(
            [str(BINARY), 'repl'], cwd=directory, stdin=self.slave,
            stdout=self.slave, stderr=self.slave, preexec_fn=attach,
            env=dict(os.environ, TERM='xterm-256color', GOPHPNIK_FUNCTION_DB=function_db,
                     PHP53_HISTORY_FILE=str(Path(directory) / 'history.jsonl')))
        self.expect('php > ')

    def drain(self, duration=0.15):
        deadline = time.monotonic() + duration
        while time.monotonic() < deadline:
            if not select.select([self.master], [], [], max(0, deadline - time.monotonic()))[0]:
                break
            data = os.read(self.master, 65536)
            if not data:
                break
            self.output.extend(data)
            if b'\x1b]11;?' in data:
                os.write(self.master, b'\x1b]11;rgb:0000/0000/0000\x1b\\')
            if b'\x1b[6n' in data:
                os.write(self.master, b'\x1b[1;1R')

    def send(self, text):
        os.write(self.master, text.encode())
        self.drain()

    def paste(self, text):
        self.send('\x1b[200~' + text + '\x1b[201~')

    def expect(self, text, start=0):
        deadline = time.monotonic() + 15
        while text.encode() not in self.output[start:] and time.monotonic() < deadline:
            self.drain()
        assert text.encode() in self.output[start:], (text, bytes(self.output[-3000:]))

    def resize(self, width, height):
        fcntl.ioctl(self.slave, termios.TIOCSWINSZ, struct.pack('HHHH', height, width, 0, 0))
        os.kill(self.process.pid, signal.SIGWINCH)
        self.drain()

    def close(self, interrupt=False):
        if interrupt:
            self.send('\x03')
            assert self.process.poll() is None, 'Ctrl+C exited the REPL'
        self.send(':quit\r')
        assert self.process.wait(timeout=10) == 0
        assert termios.tcgetattr(self.slave) == self.original, 'terminal mode not restored'

    def cleanup(self):
        if self.process.poll() is None:
            self.process.kill()
            self.process.wait()
        os.close(self.master)
        os.close(self.slave)


def main():
    with tempfile.TemporaryDirectory(prefix='php53-gman-pty-') as directory:
        shell = Shell(directory)
        try:
            shell.send('$n=1; function f(){return $n;}\r')
            start = len(shell.output)
            shell.send('gman();\r')
            shell.expect('REPL session', start)
            shell.send('\x1b[1;5H')  # Ctrl+Home
            for _ in range(3):
                shell.send('\x0b')  # Cut existing source lines.
            shell.paste('$n=42; function f(){return $n*2;}\n')
            start = len(shell.output)
            shell.send('\x0f')
            shell.expect('Environment updated', start)
            shell.send('\x11')
            shell.paste('echo "VALUE=",f();')
            shell.send('\r')
            shell.expect('VALUE=84', start)
            start = len(shell.output)
            shell.paste('$text="é界' + 'x' * 2048 + '"; echo "LONG=",strlen($text);')
            shell.send('\r')
            shell.expect('LONG=2053', start)
            shell.send('\x1b')
            shell.send('n')
            shell.paste('new.php')
            shell.send('\r')
            shell.paste('<?php\n')
            shell.send('\t')
            shell.paste('echo "file";')
            shell.send('\x0f')
            assert Path(directory, 'new.php').read_text() == '<?php\n    echo "file";'
            assert not Path(directory, 'current').exists()
            assert not Path(directory, '.gman-workspace.json').exists()
            shell.resize(48, 18)
            shell.send('\x11')
            shell.paste('gman();')
            shell.send('\r')
            shell.drain(0.8)
            start = len(shell.output)
            shell.send('echo "AFTER=",f();\r')
            shell.expect('AFTER=84', start)
            start = len(shell.output)
            shell.send('gman();\r')
            shell.expect('REPL session', start)
            shell.resize(100, 30)
            shell.send('\x11')
            shell.send('\x11')
            shell.paste('gman();')
            shell.send('\r')
            shell.drain(0.8)
            shell.close()
        finally:
            shell.cleanup()

        # Cancellation stops foreground PHP while keeping GMan and its VM usable.
        shell = Shell(directory)
        try:
            shell.send('gman();\r')
            shell.expect('REPL session')
            shell.send('\x11')
            shell.paste('while(true) {}')
            shell.send('\r')
            start = len(shell.output)
            shell.send('\x03')
            shell.expect('canceled', start)
            assert shell.process.poll() is None
            start = len(shell.output)
            shell.paste('echo 6*7;')
            shell.send('\r')
            shell.expect('42', start)
            shell.close()
        finally:
            shell.cleanup()

        # Editing a stored function updates the live session and survives restart.
        database = str(Path(directory) / 'functions.db')
        shell = Shell(directory, database)
        try:
            shell.send('$seed=7; function edited(){return $seed;} storeFunction("edited");\r')
            shell.send('gman("edited");\r')
            shell.expect('Stored function: edited [BoltDB]')
            shell.send('\x1b[1;5H')
            shell.send('\x0b')
            shell.send('\x0b')
            shell.paste('function edited(){\nreturn $seed*3;\n}\n')
            start = len(shell.output)
            shell.send('\x0f')
            shell.expect('Stored edited in BoltDB and reloaded', start)
            shell.send('\x11')
            shell.paste('echo "EDITED=",edited();')
            shell.send('\r')
            shell.expect('EDITED=21', start)
            shell.paste('gman();')
            shell.send('\r')
            shell.drain(0.8)
            start = len(shell.output)
            shell.send('echo "AFTER_EDIT=",edited();\r')
            shell.expect('AFTER_EDIT=21', start)
            shell.close()
        finally:
            shell.cleanup()
        shell = Shell(directory, database)
        try:
            start = len(shell.output)
            shell.send('$seed=4; echo "RELOADED=",edited();\r')
            shell.expect('RELOADED=12', start)
            shell.close()
        finally:
            shell.cleanup()

    print(json.dumps({
        'gman_pty': True, 'stored_function_edit': True, 'stored_function_restart': True, 'session_apply': True, 'live_commands': True,
        'large_unicode_paste': True, 'ctrl_q_focus': True, 'tab_indentation': True, 'files_in_cwd': True,
        'no_project_registration': True, 'resize': True, 'toggle_reopen': True,
        'environment_survives_close': True, 'cancel_execution': True,
        'terminal_restored': True,
    }, indent=2))


if __name__ == '__main__':
    main()
