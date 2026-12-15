#!/usr/bin/env python3
"""Validate the exact CLI's Responses transport using an account-free local fixture.

This confirms protocol handling, not real model inference. Unrelated requests
are blocked at the fixture proxy. No builder credentials enter the environment.
"""
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
from pathlib import Path
import subprocess
import tempfile
import threading

B = Path('/home/ubuntu/qwentails-build')
fixture = (B/'project/overlay/usr/local/share/qwentails/codex-fixture.sse').read_bytes()
requests = []
class Handler(BaseHTTPRequestHandler):
    def log_message(self, *args): pass
    def do_CONNECT(self): self.send_error(503)
    def do_GET(self): self.send_error(503)
    def do_POST(self):
        length = int(self.headers.get('Content-Length', '0'))
        if length > 1024*1024: self.send_error(413); return
        self.rfile.read(length)  # Deliberately never log headers or body.
        requests.append(self.path)
        if self.path != '/v1/responses': self.send_error(404); return
        self.send_response(200)
        self.send_header('Content-Type','text/event-stream')
        self.send_header('Content-Length',str(len(fixture)))
        self.end_headers(); self.wfile.write(fixture)
server = ThreadingHTTPServer(('127.0.0.1',0),Handler)
threading.Thread(target=server.serve_forever,daemon=True).start()
base = 'http://127.0.0.1:' + str(server.server_port)
with tempfile.TemporaryDirectory(prefix='codex-probe-',dir=B/'validation') as temp:
    env = {'PATH':'/usr/bin:/bin','HOME':temp,'CODEX_HOME':temp+'/codex','LANG':'C.UTF-8',
           'QWENTAILS_TRANSPORT_TEST_KEY':'fixture-only-not-an-api-key'}
    Path(env['CODEX_HOME']).mkdir(mode=0o700)
    for key in ('HTTP_PROXY','HTTPS_PROXY','ALL_PROXY','http_proxy','https_proxy','all_proxy'): env[key]=base
    env['NO_PROXY']=env['no_proxy']='127.0.0.1'
    provider = 'model_providers.fixture={name="Fixture",base_url="'+base+'/v1",env_key="QWENTAILS_TRANSPORT_TEST_KEY",wire_api="responses",request_max_retries=0,stream_max_retries=0}'
    args = [str(B/'toolchains/codex/bin/codex'),'exec','--ephemeral','--skip-git-repo-check',
            '-C',temp,'-s','read-only','-m','transport-probe','-c','model_provider="fixture"',
            '-c',provider,'Reply exactly CODEX_TRANSPORT_OK.']
    result = subprocess.run(args,env=env,stdin=subprocess.DEVNULL,stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=60,text=True)
    # The fresh environment contains only the fixed invalid fixture credential.
    (B/'validation/codex-transport.log').write_text(result.stderr)
server.shutdown(); server.server_close()
report = {'codex_version':'0.153.4','fixture':'local mocked Responses API; no real credentials or inference',
          'requests':requests,'exit_code':result.returncode,
          'passed':result.returncode==0 and 'CODEX_TRANSPORT_OK' in result.stdout and '/v1/responses' in requests}
(B/'validation/codex-transport.json').write_text(json.dumps(report,indent=2)+'\n')
print(json.dumps(report))
if not report['passed']: raise SystemExit(1)
