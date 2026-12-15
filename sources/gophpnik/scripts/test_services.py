#!/usr/bin/env python3
"""Test packaged help, channels, WebSockets and BoltDB without external runtimes."""
import base64
import hashlib
import json
import os
from pathlib import Path
import socket
import struct
import subprocess
import sys
import tempfile
import time
import urllib.parse
import urllib.request


def main():
    binary = Path(sys.argv[1]).resolve()
    env = dict(os.environ, PATH='')
    checks = []

    def php(source, cwd):
        result = subprocess.run([str(binary), '-r', source], cwd=cwd, env=env,
                                capture_output=True, text=True, timeout=15)
        assert result.returncode == 0, result
        return result.stdout

    with tempfile.TemporaryDirectory(prefix='php53-services-') as directory:
        base = Path(directory)
        topics = php('help();', base)
        for topic in ('php', 'repl', 'compiler', 'go-imports', 'structs', 'shared-tasks',
                      'channels', 'websockets', 'boltdb'):
            assert topic in topics, topics
        assert 'go_channel_receive(' in php('help("channels");', base)
        assert 'bolt_batch(' in php('help("boltdb");', base)
        checks.append('topic list and topic/function documentation')
        value = php('''$c=go_channel();
$t=go_spawn(function($c){go_channel_send($c,array("n"=>42));go_channel_close($c);},$c);
$m=go_channel_receive($c,3000);echo json_encode($m);go_await($t);''', base)
        assert json.loads(value) == {'value': {'n': 42}, 'ok': True, 'closed': False, 'timeout': False}
        checks.append('Go channel rendezvous between PHP goroutines')
        assert php('$d=bolt_open("app.db");bolt_put($d,"users","a",chr(0).chr(255));bolt_close($d);', base) == ''
        assert php('$d=bolt_open("app.db");echo base64_encode(bolt_get($d,"users","a"));', base) == 'AP8='
        checks.append('Bolt raw-byte persistence across CLI processes')
        root = base / 'web'
        root.mkdir()
        (root / 'events.php').write_text('''<?php
$ws=websocket_accept();$queue=go_channel(8,"events");
for($i=0;$i<2;$i++) {
    $message=go_channel_receive($queue,5000);
    if(!$message["ok"]) { websocket_close($ws); return; }
    websocket_send($ws,$message["value"]);
}
websocket_close($ws);
''')
        (root / 'publish.php').write_text('''<?php
$queue=go_channel(8,"events");$db=bolt_open("../app.db");
bolt_put($db,"events","last",$_GET["value"]);
echo go_channel_send($queue,$_GET["value"],3000);
''')
        (root / 'read.php').write_text('''<?php
$db=bolt_open("../app.db");echo bolt_get($db,"events","last");
''')
        with socket.socket() as reserve:
            reserve.bind(('127.0.0.1', 0))
            port = reserve.getsockname()[1]
        url = f'http://127.0.0.1:{port}'

        def get(path):
            with urllib.request.urlopen(url + path, timeout=5) as response:
                return response.read().decode()

        with (base / 'server.log').open('w') as log:
            process = subprocess.Popen([str(binary), 'serve', '-addr', f'127.0.0.1:{port}',
                                        '-t', str(root)], env=env,
                                       stdout=subprocess.DEVNULL, stderr=log)
            try:
                deadline = time.monotonic() + 5
                while True:
                    assert process.poll() is None, 'server stopped'
                    try:
                        get('/read.php')
                        break
                    except OSError:
                        assert time.monotonic() < deadline, 'server startup timeout'
                        time.sleep(.02)
                with socket.create_connection(('127.0.0.1', port), timeout=5) as sock:
                    key = base64.b64encode(os.urandom(16)).decode()
                    sock.sendall((f'GET /events.php HTTP/1.1\r\nHost: 127.0.0.1:{port}\r\n'
                                  f'Upgrade: websocket\r\nConnection: Upgrade\r\n'
                                  f'Sec-WebSocket-Key: {key}\r\nSec-WebSocket-Version: 13\r\n\r\n').encode())
                    with sock.makefile('rb') as stream:
                        assert stream.readline().startswith(b'HTTP/1.1 101'), 'upgrade failed'
                        headers = {}
                        while True:
                            line = stream.readline()
                            if line == b'\r\n':
                                break
                            assert line, 'connection closed during handshake'
                            name, value = line.decode().split(':', 1)
                            headers[name.lower()] = value.strip()
                        expected = base64.b64encode(hashlib.sha1((key + '258EAFA5-E914-47DA-95CA-C5AB0DC85B11').encode()).digest()).decode()
                        assert headers['sec-websocket-accept'] == expected
                        for message in ('first event', 'second event'):
                            assert get('/publish.php?value=' + urllib.parse.quote(message)) == '1'
                            header = stream.read(2)
                            assert len(header) == 2 and header[0] == 0x81 and not header[1] & 0x80, header
                            length = header[1]
                            if length == 126:
                                length = struct.unpack('!H', stream.read(2))[0]
                            elif length == 127:
                                length = struct.unpack('!Q', stream.read(8))[0]
                            assert stream.read(length).decode() == message
                        assert get('/read.php') == 'second event'
                checks.append('HTTP producer to named channel to live WebSocket consumer')
                checks.append('Bolt handle shared between HTTP requests')
            finally:
                process.terminate()
                try:
                    process.wait(timeout=5)
                except subprocess.TimeoutExpired:
                    process.kill()
                    process.wait()
                    raise AssertionError('server shutdown timeout')
        assert php('$d=bolt_open("app.db");echo bolt_get($d,"events","last");', base) == 'second event'
        checks.append('server shutdown releases Bolt file and retains committed data')
    print(json.dumps({'result': 'passed', 'binary': str(binary), 'empty_PATH': True,
                      'checks': checks}, indent=2))


if __name__ == '__main__':
    main()
