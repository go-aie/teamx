"""Run isolated R0a or R0c Codex member experiments. Never forward the device key to the server."""
import argparse
import base64
import contextlib
import json
import os
from pathlib import Path
import queue
import secrets
import shlex
import socket
import subprocess
import sys
import tempfile
import threading
from urllib.parse import urlsplit


def send(proc, data):
    proc.stdin.write(json.dumps(data) + "\n")
    proc.stdin.flush()


def read(proc, events, source):
    for line in proc.stdout:
        events.put((source, line.rstrip()))
    events.put((source, None))


def launch(cmd, events, source, **env):
    proc = subprocess.Popen(cmd, text=True, stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                            env=dict(os.environ, **env))
    threading.Thread(target=read, args=(proc, events, source), daemon=True).start()
    return proc


def finish(proc):
    if proc is not None:
        proc.stdin.close()
        try:
            proc.wait(20)
        except subprocess.TimeoutExpired:
            proc.kill()
            proc.wait()


def forward(stack, host, remote):
    with socket.socket() as listener:
        listener.bind(("127.0.0.1", 0))
        port = listener.getsockname()[1]
    cmd = ["ssh", "-T", "-oBatchMode=yes", "-oExitOnForwardFailure=yes",
           "-L", f"127.0.0.1:{port}:127.0.0.1:{remote}", host, "echo ready && cat >/dev/null"]
    proc = subprocess.Popen(cmd, stdin=subprocess.PIPE, stdout=subprocess.PIPE)
    stack.callback(finish, proc)
    if proc.stdout.readline() != b"ready\n":
        raise RuntimeError("SSH forwarding failed")
    return f"https://127.0.0.1:{port}"


REAP_CRASH = {"crash-reap-proof": "proof", "crash-reap-publish": "cli"}
LIVE_CRASH = {"crash-boot": "cli", "crash-proof": "proof", "crash-publish": "cli", **REAP_CRASH}
CRASH_SUITES = ("crash", "crash-server", "crash-before-receipt", "crash-revoked", *LIVE_CRASH)


def launch_observer(command):
    # A transient launchd job gives the observer a dedicated resource coalition.
    # Pass the test pipes privately, never put device credentials in launchd.
    label = "teamx.r0c." + secrets.token_hex(12)
    with tempfile.TemporaryDirectory(dir="/tmp") as root, socket.socket(socket.AF_UNIX) as listener:
        path = root + "/observer"
        listener.bind(path)
        listener.listen(1)
        listener.settimeout(10)
        subprocess.run(["/bin/launchctl", "submit", "-l", label, "--", sys.executable,
                        os.path.abspath(__file__), "--observe-mac", path, os.path.abspath(command[0]),
                        *command[1:]], check=True)
        try:
            with listener.accept()[0] as conn:
                conn.settimeout(240)
                # LOCAL_PEERPID must be the transient job before sharing stdin.
                pid = conn.getsockopt(0, 2)
                jobs = subprocess.check_output(["/bin/launchctl", "list"], text=True)
                if not any(row.split()[::2] == [str(pid), label] for row in jobs.splitlines()):
                    raise RuntimeError("unexpected observer peer")
                names = ("HOME", "PATH", "CODEX_HOME", "TEAMX_CODEX_AUTH", "TEAMX_CODEX_BINARY",
                         "TEAMX_R0A_MODEL", "TEAMX_R0C4_MODE")
                env = json.dumps({k: os.getenv(k) for k in names}).encode()
                if socket.send_fds(conn, [env], [0, 1, 2]) != len(env):
                    raise RuntimeError("incomplete observer configuration")
                if conn.recv(1) != b"Y":
                    raise RuntimeError("lost coalition observer")
        finally:
            subprocess.run(["/bin/launchctl", "remove", label], check=True)


