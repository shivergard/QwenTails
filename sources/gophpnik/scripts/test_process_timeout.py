#!/usr/bin/env python3
"""Exercise persisted inactivity policy and key activity in real terminals."""
import json
from pathlib import Path
import subprocess
import tempfile
import termios
import time
from test_gman_repl import Shell, BINARY


def expired(shell):
    assert shell.process.wait(timeout=5) == 124
    shell.drain()
    assert termios.tcgetattr(shell.slave) == shell.original, 'terminal mode not restored'


def configure(database, kind, ms):
    import os
    subprocess.run([str(BINARY), '-r', f'timeoutProcess("{kind}",{ms});'],
                   env=dict(os.environ, GOPHPNIK_FUNCTION_DB=str(database)),
                   capture_output=True, check=True, timeout=5)


with tempfile.TemporaryDirectory(prefix='php53-process-timeout-') as directory:
    database = Path(directory) / 'functions.db'
    shell = Shell(directory, str(database))
    try:
        shell.send('timeoutProcess("exit",700);\r')
        # Typing without Enter must reset inactivity. Total exceeds 700 ms.
        for _ in range(5):
            shell.send(' ')
            time.sleep(.15)
            assert shell.process.poll() is None
        expired(shell)
    finally:
        shell.cleanup()
    shell = Shell(directory, str(database))
    try:
        expired(shell)  # restored at process startup, without another call
    finally:
        shell.cleanup()
    configure(database, 'off', 0)
    shell = Shell(directory, str(database))
    try:
        shell.drain(.9)
        assert shell.process.poll() is None
        start = len(shell.output)
        shell.send('timeoutProcess("sound",150);\r')
        shell.drain(.5)
        assert shell.output[start:].count(7) >= 2, 'bell did not repeat'
        shell.send('timeoutProcess("exit",0);\r')
        start = len(shell.output)
        shell.drain(.4)
        assert 7 not in shell.output[start:], 'disabled bell repeated'
        shell.close()
    finally:
        shell.cleanup()
    for editor, marker in [('gman();', 'REPL session'), ('boltDbView();', 'BoltDB viewer')]:
        shell = Shell(directory, str(database))
        try:
            shell.send('timeoutProcess("exit",1000);\r')
            shell.send(editor+'\r')
            shell.expect(marker)
            for _ in range(6):
                shell.send('\x1b[B')
                time.sleep(.1)
                assert shell.process.poll() is None
            expired(shell)
        finally:
            shell.cleanup()
        configure(database, 'off', 0)
    shell = Shell(directory, str(database))
    try:
        shell.send('timeoutProcess("exit",250); while(true){}\r')
        expired(shell)
    finally:
        shell.cleanup()
print(json.dumps({'restart': True, 'disabled_by_default': True, 'disable_persists': True,
                  'key_activity': True, 'repeating_bell': True, 'gman': True,
                  'database_viewer': True, 'foreground_cancel': True,
                  'terminal_restored': True}, indent=2))
