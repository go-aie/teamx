"""Check session lifetime with one unchanged fixture identity and real DSH processes."""

import base64
import json
import secrets
import time
from contextlib import contextmanager

from stop_check import check_stop, expected


@contextmanager
def connection(client_type, bundle, root, home=None):
    client = client_type(bundle, root, home)
    try:
        client.start()
        yield client
    finally:
        client.close()


def query(client, code):
    return client.request(
        "tools/call",
        name="cua_run_code",
        arguments=dict(code=code, description="C6 fixture authorization check", timeoutMs=8000),
    )


def permission(client, app, case):
    before = client.questions
    reply = query(client, "await cua.getApp(" + json.dumps(str(app)) + "); inspect('ok')")
    denied = reply.get("isError", False) and "APP_ACCESS_DENIED" in reply["content"][0]["text"]
    print(json.dumps(dict(case=case, prompts=client.questions - before, denied=denied)))
    return denied and client.questions - before == 1


def locked(client):
    return json.loads(client.run("inspect(JSON.stringify((await cua.getCapabilities()).sessionLocked))"))


def lock_test(client):
    if locked(client) is not False:
        raise RuntimeError("need an unlocked session")
    code = "inspect((await c6App.getWindows()).some(w=>w.isOnScreen))"
    if client.run(code).strip() != "true":
        raise RuntimeError("missing fixture window")
    print(json.dumps(dict(readyToLock=True)), flush=True)
    deadline = time.monotonic() + 150
    while locked(client) is not True:
        if time.monotonic() > deadline:
            raise TimeoutError("lock not observed")
        time.sleep(1)
    answer = query(client, code)
    denied = answer.get("isError", False) and "SESSION_LOCKED" in answer["content"][0]["text"]
    print(json.dumps(dict(locked=True, windowQueryDenied=denied)), flush=True)
    return denied


def check(client_type, select_fixture, bundle, root, app, lock, pid):
    first = root / "member-a-turn-1"
    with connection(client_type, bundle, first) as client:
        select_fixture(client, app)
        if lock:
            return lock_test(client)
        # Only return two booleans to the probe, no application inventory.
        print(
            client.run(
                """
            {
              const apps=await cua.listApps();
              inspect(JSON.stringify({fixtureListed: apps.some(a=>String(a.pid)==="PID"),
                otherAppsVisible: apps.some(a=>String(a.pid)!=="PID")}));
            }
        """.replace("PID", str(pid))
            ).strip()
        )
        marker = secrets.token_hex(16)
        client.run('inspect("' + marker + '")')
        result = query(
            client,
            """
            {
              const windows=(await c6App.getWindows()).filter(w=>w.isOnScreen && w.title==="C6 Copy");
              if(windows.length!==1) throw new Error("fixture");
              inspect(await (await c6App.getWindow(windows[0].windowId)).getScreenshot())
            }
        """,
        )
        image = next(
            base64.b64decode(b["data"], validate=True) for b in result["content"] if b["type"] == "image"
        )
        client.call("cua_reset")
        same = query(client, "await cua.getApp(" + json.dumps(str(app)) + "); inspect('ok')")
        stale = same.get("isError") and "STALE_APP" in same["content"][0]["text"]
        if stale:
            same = query(
                client,
                'inspect((await (await cua.getApp("'
                + str(pid)
                + '")).getWindows()).some(w=>w.isOnScreen))',
            )
        print(
            json.dumps(
                dict(
                    stalePath=bool(stale),
                    resetRetainedConsent=not same.get("isError") and client.questions == 1,
                    questions=client.questions,
                )
            )
        )
        if same.get("isError"):
            print(json.dumps(dict(resetResult="unconfirmed")))
    evidence = dict(
        rawImage=False,
        encodedImage=False,
        plainMarker=False,
        compressed=0,
        decoded=0,
        compressedMarker=False,
        homeImage=False,
    )
    try:
        from compression import zstd
    except ImportError:
        zstd = None
    for path in first.rglob("*"):
        if path.is_symlink() or not path.is_file() or path.stat().st_size > 16 << 20:
            continue
        data = path.read_bytes()
        evidence["rawImage"] |= image in data
        evidence["encodedImage"] |= base64.b64encode(image) in data
        evidence["plainMarker"] |= marker.encode() in data
        if image in data and first / "home" in path.parents:
            evidence["homeImage"] = True
        if path.suffix == ".zst" or data.startswith(bytes.fromhex("28b52ffd")):
            evidence["compressed"] += 1
            if zstd:
                try:
                    with zstd.open(path, "rb") as f:
                        chunk = f.read(16 << 20)
                        evidence["decoded"] += 1
                        evidence["compressedMarker"] |= marker.encode() in chunk
                except (zstd.ZstdError, EOFError):
                    pass
    print(json.dumps(dict(afterClose=evidence)))
    if client.proc.poll() is None or not client.proc.stdin.closed:
        raise RuntimeError("revoked transport still open")
    try:
        client.run("inspect(await c6App.getWindows())")
    except (ValueError, BrokenPipeError):
        print(json.dumps(dict(revokedConnectionRejected=True)))
    else:
        raise RuntimeError("old connection still accepted calls")
    passed = not same.get("isError") and client.questions == 1
    for case in ("reconnect", "member-b", "member-a-turn-2"):
        with connection(
            client_type, bundle, root / case, first / "home" if case == "reconnect" else None
        ) as fresh:
            denied = permission(fresh, app, case)
            if not denied:
                passed = False
    # Revocation while the user-authorized connection has an in-flight input.
    with connection(client_type, bundle, root / "revoke") as active:
        select_fixture(active, app)
        result = check_stop(active, root / "revoke/work", "eof", root / "receipt.json")
        passed = expected(result) and passed
    with connection(client_type, bundle, root / "post-revoke") as fresh:
        return permission(fresh, app, "post-revoke") and passed