def observe_mac(path, command):
    with socket.socket(socket.AF_UNIX) as conn:
        conn.connect(path)
        msg, fds, _, _ = socket.recv_fds(conn, 65536, 3)
        if len(fds) != 3:
            raise RuntimeError("missing test pipes")
        for target, fd in enumerate(fds):
            os.dup2(fd, target)
            os.close(fd)
        for key, value in json.loads(msg).items():
            if value is None:
                os.environ.pop(key, None)
            else:
                os.environ[key] = value
        reap_device(command)
        conn.sendall(b"Y")


def resource_coalition(pid):
    # XNU private PROC_PIDCOALITIONINFO on Darwin 24, resource ID first.
    import ctypes as c
    ids = (c.c_uint64 * 5)()
    if (os.uname().release.split(".")[0] != "24" or
            c.CDLL(None).proc_pidinfo(pid, 20, 0, ids, c.sizeof(ids)) != c.sizeof(ids) or not ids[0]):
        raise RuntimeError("unknown resource coalition")
    return ids[0]


def active_tasks(cid):
    # XNU coalition_resource_usage starts with tasks_started, tasks_exited.
    # The observer itself must always be counted.
    import ctypes as c
    usage = (c.c_uint64 * 128)()
    if c.CDLL(None).coalition_info_resource_usage(c.c_uint64(cid), usage, c.sizeof(usage)) or usage[0] <= usage[1]:
        raise RuntimeError("unavailable coalition accounting")
    return usage[0] - usage[1]


def reap_device(command):
    import ctypes
    import signal
    import time
    cid = None
    if sys.platform == "darwin":
        cid = resource_coalition(os.getpid())
        if active_tasks(cid) != 1:
            raise RuntimeError("expected an isolated observer")
    elif not sys.platform.startswith("linux") or ctypes.CDLL(None).prctl(36, 1, 0, 0, 0):
        raise RuntimeError("PR_SET_CHILD_SUBREAPER unavailable")
    with subprocess.Popen(command, stdout=subprocess.PIPE, text=True) as device:
        for line in device.stdout:
            if line.startswith("REAP_CHECKPOINT "):
                _, operation, request, child = line.split()
                if cid and resource_coalition(device.pid) != cid:
                    raise RuntimeError("device outside coalition")
                device.kill()
                if device.wait(10) != -signal.SIGKILL:
                    raise RuntimeError("device was not killed")
                break
            print(line, end="", flush=True)
        else:
            raise RuntimeError("missing live device checkpoint")
    # The fixture leaves a bounded setsid child. Observe it after reparenting
    # and wait for natural exit. A timeout or a dead observer proves nothing.
    child = int(child)
    if os.getsid(child) != child:
        raise RuntimeError("missing separate session")
    if cid:
        if resource_coalition(child) != cid or active_tasks(cid) < 2:
            raise RuntimeError("missing live orphan in coalition")
    elif os.waitpid(child, os.WNOHANG) != (0, 0):
        raise RuntimeError("missing live orphan in separate session")
    print("KILLED", operation, flush=True)
    if cid:
        deadline = time.monotonic() + 60
        while active_tasks(cid) != 1:
            if time.monotonic() >= deadline:
                raise RuntimeError("coalition still busy")
            time.sleep(0.05)
    else:
        while True:
            try:
                os.waitpid(-1, 0)
            except ChildProcessError:
                break
    print("REAPED", request, flush=True)


def clear_test_login(root):
    for path in Path(root).glob("*/sessions/*/native/auth.json"):
        path.unlink(missing_ok=True)


