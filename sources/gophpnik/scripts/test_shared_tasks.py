#!/usr/bin/env python3
"""Exercise shared tasks across real HTTP connections and a server restart."""
import concurrent.futures
import json
import os
from pathlib import Path
import socket
import subprocess
import sys
import tempfile
import time
import urllib.request


def main():
    binary = Path(sys.argv[1]).resolve()
    with tempfile.TemporaryDirectory(prefix='php53-shared-') as directory:
        root = Path(directory)
        (root / 'start.php').write_text('''<?php
struct Worker {
    function run($message) {
        echo "before";
        go_publish(array("progress"=>50,"message"=>$message));
        $deadline=microtime(true)+10;
        while(!file_exists("release.txt") && microtime(true)<$deadline) {}
        if(!file_exists("release.txt")) { missing_release(); }
        echo ":after";
        go_publish(array("progress"=>100));
        return "Finished";
    }
}
$worker=new Worker();
echo go_spawn_shared(array($worker,"run"),$_GET["message"]);
''')
        (root / 'read.php').write_text('''<?php
header("Content-Type: application/json");
echo json_encode(go_task_read($_GET["id"]));
''')
        (root / 'fail.php').write_text('''<?php
echo go_spawn_shared(function(){go_publish("before error");missing_function();});
''')
        (root / 'forever.php').write_text('''<?php
echo go_spawn_shared(function(){while(true){}});
''')
        with socket.socket() as sock:
            sock.bind(('127.0.0.1', 0))
            port = sock.getsockname()[1]
        base = f'http://127.0.0.1:{port}'
        env = dict(os.environ, PATH='')

        def request(path):
            with urllib.request.urlopen(base + path, timeout=3) as response:
                return response.read().decode()

        def start(log):
            process = subprocess.Popen(
                [str(binary), 'serve', '-addr', f'127.0.0.1:{port}',
                 '-t', directory, '-max-steps', '0'],
                env=env, stdout=subprocess.DEVNULL, stderr=log)
            try:
                deadline = time.monotonic() + 10
                while time.monotonic() < deadline:
                    assert process.poll() is None, 'server exited during startup'
                    try:
                        assert request('/read.php?id=unknown') == 'false'
                        return process
                    except OSError:
                        time.sleep(.02)
                raise AssertionError('server startup timeout')
            except BaseException:
                stop(process)
                raise

        def stop(process):
            if process.poll() is None:
                process.terminate()
                try:
                    process.wait(timeout=5)
                except subprocess.TimeoutExpired:
                    process.kill()
                    process.wait()
                    raise AssertionError('server failed to shut down')

        def read(task_id):
            return json.loads(request('/read.php?id=' + task_id))

        def wait_for(task_id, status):
            deadline = time.monotonic() + 5
            while time.monotonic() < deadline:
                value = read(task_id)
                assert value, 'task disappeared'
                if value['status'] == status:
                    return value
                assert value['status'] == 'running', value
                time.sleep(.01)
            raise AssertionError(f'task failed to reach {status}: {value}')

        with (root / 'server.log').open('w') as log:
            process = start(log)
            try:
                task_id = request('/start.php?message=from-first-request')
                assert len(task_id) == 48 and int(task_id, 16) >= 0, task_id
                deadline = time.monotonic() + 5
                while True:
                    value = read(task_id)
                    if value['data'] is not None:
                        break
                    assert time.monotonic() < deadline, value
                    time.sleep(.01)
                assert value['status'] == 'running', value
                assert value['data'] == {'progress': 50, 'message': 'from-first-request'}, value
                assert value['output'] == 'before' and value['result'] is None, value
                with concurrent.futures.ThreadPoolExecutor(max_workers=8) as pool:
                    snapshots = list(pool.map(read, [task_id] * 32))
                assert all(item == value for item in snapshots), snapshots
                (root / 'release.txt').write_text('continue')
                final = wait_for(task_id, 'completed')
                assert final['result'] == 'Finished' and final['error'] is None, final
                assert final['data'] == {'progress': 100}, final
                assert final['output'] == 'before:after' and final['stderr'] == '', final
                assert read(task_id) == final, 'reads consumed task contents'
                failed = wait_for(request('/fail.php'), 'failed')
                assert failed['data'] == 'before error' and 'missing_function' in failed['error'], failed
                request('/forever.php')
            finally:
                stop(process)
            process = start(log)
            try:
                assert read(task_id) is False, 'task survived server restart'
            finally:
                stop(process)
    print(json.dumps({'result': 'passed', 'binary': str(binary), 'empty_PATH': True,
                      'checks': ['request-independent worker lifetime',
                                 'struct method callback and request argument snapshot',
                                 '32 concurrent reads of published progress and live output',
                                 'completion and repeatable result/output reads',
                                 'worker error reporting', 'shutdown with an active worker',
                                 'registry disappears on server restart']}, indent=2))


if __name__ == '__main__':
    main()
