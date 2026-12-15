#!/usr/bin/env python3
"""Exercise packaged streaming reads with no Go/PHP tools on PATH."""
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile


def main():
    binary = Path(sys.argv[1]).resolve()
    with tempfile.TemporaryDirectory(prefix='gophpnik-stream-') as directory:
        root = Path(directory)
        line = b'x' * 1023 + b'\n'
        with (root / 'large.txt').open('wb') as stream:
            block = line * 1024
            for _ in range(64):
                stream.write(block)
            stream.write(b'final')
        source = '''$f=fopen("large.txt","rb");if($f===false){exit(2);}
$n=0;$bytes=0;while(($line=fgets($f))!==false){$n++;$bytes+=strlen($line);}
echo json_encode(array($n,$bytes,feof($f),fclose($f),fgets($f)));
'''
        script = root / 'read.php'
        script.write_text('<?php\n' + source)
        env = dict(os.environ, PATH='')
        result = subprocess.run([str(binary), 'run', '--max-steps', '0', str(script)],
                                cwd=root, env=env, capture_output=True, text=True, timeout=60)
        assert result.returncode == 0, result
        assert json.loads(result.stdout) == [65537, 67108869, True, True, False], result
        result = subprocess.run([str(binary), '-r', 'echo help("fgets",false);'],
                                env=env, capture_output=True, text=True, timeout=10)
        assert result.returncode == 0 and 'length-1' in result.stdout, result
    print(json.dumps({'result': 'passed', 'binary': str(binary), 'empty_PATH': True,
                      'bytes_read': 67108869, 'lines_read': 65537,
                      'checks': ['stream entire file without accumulating lines',
                                 'final unterminated line', 'EOF and closed handle',
                                 'unlimited CLI instructions', 'builtin help']}, indent=2))


if __name__ == '__main__':
    main()