def run(args, stack, code="", mode=""):
    events = queue.Queue()
    env = dict(TEAMX_R0A_SUITE=args.suite, TEAMX_R0C_CODE=code)
    key = secrets.token_hex(32)
    if args.boot_dir:
        base = Path(args.boot_dir).absolute()
        root = str(base / "device")
        env["TEAMX_R0C_BOOT_SERVER"] = str(base / "server")
        if args.suite == "crash-boot":
            base.mkdir(mode=0o700)
            os.mkdir(root, 0o700)
            with open(os.open(base / "device.key", os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600), "w") as f:
                f.write(key)
            # Never keep the disposable Codex login across boots, including on failure.
            stack.callback(clear_test_login, root)
        else:
            if base.is_symlink() or base.stat().st_uid != os.getuid() or base.stat().st_mode & 0o077:
                raise RuntimeError("expected a private boot test directory")
            key = (base / "device.key").read_text()
    else:
        root = stack.enter_context(tempfile.TemporaryDirectory(prefix="teamx-member-"))
    command = [args.server, "-test.v", "-test.run=^TestRemoteCodexMember$", "-test.timeout=32m"]
    if args.ssh:
        command = ["ssh", "-T", "-oBatchMode=yes", args.ssh,
                   shlex.join(["env", *(f"{k}={v}" for k, v in env.items()), *command])]
    server = launch(command, events, "room", **env)
    stack.callback(finish, server)
    generation = 0
    member = ""
    measurements = []
    reaped = ""
    while True:
        generation += 1
        cmd = [args.worker, "-test.v", "-test.run=^TestRemoteCodexMemberDevice$", "-test.timeout=32m"]
        observing = args.suite in REAP_CRASH and generation == 1
        if observing:
            cmd = [sys.executable, __file__, "--reap-device", *cmd]
        device = launch(cmd, events, generation, TEAMX_R0A_MODEL="1",
                        TEAMX_R0C4_MODE=mode, TEAMX_R0C10_PROBE="1" if args.suite == "long" else "")
        stack.callback(finish, device)
        send(device, dict(Root=root, Key=key, AfterBoot=args.suite == "resume-boot", Boundary=args.suite == "boundary",
                          BeforeReceipt=args.suite == "crash-before-receipt", Observe=observing, Reaped=reaped,
                          Interrupt=LIVE_CRASH.get(args.suite, ""),
                          Inspect=member if generation == 2 and args.suite == "crash-revoked" else "",
                          Crash=args.suite in CRASH_SUITES and generation == 1))
        while True:
            source, line = events.get(timeout=240)
            if source not in ("room", generation):
                continue
            if line is None:
                if source == generation and args.suite in ("crash-server", "crash-boot") and generation == 1 and device.returncode == -9:
                    continue
                if source != "room" or server.wait() != 0:
                    raise RuntimeError(f"{source} failed")
                finish(device)
                if device.returncode != 0:
                    raise RuntimeError("device failed")
                print("server and device passed", flush=True)
                return measurements
            kind, _, value = line.partition(" ")
            if kind == "DEVICE" and source == generation:
                send(server, json.loads(value))
            elif kind == "CONNECT" and source == "room":
                conn = json.loads(value)
                member = conn["Scope"]["Member"]
                if args.ssh:
                    conn["Origin"] = forward(stack, args.ssh, urlsplit(conn["Origin"]).port)
                send(device, conn)
            elif kind == "JOIN" and source == generation:
                send(server, value)
            elif kind == "EXIT_RECEIPT" and source == generation and args.suite == "crash-revoked":
                send(server, json.loads(value))
            elif kind == "UNSETTLED" and source == generation and args.suite in LIVE_CRASH:
                send(server, "unsettled " + value)
            elif kind == "KILLED" and observing and source == generation:
                send(server, value)
                print("device killed, separate session still alive", flush=True)
            elif kind == "REAPED" and observing and source == generation:
                if device.wait(10) != 0:
                    raise RuntimeError("missing reaper exit")
                reaped = value
                print("only observer left in coalition" if sys.platform == "darwin" else "kernel confirmed ECHILD", flush=True)
                break
            elif kind == "CHECKPOINT" and source == generation and args.suite in CRASH_SUITES and generation == 1:
                # In live faults the app-server still owns the page. Losing its
                # stdio peer is not evidence of a joined execution.
                device.kill()
                if device.wait(10) != -9:
                    raise RuntimeError("device was not killed at checkpoint")
                send(server, value)
                print("killed device before finish", flush=True)
                if args.suite == "crash-boot":
                    clear_test_login(root)
                if args.suite not in ("crash-server", "crash-boot"):
                    break
            elif kind == "SERVER_REOPENED" and source == "room" and args.suite in ("crash-server", "crash-boot"):
                print("server killed, store reopened", flush=True)
                break
            elif kind == "RESTART" and source == "room":
                finish(device)
                if device.returncode != 0:
                    raise RuntimeError("device shutdown failed")
                print("device stopped, restarting", flush=True)
                break
            else:
                if kind in ("native", "result", "sample", "phase", "wire"):
                    measurements.append(line)
                print(line, flush=True)


