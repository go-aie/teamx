"""Worker companion for the isolated Linux TestCodeWorkflowArchiveRealHub run."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import platform
import re
import shlex
import signal
import subprocess
import time

# Only test coordination and the fields consumed by collaboration_codex_evidence
# go over SSH. The Worker itself connects directly to the approved HTTPS origin.
RECEIVER = """
import json, os, pathlib, sys, time
out = pathlib.Path(sys.argv[1])
suffix = sys.argv[2]
if suffix not in ('', '-arm', '-spare'):
    raise ValueError('unknown pairing slot')
deadline = time.monotonic() + 180
while not (out/'pair.json').exists():
    if time.monotonic() > deadline:
        raise TimeoutError('missing isolated pairing request')
    time.sleep(.5)
if os.geteuid() == 0:
    owner = out.stat()
    os.setgroups([])
    os.setgid(owner.st_gid)
    os.setuid(owner.st_uid)
os.umask(0o077)
print((out/'pair.json').read_text(), flush=True)
for line in sys.stdin:
    if (out/'stop-worker').exists():
        print('stop', flush=True)
        if sys.stdin.readline().strip() == 'stopped':
            (out/('worker-stopped'+suffix)).touch()
        break
    if line.strip():
        path, data = json.loads(line)
        dest = out/('allow'+suffix) if path == 'allow' else out.with_name(out.name+'-worker')/path
        dest.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
        tmp = dest.with_suffix('.tmp')
        with tmp.open('x') as f:
            f.write(data)
        tmp.replace(dest)
    print('ok', flush=True)
"""


def proofs(device):
    for file in device.glob('*/sessions/session.json.dsh*/codex.json'):
        state = json.loads(file.read_text())
        if not state['Call']:
            continue
        proof = {k: state[k] for k in ('Assignment', 'Model', 'Thread', 'Turn', 'Call', 'BodySHA256')}
        proof['Binding'] = {k: state['Binding'][k] for k in
                            ('room_id', 'room_instance', 'membership_id', 'agent_id', 'Generation')}
        folder = hashlib.sha256(state['Assignment'].encode()).hexdigest()
        assert file.parents[2].name == folder
        yield file.relative_to(device), json.dumps(proof)


def run(args, channel):
    stopping = False

    def send(path=None, data=None):
        nonlocal stopping
        print(json.dumps([str(path), data]) if path else '', file=channel.stdin, flush=True)
        result = channel.stdout.readline().strip()
        if result not in ('ok', 'stop'):
            raise RuntimeError('lost evidence channel')
        stopping = result == 'stop'
        return not stopping

    pair = json.loads(channel.stdout.readline())
    if (pair['origin'] != args.origin or pair['account'] != 'owner_' + 'e'*32 or
            not re.fullmatch(r'scion\|https://127\.0\.0\.1:[0-9]+\|probe/p4-[0-9]+', pair['repo'])):
        raise ValueError('expected approved gateway and disposable Scion fixture')
    device = args.state.resolve()
    device.mkdir(mode=0o700)
    env = {k: v for k, v in os.environ.items() if k in (
        'PATH', 'TMPDIR', 'TEAMX_CODEX_BINARY', 'TEAMX_CODEX_AUTH', 'https_proxy', 'HTTPS_PROXY', 'NO_PROXY', 'no_proxy')}
    env['HOME'] = str(device)
    cmd = [os.environ['TEAMX_W3B_WORKER'], 'connect', args.origin, '-execute', '-state', str(device),
           '-account', pair['account'], '-space', pair['space'], '-repo', pair['repo']]
    if args.slot == 'arm':
        cmd.extend(['--max-workers', '2'])
    with subprocess.Popen(cmd, env=env, cwd=device, stdout=subprocess.PIPE, text=True) as worker:
        try:
            assert worker.stdout.readline().startswith('execute Codex ')
            command, fingerprint = worker.stdout.readline().split()
            assert command == 'allow' and re.fullmatch('[a-f0-9]{64}', fingerprint)
            print('Device', fingerprint, flush=True)
            if not send('allow', fingerprint):
                raise RuntimeError('Linux test already stopped')
            seen = {}
            deadline = time.monotonic() + 2700
            while time.monotonic() < deadline:
                if worker.poll() is not None:
                    raise RuntimeError('Worker exited before cleanup')
                for path, proof in proofs(device):
                    if seen.get(path) != proof:
                        if not send(path, proof):
                            return
                        seen[path] = proof
                if not send():
                    return
                time.sleep(.5)
            raise TimeoutError('Linux journey did not stop')
        finally:
            worker.send_signal(signal.SIGINT)
            code = worker.wait(30)
            if stopping and code == 0:
                if any(not json.loads(r.read_text())['Done'] for r in device.glob('*/receipt.json')):
                    raise RuntimeError('unsettled device operation, preserving state')
                (device/'device.json').unlink()
                print('stopped', file=channel.stdin, flush=True)
            elif stopping:
                raise RuntimeError('Worker did not exit cleanly')


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--slot', choices=('arm', 'spare'), help='additional Apple Silicon connection for W3e')
    parser.add_argument('host', help='SSH host running the Linux test')
    parser.add_argument('output', type=Path, help='absolute Linux TEAMX_DSH_OUTPUT')
    parser.add_argument('origin', help='approved HTTPS Worker gateway')
    parser.add_argument('state', type=Path, help='fresh private device directory')
    args = parser.parse_args()
    supported = platform.system() == 'Darwin' or (platform.system() == 'Linux' and platform.machine() in ('x86_64', 'aarch64'))
    if not __debug__ or not supported or not args.output.is_absolute():
        parser.error('requires macOS or Linux (amd64 or arm64), Python assertions and an absolute Linux output')
    if args.slot and platform.machine() != 'arm64':
        parser.error('additional W3e slots require Apple Silicon')
    suffix = '-' + args.slot if args.slot else ''
    remote = shlex.join(['python3', '-u', '-c', RECEIVER, str(args.output), suffix])
    with subprocess.Popen(['ssh', '-o', 'BatchMode=yes', '-o', 'ServerAliveInterval=15', '--', args.host, remote],
                          stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True) as channel:
        run(args, channel)
