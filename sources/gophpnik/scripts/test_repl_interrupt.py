#!/usr/bin/env python3
"""Check foreground SIGINT recovery using a real terminal and live workers."""
import json
from pathlib import Path
import tempfile
from test_gman_repl import Shell

with tempfile.TemporaryDirectory(prefix='php53-interrupt-pty-') as directory:
    shell = Shell(directory)
    try:
        shell.send('$n=41; function answer(){return $n+1;}\r')
        shell.send('$c=go_channel(); $task=go_spawn(function($c){return go_channel_receive($c)["value"];},$c);\r')
        for command in ['function busy(){while(true){}} busy();', 'go_await($task);', 'go_channel_receive($c);']:
            shell.send(command+'\r')
            start = len(shell.output)
            shell.send('\x03')
            shell.expect('canceled', start)
            shell.expect('php > ', start)
            assert shell.process.poll() is None
            start = len(shell.output)
            shell.send('echo "ALIVE=", answer();\r')
            shell.expect('ALIVE=42', start)
        start = len(shell.output)
        shell.send('go_channel_send($c,99,1000); echo "TASK=",go_await($task);\r')
        shell.expect('TASK=99', start)
        shell.send('if(true){\r$n=0;\r')
        start = len(shell.output)
        shell.send('\x03')
        shell.expect('^C', start)
        shell.expect('php > ', start)
        start = len(shell.output)
        shell.send('echo "KEPT=",answer();\r')
        shell.expect('KEPT=42', start)
        for _ in range(2):
            start = len(shell.output)
            shell.send('\x03')
            shell.expect('php > ', start)
            assert shell.process.poll() is None
        shell.close()
    finally:
        shell.cleanup()
print(json.dumps({'foreground_interrupt': True, 'repeat_interrupt': True,
                  'state_preserved': True, 'background_worker_survives': True,
                  'multiline_discarded': True, 'terminal_restored': True}, indent=2))