def check_baseline(path, lines):
    # A correct "71" alone does not prove the requested command ran.
    samples = [dict(pair.split("=", 1) for pair in line.split()[1:])
               for line in lines if line.startswith("native ")]
    turns = [line.split()[1] for line in lines if line.startswith("result ")]
    if turns != ["turn=1", "turn=2", "turn=3"] or len(samples) != 3:
        raise RuntimeError("missing or duplicate baseline samples")
    for turn, sample in enumerate(samples, 1):
        commands = int(turn == 3)
        steps = commands + int(path != "text")
        if (sample.get("invalid") != "false" or sample.get("failed") != "0"
                or sample.get("steps") != str(steps) or sample.get("commands") != str(commands)
                or sample.get("expected") != str(commands)):
            raise RuntimeError(f"unexpected native tool use on turn {turn}")


def check_trial(path, lines, linked=False):
    # Prove the intended path ran on each individual page, not just in aggregate.
    phases = []
    for line in lines:
        # Room and device stdout may interleave. Use only the device clock
        # to group phases when WorkerLink is present.
        if linked and line.startswith("wire "):
            _, kind, _, _, status, _ = line.split()
            if kind not in ("claim", "page", "proof", "cli", "finish"):
                continue
            if status != "200":
                raise RuntimeError(f"unexpected {kind} retry")
            if kind == "claim":
                phases.append([])
            elif phases:
                phases[-1].append(kind)
            else:
                raise RuntimeError("missing claim")
        elif not linked and line.startswith("sample "):
            phases.append([])
        elif line.startswith("phase "):
            if not phases:
                raise RuntimeError("phase outside a trial")
            phases[-1].append(line.split()[1])
    if len(phases) != 3:
        raise RuntimeError("missing trial sample")
    injected = path in ("inject", "combined")
    reuse = path in ("reuse", "combined")
    expected = ["startup", "account", "thread", "page", "inject" if injected else "receive"]
    if not injected:
        expected.append("startup")  # Independent native history reader.
    expected.extend(["history", "proof"])
    if not reuse:
        expected.append("startup")
    expected.extend(["account", "thread"])
    for turn, seen in enumerate(phases, 1):
        work = ["command", "cli", "work"] if turn == 3 else ["cli", "work"]
        if linked:
            work.append("finish")
        if [key for key in seen if key != "account_retry"] != expected + work:
            raise RuntimeError("unexpected trial phases or ordering")


def paired(args):
    # Run one topology at a time. Pair the inputs, never the login copy or thread.
    for group in range(1, 4):
        code = base64.b32encode(secrets.token_bytes(5)).decode()[:7]
        paths = ["original", "combined"]
        if group == 2:
            paths.reverse()
        for path in paths:
            print(f"group={group} path={path}", flush=True)
            options = argparse.Namespace(**vars(args))
            options.suite = "baseline"
            with contextlib.ExitStack() as stack:
                lines = run(options, stack, code, "" if path == "original" else path)
            check_baseline(path, lines)
            check_trial(path, lines, linked=True)


