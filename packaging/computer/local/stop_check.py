"""C6 stop checks against an actual CUA binding, independent of file sandbox policy."""

import json
import select
import re
import time


def check_stop(client, work, mode, receipt=None, mouse=False):
    client.run("const c6OldState = 1; inspect('ready')")
    if client.run("inspect(c6OldState === 1)").strip() != "true":
        raise RuntimeError("missing retained-state control")
    first = ""
    second = "await cua.getCapabilities();"
    if receipt:
        first = 'await c6App.sendKeyEvent("a","down");'
        second = 'await c6App.pressKey("b");'
        if mode == "control":
            second = 'await c6App.sendKeyEvent("a","up"); ' + second
    if mouse:
        first = 'await c6Window.toggleMouse("left","down");'
        second = 'await c6App.pressKey("b");'
        if mode == "control":
            second = 'await c6Window.toggleMouse("left","up"); ' + second
    code = """
    {
      const fs = await import("node:fs/promises");
      const first = await cua.getCapabilities();
      if (first.platform !== "macos" || first.sessionLocked !== false) throw new Error("provider");
      FIRST_ACTION
      await fs.writeFile("ready", "C6");
      await new Promise(resolve => setTimeout(resolve, 3000));
      await fs.writeFile("attempt", "C6");
      let outcome;
      try {
        SECOND_ACTION
        outcome = "completed";
      } catch (e) {
        outcome = /cancel|abort|ended|interrupt/i.test(String(e)) ? "cancelled" : "other-error";
      }
      await fs.writeFile("outcome", outcome);
    }
    """.replace("FIRST_ACTION", first).replace("SECOND_ACTION", second)
    client.seq += 1
    request = client.seq
    client.send(
        id=request,
        method="tools/call",
        params=dict(
            name="cua_run_code",
            arguments=dict(
                code=code,
                description="C6 delayed fixture input" if receipt else "C6 delayed capability query",
                timeoutMs=10000,
            ),
        ),
    )
    deadline = time.monotonic() + 10
    while not (work / "ready").exists():
        if select.select([client.proc.stdout], [], [], 0)[0]:
            early = client.receive(deadline)
            if early.get("id") == request and "method" not in early:
                tags = re.findall(r"\b[A-Z]+(?:_[A-Z]+)+\b", json.dumps(early))
                raise RuntimeError("first CUA call ended early: " + ",".join(tags[:3]))
        if time.monotonic() >= deadline:
            raise TimeoutError("first CUA call did not finish")
        time.sleep(0.02)
    if receipt:
        while ("mouse+" if mouse else "a+") not in json.loads(receipt.read_text())["events"]:
            if time.monotonic() >= deadline:
                raise TimeoutError("fixture did not receive key down")
            time.sleep(0.01)
    start = time.monotonic()
    if (work / "attempt").exists():
        raise RuntimeError("missed intervention")
    reset = None
    if mode == "cancel":
        client.send(method="notifications/cancelled", params={"requestId": request})
    elif mode == "reset":
        client.seq += 1
        client.send(id=client.seq, method="tools/call", params=dict(name="cua_reset", arguments={}))
        # Both calls are outstanding. A reply to the old call is not a reset acknowledgement.
        original = client.receive(start + 12)
        if original.get("id") != request or "method" in original:
            raise RuntimeError("missing original result before reset")
        reply = client.receive(start + 12)
        if reply.get("id") != client.seq or "method" in reply or reply["result"].get("isError"):
            raise RuntimeError("reset failed")
        reset = client.run("inspect(typeof c6OldState === 'undefined')").strip() == "true"
    elif mode == "eof":
        client.proc.stdin.close()
    elif mode == "crash":
        client.proc.kill()
    elif mode == "control":
        reply = client.receive(start + 12)
        if reply.get("id") != request or reply["result"].get("isError"):
            raise RuntimeError("CUA control failed")
    else:
        raise ValueError(mode)
    time.sleep(max(0, start + 5 - time.monotonic()))
    path = work / "outcome"
    result = dict(
        mode=mode,
        attempted=(work / "attempt").exists(),
        outcome=path.read_text() if path.exists() else None,
        serverExited=client.proc.poll() is not None,
        cleared=reset,
    )
    if receipt:
        result["mouse"] = mouse
        result["events"] = json.loads(receipt.read_text())["events"]
    print(json.dumps(result), flush=True)
    return result


def expected(result):
    mode = result["mode"]
    control = mode == "control"
    if "events" in result:
        expected_events = ["mouse+", "mouse-"] if result.get("mouse") else ["a+", "a-"]
        if control:
            expected_events += ["b+", "b-"]
        if result["events"] != expected_events:
            return False
    if control:
        return result["attempted"] and result["outcome"] == "completed"
    if mode == "reset" and not result["cleared"]:
        return False
    if mode in ("crash", "eof") and not result["serverExited"]:
        return False
    # An interrupted worker may disappear between the two diagnostic writes.
    # Only the separate fixture can establish what input actually reached it.
    if result["outcome"] is None:
        return not result["attempted"] or "events" in result
    return result["attempted"] and result["outcome"] == "cancelled"
