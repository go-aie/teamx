"""Isolated strict-mode acceptance. Terminate TLS on both proxy legs."""
import hashlib
import http.client
import http.server
import json
import os
from pathlib import Path
import re
import signal
import socket
import ssl
import subprocess
import threading
import time


def connect(out, q, release, env):
    assert q['ca_file'] and q['merge_mode'] == 'lead_review' and q['service_reviewed']
    # Register the personal Space before asking for a scoped device grant.
    with subprocess.Popen([release/'bin/teamx', 'serve', '--config', q['config']], cwd=out, env=env,
                          stdout=subprocess.PIPE, stderr=(out/'register.log').open('wb')) as init:
        json.loads(init.stdout.readline())
        init.send_signal(signal.SIGTERM)
        assert init.wait(60) == 0
    space = json.loads((out/'personal-space-registration.json').read_text())['space']
    assert space['owner_user_id'] == q['operator']
    repo = 'scion|'+q['origin']+'|'+q['repo']
    if q.get('gateway'):
        # The gateway forwards to this private TLS listener. Only the Worker
        # holds the device key and Codex login. Exchange test evidence via SSH.
        assert re.fullmatch(r'https://[a-zA-Z0-9.-]+', q['gateway'])
        pairing = dict(origin=q['gateway'], account=q['operator'], space=space['id'], repo=repo)
        (out/'pair.tmp').write_text(json.dumps(pairing))
        (out/'pair.tmp').rename(out/'pair.json')
        deadline = time.monotonic() + 180
        slots = ['', '-arm', '-spare'] if q.get('multi_device') else ['']
        while not all((out/('allow'+slot)).exists() for slot in slots):
            assert time.monotonic() < deadline, 'Worker fingerprint missing'
            time.sleep(.25)
        fingerprints = [(out/('allow'+slot)).read_text().strip() for slot in slots]
        assert len(set(fingerprints)) == len(slots) and all(re.fullmatch('[0-9a-f]{64}', f) for f in fingerprints)
        if q.get('multi_device'):
            q['selected_devices'] = fingerprints[:2]
        env.update(TEAMX_WORKER_ALLOW=','.join(fingerprints), TEAMX_WORKER_REPO=repo,
                   **{key: os.environ[key] for key in ('TEAMX_WORKER_ADDR','TEAMX_WORKER_CERT','TEAMX_WORKER_KEY')})

        def close_gateway():
            (out/'drop').unlink(missing_ok=True)
            (out/'data/worker-revoke').touch()
            (out/'stop-worker').touch()
            deadline = time.monotonic() + 40
            while not all((out/('worker-stopped'+slot)).exists() for slot in slots):
                assert time.monotonic() < deadline, 'Worker shutdown unconfirmed'
                time.sleep(.25)

        return close_gateway, None
    device = out.parent/(out.name+'-worker')
    device.mkdir(mode=0o700)
    cert, key = device/'ca.pem', out/'worker.key'
    subprocess.run(['openssl','req','-x509','-newkey','rsa:2048','-nodes','-keyout',key,'-out',cert,
                    '-days','1','-subj','/CN=localhost','-addext','subjectAltName=IP:127.0.0.1'],
                   check=True, stderr=subprocess.DEVNULL)
    with socket.socket() as s:
        s.bind(('127.0.0.1',0))
        port = s.getsockname()[1]
    upstream = ssl.create_default_context(cafile=str(cert))
    class Relay(http.server.BaseHTTPRequestHandler):
        def log_message(self,*args):
            pass

        def do_POST(self):
            start = time.monotonic()
            size = int(self.headers['Content-Length'])
            conn = http.client.HTTPSConnection('127.0.0.1', port, context=upstream, timeout=50)
            try:
                body = self.rfile.read(size)
                conn.request('POST', self.path, body, dict(self.headers))
                response = conn.getresponse()
                data = response.read()
                with (out/'relay.jsonl').open('a') as log:
                    print(json.dumps([start,self.path,size,response.status,len(data),time.monotonic()-start]),file=log)
                if q.get('recovery_mode') == 'worker-crash' and self.path.endswith('/operation'):
                    event = json.loads(body)
                    with (out/'worker-events.jsonl').open('a') as log:
                        print(json.dumps([event['Operation'], event['Kind'], response.status]), file=log)
                self.send_response(response.status)
                self.send_header('Content-Length', str(len(data)))
                self.end_headers()
                self.wfile.write(data)
            except OSError:
                self.close_connection = True
            finally:
                conn.close()

    proxy = http.server.ThreadingHTTPServer(('127.0.0.1',0), Relay)
    tls = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    tls.load_cert_chain(cert,key)
    proxy.socket = tls.wrap_socket(proxy.socket,server_side=True)
    threading.Thread(target=proxy.serve_forever,daemon=True).start()
    worker_env = {k:v for k,v in os.environ.items() if k in ('TEAMX_CODEX_BINARY','TEAMX_CODEX_AUTH','PATH','TMPDIR','HTTPS_PROXY','HTTP_PROXY','NO_PROXY','ALL_PROXY','https_proxy','http_proxy','no_proxy','all_proxy','SSL_CERT_FILE','SSL_CERT_DIR')}
    worker_env['HOME'] = str(device)
    # Native Codex applies its own command sandbox. Nested Seatbelt prevents thread/start.
    worker = subprocess.Popen([os.environ['TEAMX_W3B_WORKER'],'connect',
            'https://127.0.0.1:'+str(proxy.server_port),'-state',device,'-ca',cert,'-execute',
            '-account',q['operator'],'-space',space['id'],'-repo',repo], cwd=device,env=worker_env,
            stdout=subprocess.PIPE,stderr=(out/'worker.log').open('wb'))
    assert b'execute Codex' in worker.stdout.readline()
    command, fingerprint = worker.stdout.readline().decode().split()
    assert command=='allow' and len(fingerprint)==64
    env.update(TEAMX_WORKER_ADDR=f'127.0.0.1:{port}',TEAMX_WORKER_CERT=str(cert),
               TEAMX_WORKER_KEY=str(key),TEAMX_WORKER_ALLOW=fingerprint,TEAMX_WORKER_REPO=repo)
    def close():
        worker.send_signal(signal.SIGINT)
        try:
            assert worker.wait(30)==0
        finally:
            proxy.shutdown()
            proxy.server_close()
            key.unlink()
            (device/'device.json').unlink()
    return close, worker


