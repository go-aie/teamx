"""macOS or Linux inspection acceptance. Arguments: built teamx and teamx-worker paths."""
import json
import os
from pathlib import Path
import select
import shutil
import signal
import subprocess as sp
import sys
import tempfile
import time


def line(proc):
    if not select.select([proc.stdout], [], [], 15)[0]:
        raise TimeoutError("process output")
    value = proc.stdout.readline().decode().strip()
    if not value:
        raise RuntimeError(proc.wait())
    return value


def command(proc, cmd):
    proc.stdin.write((cmd + "\n").encode())
    proc.stdin.flush()
    return json.loads(line(proc))


def ready(proc, device):
    deadline = time.monotonic() + 15
    while time.monotonic() < deadline:
        status = command(proc, "status")
        assert status["Device"] == device and status["Capacity"] <= 1
        if status["Capacity"] == 1:
            assert status["Report"]["Version"]
            return status["Revision"]
        time.sleep(0.1)
    raise TimeoutError(status)


def run(root, processes):
    private, local = root / "server", root / "worker"
    private.mkdir(mode=0o700)
    local.mkdir(mode=0o700)
    cert = local / "ca.pem"
    key = private / "key.pem"
    sp.run(["openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes",
            "-keyout", key, "-out", cert, "-days", "1", "-subj", "/CN=localhost",
            "-addext", "subjectAltName=IP:127.0.0.1"], check=True, stderr=sp.DEVNULL)
    scope = ["-account", "owner", "-space", "test", "-repo", "example/repo"]
    server_bin, worker_bin = [Path(p).resolve() for p in sys.argv[1:]]
    binary, auth = [Path(os.environ[k]).resolve() for k in ("TEAMX_CODEX_BINARY", "TEAMX_CODEX_AUTH")]
    for name in ("platform-credentials", "managed-copy"):
        (private / name).write_text("private fixture")
    (local / "link").symlink_to(private / "managed-copy")
    profile = f'''(version 1)
    (allow default)
    (deny file-read-data file-write* (subpath "{private}") (subpath "{Path.home()}"))
    (allow file-read-data (subpath "/System") (subpath "/usr") (subpath "/bin")
      (subpath "/dev") (subpath "/private/etc") (literal "{worker_bin}")
      (literal "{binary}") (literal "{binary.with_name('codex-code-mode-host')}") (literal "{auth}"))
    (allow file-read-data file-write* (subpath "{local}"))'''
    sandbox = ["/usr/bin/sandbox-exec", "-p", profile]
    if sys.platform == 'linux':
        # Expose only the device state, native runtime and inspection fixture.
        # Resolve before launching with the Worker's minimal environment.
        bwrap = shutil.which('bwrap')
        if not bwrap:
            raise RuntimeError('Linux inspection requires bwrap on PATH')
        sandbox = [bwrap, '--die-with-parent', '--ro-bind', '/usr', '/usr',
                   '--symlink', 'usr/bin', '/bin', '--symlink', 'usr/lib', '/lib',
                   '--symlink', 'usr/lib64', '/lib64', '--dev', '/dev', '--proc', '/proc',
                   '--ro-bind', worker_bin, worker_bin, '--ro-bind', binary, binary,
                   '--ro-bind', auth, auth, '--bind', local, local, '--chdir', local]
        host = binary.with_name('codex-code-mode-host')
        sandbox.extend(['--ro-bind', host, host])
    env = dict(HOME=str(local), TMPDIR=str(local), TEAMX_CODEX_BINARY=str(binary), TEAMX_CODEX_AUTH=str(auth))

    def launch(args, cwd, environment):
        p = sp.Popen(args, cwd=cwd, env=environment, start_new_session=True, stdin=sp.PIPE, stdout=sp.PIPE, bufsize=0)
        processes.append(p)
        return p

    def server(port):
        p = launch([server_bin, "worker-server", "-cert", cert, "-key", key,
                    "-state", private, "-port", port, *scope], private, {"SERVER_ONLY": "fixture"})
        return p, line(p).split()[0]

    def worker():
        p = launch([*sandbox, worker_bin, "connect", origin, "-ca", cert,
                    "-state", local, *scope], local, env)
        assert "inspect only" in line(p)
        return p, line(p)

    srv, origin = server("0")
    first, allow = worker()
    device = allow.split()[1]
    command(srv, allow)
    revision = ready(srv, device)
    sp.run([*sandbox, "/bin/sh", "-ec", '''
        test -z "$SERVER_ONLY"
        /bin/cat ca.pem >/dev/null
        for file do
            if /bin/cat "$file" >/dev/null 2>&1; then exit 1; fi
        done''', "probe", key, private / "platform-credentials", private / "managed-copy",
            private / "grant.json", local / "link"], cwd=local, env=env, check=True)
    print("sandbox and paired runtime passed")
    assert command(srv, "inspect")["Revision"] != revision
    ready(srv, device)
    second, again = worker()
    assert again == allow and first.wait(timeout=15) == 1
    revision = ready(srv, device)
    # Lose the wakeup and connection with an outstanding inspection.
    os.killpg(second.pid, signal.SIGSTOP)
    os.waitpid(second.pid, os.WUNTRACED)
    pending = command(srv, "inspect")
    assert pending["Revision"] != revision and pending["Capacity"] == 0
    srv.kill()
    srv.wait()
    srv, restarted = server(origin.rsplit(":", 1)[1])
    assert restarted == origin and not command(srv, "status")["Online"]
    os.killpg(second.pid, signal.SIGCONT)
    assert ready(srv, device) == pending["Revision"]
    print("replacement and restart passed")
    assert not command(srv, "revoke")["Authorized"]
    assert second.wait(timeout=15) == 1
    third, again = worker()
    assert again == allow and third.wait(timeout=10) == 1
    print("revocation passed")


with tempfile.TemporaryDirectory() as tmp:
    children = []
    try:
        run(Path(tmp).resolve(), children)
    finally:
        for child in children:
            if child.poll() is None:
                os.killpg(child.pid, signal.SIGKILL)
            child.wait()
