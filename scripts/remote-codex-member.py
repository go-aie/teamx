"""Run isolated R0a or R0c Codex member experiments. Never forward the device key to the server."""
import argparse
import base64
import contextlib
import json
import os
import queue
import secrets
import shlex
import socket
import subprocess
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


CRASH_SUITES = ("crash", "crash-before-receipt")


def run(args, stack, code="", mode=""):
    root = stack.enter_context(tempfile.TemporaryDirectory(prefix="teamx-member-"))
    key = secrets.token_hex(32)
    events = queue.Queue()
    env = dict(TEAMX_R0A_SUITE=args.suite, TEAMX_R0C_CODE=code)
    command = [args.server, "-test.v", "-test.run=^TestRemoteCodexMember$", "-test.timeout=32m"]
    if args.ssh:
        command = ["ssh", "-T", "-oBatchMode=yes", args.ssh,
                   shlex.join(["env", *(f"{k}={v}" for k, v in env.items()), *command])]
    server = launch(command, events, "room", **env)
    stack.callback(finish, server)
    generation = 0
    measurements = []
    while True:
        generation += 1
        device = launch([args.worker, "-test.v", "-test.run=^TestRemoteCodexMemberDevice$",
                         "-test.timeout=32m"], events, generation, TEAMX_R0A_MODEL="1",
                        TEAMX_R0C4_MODE=mode)
        stack.callback(finish, device)
        send(device, dict(Root=root, Key=key, Boundary=args.suite == "boundary",
                          BeforeReceipt=args.suite == "crash-before-receipt",
                          Crash=args.suite in CRASH_SUITES and generation == 1))
        while True:
            source, line = events.get(timeout=240)
            if source not in ("room", generation):
                continue
            if line is None:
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
                if args.ssh:
                    conn["Origin"] = forward(stack, args.ssh, urlsplit(conn["Origin"]).port)
                send(device, conn)
            elif kind == "JOIN" and source == generation:
                send(server, value)
            elif kind == "UNSETTLED" and source == generation and args.suite == "crash-before-receipt":
                send(server, "unsettled " + value)
            elif kind == "CHECKPOINT" and source == generation and args.suite in CRASH_SUITES and generation == 1:
                # The native group has exited. Vary whether the device has
                # durably recorded that exit before the controller kills it.
                device.kill()
                if device.wait(10) != -9:
                    raise RuntimeError("device was not killed at checkpoint")
                send(server, value)
                print("killed device before finish", flush=True)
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
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--suite", choices=["short", "dialogue", "full", "boundary", "baseline", "trials", "paired", *CRASH_SUITES], required=True)
    parser.add_argument("--server", required=True, help="Room test binary on the server")
    parser.add_argument("--worker", help="teamx-worker test binary on this machine")
    parser.add_argument("--ssh", help="SSH destination for a separately staged Room test binary")
    parser.add_argument("--remote-server", help="additional SSH Room binary for baseline only")
    args = parser.parse_args()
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
            mode = "combined" if args.suite in CRASH_SUITES else os.getenv("TEAMX_R0C4_MODE", "")
            run(args, cleanup, mode=mode)
