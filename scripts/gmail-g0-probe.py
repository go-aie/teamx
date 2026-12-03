#!/usr/bin/env python3
"""Record official gwscli metadata without login, mailbox access, or writes.

macOS only: sandbox-exec denies access to the user's files outside the evidence
directory, security services, and writes outside that directory. The binary is
hash checked before execution. Online discovery is explicit; no token is passed.
This is a G0 discovery probe, not credential/profile isolation acceptance.
"""

import argparse
from concurrent.futures import ThreadPoolExecutor
from datetime import datetime, timezone
import hashlib
import json
import os
from pathlib import Path
import platform
import shutil
import signal
import subprocess
import time


def digest(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def probe(binary, expected_digest, output, online, timeout):
    if platform.system() != "Darwin":
        raise ValueError("this probe requires macOS sandbox-exec; no unsandboxed fallback")
    binary = binary.resolve(strict=True)
    if digest(binary) != expected_digest.lower():
        raise ValueError("binary SHA-256 does not match the reviewed digest")
    output = output.resolve()
    # Do not reuse a directory that could contain credentials from another run.
    output.mkdir(mode=0o700, parents=True, exist_ok=False)
    user_root = Path(os.environ["HOME"]).resolve()
    if not output.is_relative_to(user_root) or output == user_root:
        raise ValueError("evidence directory must be a new subdirectory of the current user directory")
    temporary = output / "tmp"
    temporary.mkdir(mode=0o700)
    # Keep executable metadata lookup inside the same sandbox read boundary.
    executable = output / "gwscli"
    shutil.copyfile(binary, executable)
    executable.chmod(0o700)
    if digest(executable) != expected_digest.lower():
        raise ValueError("staged binary SHA-256 mismatch")
    quoted = lambda value: json.dumps(str(value))
    policy = f"""(version 1)
(allow default)
(deny file-read* (require-all (subpath {quoted(user_root)})
  (require-not (subpath {quoted(output)}))))
(deny file-write* (require-not (subpath {quoted(output)})))
(deny mach-lookup (global-name-regex #".*[Ss]ecurity.*"))
"""
    profiles = {}
    for network in (False, True):
        path = output / ("discovery.sb" if network else "offline.sb")
        path.write_text(policy + ("" if network else "(deny network*)\n"))
        profiles[network] = path
    # Keep the actual HOME value, never redirect it to simulate profile support.
    # No inherited Google/OAuth/CLI credential variables or global PATH helpers.
    env = {"PATH": "/usr/bin:/bin:/usr/sbin:/sbin", "HOME": str(user_root),
           "TMPDIR": str(temporary), "GWSCLI_TELEMETRY_ENABLED": "0"}
    if online:
        for key in ("https_proxy", "HTTPS_PROXY", "http_proxy", "HTTP_PROXY",
                    "all_proxy", "ALL_PROXY", "no_proxy", "NO_PROXY"):
            if key in os.environ:
                env[key] = os.environ[key]

    def command(spec):
        name, args, network = spec
        started = time.monotonic()
        argv = ["/usr/bin/sandbox-exec", "-f", str(profiles[network]), str(executable), *args]
        process = subprocess.Popen(argv, cwd=output, env=env, stdin=subprocess.DEVNULL,
                                   stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                                   start_new_session=True)
        timed_out = False
        try:
            stdout, stderr = process.communicate(timeout=timeout)
        except subprocess.TimeoutExpired:
            timed_out = True
            try:
                os.killpg(process.pid, signal.SIGKILL)
            except ProcessLookupError:
                pass
            stdout, stderr = process.communicate()
        receipts = []
        for suffix, data in (("stdout", stdout), ("stderr", stderr)):
            path = output / f"{name}.{suffix}"
            path.write_bytes(data)
            receipts.append({"path": path.name, "sha256": digest(path), "bytes": len(data)})
        return {"name": name, "args": args, "network": network,
                "returncode": process.returncode, "timed_out": timed_out,
                "duration_seconds": round(time.monotonic() - started, 3), "files": receipts}

    specs = [("version", ["version"], False), ("root-help", ["--help"], False),
             ("auth-help", ["auth", "--help"], False),
             ("auth-status", ["auth", "status"], False),
             ("terms", ["terms"], False), ("privacy", ["privacy"], False)]
    for action in ("login", "setup", "status", "refresh"):
        specs.append((f"auth-{action}-help", ["auth", action, "--help"], False))
    if online:
        specs.append(("gmail-help", ["gmail", "--help"], True))
        # These flags inspect metadata only, including for write operations.
        for action in ("search_threads", "get_message", "get_thread", "get_draft",
                       "create_draft", "update_draft", "reply", "send_message"):
            for flag in ("help", "schema", "show-scopes"):
                specs.append((f"gmail-{action}-{flag}", ["gmail", action, f"--{flag}"], True))
        for flag in ("help", "schema", "show-scopes"):
            specs.append((f"people-profile-{flag}", ["people", "get_user_profile", f"--{flag}"], True))
    with ThreadPoolExecutor(max_workers=4) as pool:
        results = list(pool.map(command, specs))
    summary = {
        "schema_version": 1, "recorded_at": datetime.now(timezone.utc).isoformat(),
        "host": platform.system() + " " + platform.release() + " " + platform.machine(),
        "binary_sha256": expected_digest.lower(), "binary_name": binary.name,
        "online_discovery": online, "telemetry": "disabled",
        "stdin": "closed", "credentials": "host files and security service access denied",
        "acceptance_scope": "metadata only; no login, refresh, mailbox data, or writes",
        "results": results,
    }
    (output / "summary.json").write_text(json.dumps(summary, indent=2) + "\n")
    print(json.dumps({"report": str(output / "summary.json"), "commands": len(results),
                      "nonzero": [r["name"] for r in results if r["returncode"] != 0],
                      "timeouts": [r["name"] for r in results if r["timed_out"]]}, indent=2))
    return 1 if any(r["returncode"] != 0 for r in results) else 0


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", required=True, type=Path)
    parser.add_argument("--sha256", required=True, help="reviewed official binary SHA-256")
    parser.add_argument("--output", required=True, type=Path, help="new evidence directory")
    parser.add_argument("--online-discovery", action="store_true",
                        help="allow backend help/schema discovery; never executes a service action")
    parser.add_argument("--timeout", type=float, default=20)
    opts = parser.parse_args()
    if opts.timeout <= 0:
        parser.error("timeout must be positive")
    raise SystemExit(probe(opts.binary, opts.sha256, opts.output, opts.online_discovery, opts.timeout))