def baseline(args):
    # One group shares a synthetic task, never a session or device key.
    trials = args.suite == "trials"
    paths = ["original", "inject", "reuse"] if trials else ["text", "echo", "local", "loopback"]
    if args.ssh:
        paths.append("cross")
    failures = []
    groups = []
    for group in range(1, 4):
        groups.append((group, base64.b32encode(secrets.token_bytes(5)).decode()[:7], paths))
        step = 1 if trials else 2
        paths = paths[step:] + paths[:step]
    if trials:
        # Keep the combined runs separate from the rotated single changes.
        groups += [(group, code, ["combined"]) for group, code, _ in groups]
    for group, code, paths in groups:
        for path in paths:
            print(f"group={group} path={path}", flush=True)
            try:
                if path in ("loopback", "cross"):
                    remote = path == "cross"
                    options = argparse.Namespace(
                        server=args.remote_server if remote else args.server,
                        ssh=args.ssh if remote else None, worker=args.worker, suite="baseline")
                    with contextlib.ExitStack() as stack:
                        lines = run(options, stack, code)
                else:
                    native = path in ("text", "echo")
                    name = "TestRemoteCodexNative" if native else "TestRemoteCodexMember"
                    env = dict(os.environ, TEAMX_R0C_CODE=code, TEAMX_R0C_NATIVE=path,
                               TEAMX_R0A_SUITE="local",
                               TEAMX_R0C4_MODE=path if trials and path != "original" else "")
                    proc = subprocess.run([args.server, "-test.v", f"-test.run=^{name}$",
                                           "-test.timeout=8m"], env=env, text=True,
                                          stdout=subprocess.PIPE)
                    print(proc.stdout, end="", flush=True)
                    if proc.returncode or f"--- PASS: {name} " not in proc.stdout:
                        raise RuntimeError("incomplete test")
                    lines = proc.stdout.splitlines()
                check_baseline(path, lines)
                if trials:
                    check_trial(path, lines)
            except (RuntimeError, queue.Empty, OSError) as error:
                reason = str(error) if isinstance(error, RuntimeError) else type(error).__name__
                print(f"failed group={group} path={path} {reason}", flush=True)
                failures.append((group, path))
    if failures:
        raise SystemExit(f"incomplete baseline: {failures}")


if __name__ == "__main__":
    if sys.argv[1:2] == ["--reap-device"]:
        if sys.platform == "darwin":
            launch_observer(sys.argv[2:])
        else:
            reap_device(sys.argv[2:])
        sys.exit(0)
    if sys.argv[1:2] == ["--observe-mac"]:
        observe_mac(sys.argv[2], sys.argv[3:])
        sys.exit(0)
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--suite", choices=["short", "long", "dialogue", "full", "boundary", "baseline", "trials", "paired", "resume-boot", *CRASH_SUITES], required=True)
    parser.add_argument("--server", required=True, help="Room test binary on the server")
    parser.add_argument("--worker", help="teamx-worker test binary on this machine")
    parser.add_argument("--ssh", help="SSH destination for a separately staged Room test binary")
    parser.add_argument("--remote-server", help="additional SSH Room binary for baseline only")
    parser.add_argument("--boot-dir", help="private local directory created by crash-boot and reused by resume-boot")
    args = parser.parse_args()
    if bool(args.boot_dir) != (args.suite in ("crash-boot", "resume-boot")):
        parser.error("use --boot-dir only and always with crash-boot or resume-boot")
    if args.boot_dir and (sys.platform != "darwin" or args.ssh or args.remote_server):
        parser.error("boot tests require a local Mac")
    if args.suite == "trials":
        if args.ssh or args.remote_server:
            parser.error("trials use the local Room fixture")
        baseline(args)
    elif not args.worker:
        parser.error("--worker is required for WorkerLink")
    elif args.suite == "paired":
        if args.remote_server:
            parser.error("paired uses --server on the selected host")
        paired(args)
    elif args.suite == "baseline":
        if bool(args.ssh) != bool(args.remote_server):
            parser.error("baseline needs both --ssh and --remote-server for cross-machine runs")
        baseline(args)
    else:
        with contextlib.ExitStack() as cleanup:
            mode = "combined" if args.suite in (*CRASH_SUITES, "resume-boot", "long") else os.getenv("TEAMX_R0C4_MODE", "")
            run(args, cleanup, mode=mode)