def crash_during_turn(out, worker, restart, report):
    device = out.parent/(out.name+'-worker')
    events = out/'worker-events.jsonl'
    grant = out/'data/worker-grant.json'
    deadline = time.monotonic() + 280
    while not events.exists() or '"proof", 200]' not in events.read_text():
        assert worker.poll() is None and time.monotonic() < deadline, 'missing input proof'
        time.sleep(.1)
    before = json.loads(grant.read_text())
    [(op, turn)] = [(k, v) for k, v in before['Turns'].items() if not v['Done']]
    receipt_path = device/hashlib.sha256(turn['Assignment'].encode()).hexdigest()/'receipt.json'
    receipt = json.loads(receipt_path.read_text())
    assert op and turn['Claimed'] and receipt['Operation'] == op and not receipt['Done']
    started = time.monotonic()
    restored = restart('active')
    assert restored['remote']
    while True:
        after = json.loads(grant.read_text())
        if after['Turns'][op]['Done']:
            break
        assert time.monotonic() < started + 90, 'device did not settle original operation'
        time.sleep(.1)
    receipt = json.loads(receipt_path.read_text())
    assert receipt['Operation'] == op and receipt['Done'] and receipt['Failed']
    assert worker.poll() is None and before['Device'] == after['Device'] and all(v['Done'] for v in after['Turns'].values())
    report['active_crash'] = dict(operation=op, elapsed=time.monotonic()-started, worker_pid=worker.pid)


def check_crash_cleanup(out, report):
    proof = report['active_crash']
    rows = [json.loads(line) for line in (out/'worker-events.jsonl').read_text().splitlines()]
    assert all(op == proof['operation'] and status == 200 for op, _, status in rows)
    # A lost or concurrent finish acknowledgement may repeat for the same operation.
    kinds = [kind for _, kind, _ in rows]
    assert kinds[:3] == ['claim', 'source', 'proof'] and set(kinds[3:]) == {'finish'}
    root = out/'data/rooms'/report['room']['room_id']/'collaboration'
    control = json.loads((root/'control.json').read_text())
    assert control['ended'] and not control.get('pending') and control['receipts']['archive-final-cleanup']['done']
    member, = json.loads((root/'members.json').read_text())['assignments']
    assert member['phase'] == 'archived' and member['device'] == json.loads((out/'data/worker-grant.json').read_text())['Device']
    execution = json.loads((root/'executions'/(member['id']+'.json')).read_text())['Execution']
    assert execution['Phase'] == 'released' and execution['LocalSettled']
    assert not any(execution[k] for k in ('DeliveryID', 'DeliverySubmissions', 'CodePublications', 'CodeMerges'))
    proof.update(events=kinds, assignment=member['id'], released=True)
