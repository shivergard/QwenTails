#!/usr/bin/env python3
"""Exercise BoltDB browsing, text/hex editing and shortcuts in a real terminal."""
import json
from pathlib import Path
import tempfile

from test_gman_repl import Shell


with tempfile.TemporaryDirectory(prefix='php53-boltview-pty-') as directory:
    database = str(Path(directory) / 'functions.db')
    shell = Shell(directory, database)
    try:
        shell.resize(120, 30)
        shell.send('function saved(){return 1;} storeFunction("saved");\r')
        shell.send('$db=bolt_open("other.db"); bolt_put($db,"items","bin",chr(0).chr(255)); bolt_put($db,"items","text","old"); bolt_close($db);\r')
        start = len(shell.output)
        shell.send('function say(){"%s", "BARE=OK";} say; echo "|SELECT=", ["a","b","c"] select 1;\r')
        shell.expect('BARE=OK|SELECT=b', start)
        start = len(shell.output)
        shell.send('boltDbView;\r')
        shell.expect('BoltDB viewer', start)
        shell.expect('gophpnik.functions.v1', start)
        shell.send('\r')
        shell.send('\r')
        shell.expect('Bytecode record: raw JSON bytes', start)
        shell.send('\x1bOS')  # F4: inspect the stored record as JSON text.
        shell.expect('TEXT', start)
        shell.send('\x1b')
        shell.send('\x0c')  # Ctrl+L: load another database.
        shell.send('\x15')  # Ctrl+U: clear existing path.
        shell.paste('other.db')
        shell.send('\r')
        shell.expect('Loaded', start)
        shell.send('\r')
        shell.send('\r')
        shell.send('41')
        shell.send('\t')
        shell.send('B')
        start = len(shell.output)
        shell.send('\x0f')
        shell.expect('Saved to BoltDB', start)
        shell.resize(40, 12)
        shell.resize(120, 30)
        shell.send('\x1b')
        shell.send('\x1b[B')
        shell.send('\r')
        shell.send('\x1b[1;5H')
        shell.send('\x0b')
        shell.paste('changed')
        start = len(shell.output)
        shell.send('\x0f')
        shell.expect('Saved to BoltDB', start)
        shell.send('\x11')
        shell.drain(0.8)
        start = len(shell.output)
        shell.send('$db=bolt_open("other.db");$v=bolt_get($db,"items","bin");"CHECK=%d,%d|%s",ord(substr($v,0,1)),ord(substr($v,1,1)),bolt_get($db,"items","text");bolt_close($db);\r')
        shell.expect('CHECK=65,66|changed', start)
        shell.close()
    finally:
        shell.cleanup()
    shell = Shell(directory, database)
    try:
        shell.send('boltDbView("other.db");\r')
        shell.expect('BoltDB viewer')
        shell.send('\x03')
        assert shell.process.poll() is None, 'Ctrl+C exited the REPL'
        shell.send('\x11')
        shell.expect('php > ', len(shell.output) - 100)
        shell.close()
    finally:
        shell.cleanup()

print(json.dumps({
    'database_viewer_pty': True, 'default_database': True, 'custom_path': True,
    'bucket_and_item_navigation': True, 'bytecode_hex': True, 'text_edit': True,
    'hex_ascii_edit': True, 'persisted_values': True, 'resize': True,
    'syntax_shortcuts': True, 'terminal_restored': True,
}, indent=2))
