#!/usr/bin/env python3
"""Disposable loopback Core/Hub/PostgreSQL fixture for P3.8a opt-in probes.

Uses supplied official binaries/source; never installs or changes a service.
Create WORK/stop to settle, or WORK/restart containing core, hub or both.
"""
import argparse
import hashlib
import json
import os
from pathlib import Path
import shutil
import signal
import socket
import subprocess
import time


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    for flag in ("work-dir", "server", "hub", "cli", "proto-dir", "pg-bin"):
        parser.add_argument("--" + flag, type=Path, required=True)
    parser.add_argument("--pg-share", type=Path)
    parser.add_argument("--source-revision", required=True)
    parser.add_argument("--source-archive-sha256", required=True)
    parser.add_argument("--reviewer-subject", help="Optional distinct disposable human approval account")
    args = parser.parse_args()
    root = args.work_dir.resolve()
    root.mkdir(mode=0o700)  # Existing directories are never adopted.
    env = {k: v for k, v in os.environ.items() if not k.startswith(("SCION_", "PG"))}
    env["PATH"] = str(args.pg_bin.resolve()) + os.pathsep + env.get("PATH", "")
    children = {}
    pg_started = False
    credential = root / "credentials.json"
    reviewer_credential = root / "reviewer-credentials.json"
    stopping = False

    def stop(*_):
        nonlocal stopping
        stopping = True

    signal.signal(signal.SIGTERM, stop)
    signal.signal(signal.SIGINT, stop)

    def run(argv):
        result = subprocess.run([str(x) for x in argv], env=env, capture_output=True, timeout=60)
        if result.returncode:
            raise RuntimeError("fixture setup failed: " + str(argv[0]) + "; " + result.stderr.decode()[:500])
        return result.stdout.decode()

    def port():
        with socket.socket() as sock:
            sock.bind(("127.0.0.1", 0))
            return sock.getsockname()[1]

    pgport, coreport, hubport = port(), port(), port()
    coreurl, huburl = f"http://127.0.0.1:{coreport}", f"http://127.0.0.1:{hubport}"
    pg = root / "pg"
    pgctl = shutil.which("pg_ctl", path=env["PATH"])
    initdb = ["initdb", "-D", pg, "-A", "trust", "-U", "teamx_probe", "--no-locale", "--encoding=UTF8"]
    if args.pg_share:
        initdb += ["-L", args.pg_share.resolve()]
    try:
        run(initdb)
        run([pgctl, "-D", pg, "-l", root / "postgres.log", "-o", f"-h 127.0.0.1 -p {pgport} -k /tmp", "-w", "start"])
        pg_started = True
        base = f"postgresql://teamx_probe@127.0.0.1:{pgport}"
        for db in ("core", "hub"):
            run(["createdb", "-h", "127.0.0.1", "-p", str(pgport), "-U", "teamx_probe", db])
        out = run([args.server.resolve(), "admin", "token", "create", "--meta", base + "/core", "--subject", "probe-author", "--group", "admins", "--ttl", "1h"])
        secret = next(line.removeprefix("token: ").strip() for line in out.splitlines() if line.startswith("token: "))
        credential.write_text(json.dumps({coreurl: secret, huburl: secret}))
        credential.chmod(0o600)
        if args.reviewer_subject:
            if args.reviewer_subject == "probe-author" or args.reviewer_subject.startswith("agent:"):
                raise ValueError("reviewer must be a different human subject")
            reviewer_out = run([args.server.resolve(), "admin", "token", "create", "--meta", base + "/core", "--subject", args.reviewer_subject, "--group", "admins", "--ttl", "1h"])
            reviewer_secret = next(line.removeprefix("token: ").strip() for line in reviewer_out.splitlines() if line.startswith("token: "))
            reviewer_credential.write_text(json.dumps({coreurl: reviewer_secret, huburl: reviewer_secret}))
            reviewer_credential.chmod(0o600)
        commands = {
            "core": [args.server.resolve(), "server", "--listen", f"127.0.0.1:{coreport}", "--meta", base + "/core", "--blobs", root / "blobs", "--auth-required", "--no-git", "--drain-grace", "0s"],
            "hub": [args.hub.resolve(), "serve", "--listen", f"127.0.0.1:{hubport}", "--core", coreurl, "--public-url", huburl, "--db", base + "/hub", "--drain-grace-secs", "0"],
        }

        def start(name):
            child_env = dict(env)
            if name == "hub":
                child_env["SCION_HUB_CORE_TOKEN"] = secret
            with (root / (name + ".log")).open("ab") as log:
                process = subprocess.Popen([str(x) for x in commands[name]], env=child_env, stdout=log, stderr=log)
            children[name] = process
            deadline = time.monotonic() + 45
            while time.monotonic() < deadline:
                if process.poll() is not None:
                    raise RuntimeError(name + " exited; inspect its private log")
                try:
                    with socket.create_connection(("127.0.0.1", coreport if name == "core" else hubport), timeout=0.1):
                        return
                except OSError:
                    time.sleep(0.1)
            raise RuntimeError(name + " did not become ready")

        start("core")  # Hub startup depends on an already listening Core.
        start("hub")
        config = {"core": coreurl, "hub": huburl, "credentials": str(credential), "cli": str(args.cli.resolve()), "subject": "probe-author", "root": str(root), "proto": str(args.proto_dir.resolve())}
        if args.reviewer_subject:
            config.update(reviewer_subject=args.reviewer_subject, reviewer_credentials=str(reviewer_credential))
        (root / "config.json").write_text(json.dumps(config, indent=2))
        provenance = {"source_revision": args.source_revision, "source_archive_sha256": args.source_archive_sha256, "binaries": {name: hashlib.sha256(path.read_bytes()).hexdigest() for name, path in (("core", args.server), ("hub", args.hub), ("cli", args.cli))}}
        (root / "provenance.json").write_text(json.dumps(provenance, indent=2))
        print("isolated fixture ready; config at " + str(root / "config.json"), flush=True)
        generation = 0
        while not stopping and not (root / "stop").exists():
            if any(p.poll() is not None for p in children.values()):
                raise RuntimeError("fixture child exited; inspect private logs")
            request = root / "restart"
            if request.exists():
                name = request.read_text().strip()
                request.unlink()
                if name not in ("core", "hub", "both"):
                    raise RuntimeError("invalid isolated restart request")
                names = ["hub", "core"] if name == "both" else [name]
                for n in names:
                    children[n].terminate()
                    children[n].wait(timeout=30)
                for n in reversed(names):
                    start(n)
                generation += 1
                (root / "generation").write_text(str(generation))
                print("isolated restart settled: " + name, flush=True)
            time.sleep(0.2)
    finally:
        for process in children.values():
            if process.poll() is None:
                process.terminate()
        for process in children.values():
            try:
                process.wait(timeout=15)
            except subprocess.TimeoutExpired:
                process.kill()
                process.wait()
        pg_stopped = not pg_started
        try:
            if pg_started:
                result = subprocess.run([pgctl, "-D", str(pg), "-m", "fast", "-w", "stop"], env=env, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=30)
                pg_stopped = result.returncode == 0
        finally:
            credential.unlink(missing_ok=True)
            reviewer_credential.unlink(missing_ok=True)
            (root / "settled.json").write_text(json.dumps({"children_exited": all(p.poll() is not None for p in children.values()), "postgres_stopped": pg_stopped, "credential_removed": not credential.exists()}))
            print("isolated cleanup recorded; private credential removed", flush=True)
        if not pg_stopped:
            raise RuntimeError("isolated PostgreSQL stop unconfirmed; inspect private state")


if __name__ == "__main__":
    main()
