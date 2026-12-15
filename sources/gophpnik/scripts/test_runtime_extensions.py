#!/usr/bin/env python3
"""Exercise goroutines and introspection through a built CLI (or a wasm runner)."""
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import concurrent.futures
import select
import signal
import urllib.request

ROOT = Path(__file__).resolve().parents[1]
COMMAND = sys.argv[1:] or [str(ROOT / 'dist' / 'php53')]
COMMAND[0] = str(Path(COMMAND[0]).resolve())


def main():
    checks = []
    with tempfile.TemporaryDirectory(prefix='php53-extensions-') as directory:
        env = dict(os.environ, PATH=directory, PHP53_HISTORY_FILE=str(Path(directory) / 'history'))

        def run(args, source=None, expected_status=0):
            result = subprocess.run(COMMAND + args, input=source, text=True,
                                    capture_output=True, env=env, timeout=20)
            assert result.returncode == expected_status, (args, result.returncode, result.stdout, result.stderr)
            return result

        source = '''import "go/strings";
function twice($number){return $number*2;}
$a=go_spawn("twice",21);
$b=go_spawn(function($text){echo "worker:";return strings::ToUpper($text);},"hello");
echo go_await($a),":",go_await($b),":",go_await($b),":";
echo implode(",",get_all_functions("GO_")),":";
$description=help("twice",false);echo strpos($description,'$number')!==false,":";
$description=help($a,false);echo strpos($description,"GoTask")!==false,":";
echo strpos(help("go/strings::ToUpper",false),"func(string) string")!==false;'''
        result = run(['-r', source])
        assert result.stdout == '42:worker:HELLO:HELLO:go_await,go_channel,go_channel_close,go_channel_len,go_channel_receive,go_channel_send,go_publish,go_spawn,go_spawn_shared,go_task_read:1:1:1', result
        checks.append('goroutines, named functions, Go imports, buffered output once, discovery and help with empty PATH')

        result = run(['-a'], '''$task=go_spawn(function($n){return $n*2;},21);
echo go_await($task),":";
help("no_such_function");
echo implode(",",get_all_functions("GO_"));
:reset
echo isset($task);
:quit
''')
        assert result.stdout == '42:go_await,go_channel,go_channel_close,go_channel_len,go_channel_receive,go_channel_send,go_publish,go_spawn,go_spawn_shared,go_task_read', result
        assert 'unknown function or type' in result.stderr, result
        checks.append('REPL tasks survive entries; introspection errors recover; reset clears tasks')

        result = run(['-r', 'help("explode");'])
        assert result.stdout.startswith('explode(string $delimiter, string $string,'), result
        assert 'UTF-8' in result.stdout, result
        checks.append('help prints by default with parameter and behavior descriptions')

        result = run(['-r', 'go_await(go_spawn(function(){missing_function();}));'], expected_status=255)
        assert 'undefined function missing_function' in result.stderr, result
        checks.append('worker runtime failures propagate through await')

        version = run(['version']).stdout.strip()
        if len(COMMAND) == 1 and os.name == 'posix':
            test_server(directory, env)
            checks.append('concurrent HTTP requests with goroutines, request body snapshots and isolated response headers/status')
    print(json.dumps({'command': COMMAND, 'version': version, 'result': 'passed', 'checks': checks}, indent=2))


def test_server(directory, env):
    root = Path(directory)
    (root / 'index.php').write_text('''<?php
header("X-Parent: yes");
$task=go_spawn(function($n){
    header("X-Worker: hidden"); http_response_code(201);
    return array("value"=>$n*2, "input"=>file_get_contents("php://input"),
                 "functions"=>get_all_functions("go_"));
},intval($_GET["n"]));
echo json_encode(go_await($task));''')
    process = subprocess.Popen(COMMAND + ['-S', '127.0.0.1:0', '-t', directory],
                               stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True, env=env)
    try:
        ready, _, _ = select.select([process.stderr], [], [], 10)
        assert ready, 'server did not start'
        line = process.stderr.readline().strip()
        assert 'http://' in line, line
        base = 'http://' + line.split('http://', 1)[1]

        def request(number):
            body = 'request-' + str(number)
            req = urllib.request.Request(base + '/?n=' + str(number), data=body.encode(),
                                         headers={'Content-Type': 'text/plain'})
            with urllib.request.urlopen(req, timeout=5) as response:
                assert response.status == 200
                assert response.headers['X-Parent'] == 'yes'
                assert response.headers['X-Worker'] is None
                assert json.load(response) == {'value': number * 2, 'input': body,
                                               'functions': ['go_await', 'go_channel', 'go_channel_close', 'go_channel_len', 'go_channel_receive', 'go_channel_send', 'go_publish', 'go_spawn', 'go_spawn_shared', 'go_task_read']}

        with concurrent.futures.ThreadPoolExecutor(max_workers=4) as pool:
            list(pool.map(request, range(12)))
        process.send_signal(signal.SIGINT)
        assert process.wait(timeout=5) == 0
    finally:
        if process.poll() is None:
            process.kill()
            process.wait()
        process.stdout.close()
        process.stderr.close()


if __name__ == '__main__':
    main()
