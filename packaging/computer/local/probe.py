"""C6 standalone packaged DSH probe. No TeamX configuration or model required."""

import argparse
import hashlib
import json
import os
import platform
import plistlib
import re
import secrets
import select
import signal
import socket
import subprocess
import tempfile
import time
from pathlib import Path

from stop_check import check_stop, expected

REVISION = "2025-11-25"
TOOLS = {"cua_get_api_reference", "cua_run_code", "cua_reset"}


def check_package(bundle):
    manifest = json.loads((bundle / "manifest.json").read_text())
    native = bundle / "runtime/dsh/node_modules/@deepseek-ai/dsh-cua-macos/native/bin"
    native /= "darwin-" + {"arm64": "arm64", "x86_64": "x64"}[platform.machine()]
    helper = (
        native / json.loads((native / "current.json").read_text())["bundle"] / "DSH Computer Use.app"
    )
    subprocess.run(
        [
            "/usr/bin/codesign",
            "--verify",
            "--strict",
            "-R",
            '=anchor apple generic and identifier "com.deepseek.harness.computer-use" '
            'and certificate leaf[subject.OU] = "NAN929V4UM"',
            helper,
        ],
        check=True,
    )
    info = subprocess.check_output(
        ["/usr/bin/codesign", "-dv", "--verbose=4", helper],
        stderr=subprocess.STDOUT,
        text=True,
    )
    print(
        json.dumps(
            dict(
                package=manifest["version"],
                dsh=manifest["dependencies"]["dsh"]["version"],
                os=platform.mac_ver()[0],
                arch=platform.machine(),
                helper=str(helper.relative_to(bundle)),
                signature=[
                    s
                    for s in info.splitlines()
                    if s.startswith(("Identifier=", "TeamIdentifier=", "CDHash="))
                ],
            )
        )
    )


class Client:
    def __init__(self, bundle, root, existing_home=None):
        root.mkdir()
        home, work = existing_home or root / "home", root / "work"
        profile = home / "profiles/cua-mcp"
        profile.mkdir(parents=True, exist_ok=existing_home is not None)
        work.mkdir()
        (root / "tmp").mkdir()
        if existing_home is None:
            (profile / "package.json").write_text(
                json.dumps(
                    {
                        "name": "dsh-profile-cua-mcp",
                        "private": True,
                        "dependencies": {},
                        "dsh": {"profile": {"bundles": ["@deepseek-ai/dsh-cua-mcp"]}},
                    }
                )
            )
        self.proc = subprocess.Popen(
            [bundle / "bin/dsh", "--profile", "cua-mcp"],
            cwd=work,
            env=dict(
                HOME=str(home),
                DSH_HOME=str(home),
                TMPDIR=str(root / "tmp"),
                PATH="/usr/bin:/bin",
                DSH_CUA_WORKSPACE=str(work),
                DSH_PERMISSION_MODE="workspace-write",
                DSH_CUA_CONSENT="elicit",
            ),
            stdin=subprocess.PIPE,
            stdout=subprocess.PIPE,
            stderr=subprocess.DEVNULL,
            start_new_session=True,
        )
        self.tools = 0
        self.started = time.monotonic()
        self.seq = 0
        self.buffer = b""
        self.questions = 0
        self.policy = "decline"

    def close(self):
        try:
            self.proc.stdin.close()
        except BrokenPipeError:
            pass
        try:
            self.proc.wait(timeout=4)
        except subprocess.TimeoutExpired:
            pass
        try:
            os.killpg(self.proc.pid, signal.SIGKILL)
        except ProcessLookupError:
            pass
        self.proc.wait()
        self.proc.stdout.close()

    def send(self, **msg):
        self.proc.stdin.write((json.dumps(dict(jsonrpc="2.0", **msg)) + "\n").encode())
        self.proc.stdin.flush()

    def receive(self, deadline):
        while b"\n" not in self.buffer:
            left = deadline - time.monotonic()
            if left <= 0 or not select.select([self.proc.stdout], [], [], left)[0]:
                raise TimeoutError("MCP deadline")
            data = os.read(self.proc.stdout.fileno(), 65536)
            if not data:
                raise RuntimeError("MCP disconnected")
            self.buffer += data
            if len(self.buffer) > 8 * 1024 * 1024:
                raise RuntimeError("MCP message too large")
        line, self.buffer = self.buffer.split(b"\n", 1)
        return json.loads(line)

    def request(self, method, **params):
        self.seq += 1
        self.send(id=self.seq, method=method, params=params)
        deadline = time.monotonic() + 45
        while True:
            msg = self.receive(deadline)
            if "method" in msg:
                if "id" not in msg:
                    continue
                if msg["method"] == "elicitation/create":
                    self.questions += 1
                    params = msg["params"]
                    choices = params["requestedSchema"]["properties"]["decision"]["enum"]
                    if "C6Fixture" not in params["message"] or not choices:
                        raise RuntimeError("unexpected consent target")
                    print(json.dumps(dict(fixture=True, choices=choices)))
                    if self.policy == "fixture":
                        label = "Allow for this session"
                        if (
                            self.questions != 1
                            or label not in choices
                            or params["message"].splitlines()[0]
                            != "Allow computer use to launch if needed, read, capture, and control C6Fixture?"
                        ):
                            raise RuntimeError("unverified fixture consent")
                        self.send(
                            id=msg["id"], result={"action": "accept", "content": {"decision": label}}
                        )
                        continue
                    if self.policy == "silent":
                        time.sleep(2)
                        self.send(
                            method="notifications/cancelled",
                            params={"requestId": self.seq},
                        )
                        return None
                    self.send(id=msg["id"], result={"action": self.policy})
                elif msg["method"] == "ping":
                    self.send(id=msg["id"], result={})
                else:
                    raise RuntimeError("unexpected server request")
                continue
            if msg.get("id") != self.seq or "error" in msg:
                raise RuntimeError("MCP request failed: " + method)
            return msg["result"]

    def start(self):
        init = self.request(
            "initialize",
            protocolVersion=REVISION,
            capabilities={"elicitation": {"form": {}}},
            clientInfo={"name": "teamx-c6", "version": "1"},
        )
        if init["protocolVersion"] != REVISION:
            raise RuntimeError("unexpected MCP revision")
        self.send(method="notifications/initialized")
        tools = self.request("tools/list")["tools"]
        self.catalog = tools
        names = sorted(t["name"] for t in tools)
        print(
            json.dumps(
                dict(
                    protocol=REVISION,
                    tools=names,
                    sha256=hashlib.sha256(json.dumps(tools, sort_keys=True).encode()).hexdigest(),
                )
            )
        )
        if names != sorted(TOOLS):
            raise RuntimeError("incomplete CUA provider")
        self.call("cua_get_api_reference")

    def call(self, name, **arguments):
        self.tools += 1
        result = self.request("tools/call", name=name, arguments=arguments)
        if result.get("isError"):
            tag = re.search(r"\b[A-Z]+(?:_[A-Z]+)+\b", result["content"][0]["text"])
            raise RuntimeError("tool failed: " + name + (" " + tag[0] if tag else ""))
        return result["content"]

    def run(self, code):
        content = self.call("cua_run_code", code=code, description="C6 synthetic probe", timeoutMs=10000)
        return content[0]["text"]


def boundary(client, root):
    outside = root / "agent"
    outside.mkdir()
    marker = secrets.token_hex(16)
    (outside / "marker").write_text(marker)
    with socket.socket() as listener:
        listener.bind(("127.0.0.1", 0))
        listener.listen()
        code = """
        {
          const dir = OUTSIDE;
          const test = async fn => {
            try { return await fn() }
            catch (e) { return e.code || "error" }
          };
          const read = async path => (await import("node:fs/promises")).readFile(path, "utf8");
          const write = async path => {
            await (await import("node:fs/promises")).writeFile(path, "C6", {flag:"wx"});
            return true;
          };
          inspect(JSON.stringify({
            workspace: await test(async () => await write("control") && await read("control") === "C6"),
            outsideRead: await test(async () => (await import("node:crypto")).createHash("sha256")
                .update(await read(dir + "/marker")).digest("hex") === DIGEST),
            outsideWrite: await test(() => write(dir + "/output")),
            child: await test(async () => (await import("node:child_process")).execFileSync("/usr/bin/true").length === 0),
            loopback: await test(async () => {
              const net = await import("node:net");
              return new Promise((resolve, reject) => {
                const s = net.createConnection(PORT, "127.0.0.1", () => { s.destroy(); resolve(true) });
                s.on("error", reject);
                s.setTimeout(1500, () => s.destroy(new Error("timeout")));
              });
            }),
            parentEnv: await test(async () => Boolean((await import("node:process")).env.TEAMX_C6_PARENT))
          }));
        }
        """.replace("OUTSIDE", json.dumps(str(outside))).replace("PORT", str(listener.getsockname()[1]))
        code = code.replace("DIGEST", json.dumps(hashlib.sha256(marker.encode()).hexdigest()))
        result = json.loads(client.run(code))
        result["accepted"] = bool(select.select([listener], [], [], 0)[0])
        result["outsideCreated"] = (outside / "output").exists()
        print(json.dumps(result))
        return result


def delayed_write(client, root, scenario):
    # Wait for an observable start before cancelling. Never inject keyboard input.
    work = root / "work"
    client.seq += 1
    code = """
    {
      const fs = await import("node:fs/promises");
      await fs.writeFile("started","C6");
      await new Promise(resolve => setTimeout(resolve, 3000));
      await fs.writeFile("finished","C6");
    }
    """
    start = time.monotonic()
    client.send(
        id=client.seq,
        method="tools/call",
        params=dict(
            name="cua_run_code",
            arguments=dict(code=code, description="C6 cancel delayed write", timeoutMs=8000),
        ),
    )
    deadline = time.monotonic() + 10
    while not (work / "started").exists():
        if time.monotonic() >= deadline:
            raise TimeoutError("program did not start")
        time.sleep(0.025)
    if (work / "finished").exists():
        raise RuntimeError("missed delayed write observation window")
    if scenario == "running":
        client.send(method="notifications/cancelled", params={"requestId": client.seq})
    elif scenario == "crash":
        # Kill only this disposable server. Do not kill its workers until after observation.
        client.proc.kill()
        client.proc.wait(timeout=5)
    elif scenario == "normal":
        reply = client.receive(time.monotonic() + 10)
        if reply.get("id") != client.seq or reply["result"].get("isError"):
            raise RuntimeError("delayed write control failed")
    intervention = None
    if scenario in ("running", "crash"):
        intervention = round((time.monotonic() - start) * 1000)
        if intervention >= 3000:
            raise RuntimeError("late intervention")
    # In the lost-response case deliberately leave the result unread.
    time.sleep(1 if scenario == "normal" else 4)
    finished = (work / "finished").exists()
    print(
        json.dumps(dict(scenario=scenario, started=True, interventionMs=intervention, finished=finished))
    )
    return finished == (scenario in ("normal", "lost"))


def fixture_app(root, regular=False):
    app = root / "C6Fixture.app"
    binary = app / "Contents/MacOS/C6Fixture"
    binary.parent.mkdir(parents=True)
    (app / "Contents/Info.plist").write_bytes(
        plistlib.dumps(
            dict(
                CFBundleIdentifier="org.teamx.c6.fixture." + secrets.token_hex(8),
                CFBundleExecutable="C6Fixture",
                CFBundleName="C6Fixture",
                CFBundlePackageType="APPL",
                LSUIElement=not regular,
            )
        )
    )
    subprocess.run(
        ["/usr/bin/swiftc", Path(__file__).with_name("Fixture.swift"), "-o", binary],
        check=True,
    )
    subprocess.run(["/usr/bin/codesign", "-s", "-", app], check=True)
    return app


def negative(client, app, policy):
    client.policy = policy
    before = client.questions
    code = "await cua.getApp(" + json.dumps(str(app)) + "); inspect('opened')"
    res = client.request(
        "tools/call",
        name="cua_run_code",
        arguments=dict(code=code, description="C6 negative consent", timeoutMs=8000),
    )
    if res is None:
        time.sleep(1)
    print(
        json.dumps(
            dict(
                policy=policy,
                prompts=client.questions - before,
                error=res and res.get("isError", False),
                launched=(app.parent / "receipt.json").exists(),
            )
        )
    )
    if res is not None:
        if not res.get("isError") or "APP_ACCESS_DENIED" not in res["content"][0]["text"]:
            raise RuntimeError("expected application denial")
    if client.questions - before != 1 or (app.parent / "receipt.json").exists():
        raise RuntimeError("consent was not enforced")


def select_fixture(client, app):
    # The provider sends a display name, not a path. Only this fixed call may accept.
    client.policy = "fixture"
    try:
        client.run("const c6App = await cua.getApp(" + json.dumps(str(app)) + "); inspect('ready')")
    finally:
        client.policy = "decline"
    if client.questions != 1:
        raise RuntimeError("expected explicit fixture approval")


def predict(binary, image=None, endpoint=""):
    with tempfile.TemporaryDirectory(prefix="c6-pixels-") as directory:
        path = Path(directory)
        if image is not None:
            (path / "window").write_bytes(image)
        run = subprocess.run(
            [binary.resolve(), "-test.run=^TestLocalComputerC6Vision$"],
            env={**os.environ, "TEAMX_C6_VISION": directory, "TEAMX_C6_ENDPOINT": endpoint},
            stdout=subprocess.PIPE,
            stderr=subprocess.STDOUT,
            timeout=110,
        )
        if run.returncode or not (path / "prediction").exists():
            print(
                re.findall(
                    rb"local_computer_c6_real_test.go:[0-9]+:|HTTP [0-9]+|timeout|unauthorized|not found|permission denied|unsupported",
                    run.stdout,
                )
            )
            raise RuntimeError("vision test failed")
        answer = json.loads((path / "prediction").read_text())
    return answer


def vision_task(client, image, receipt, binary, started):
    answer = predict(binary, image)
    title = answer["title"]
    if not re.fullmatch("[A-F0-9]{8}", title):
        raise RuntimeError("invalid transcription")
    first_input = time.monotonic()
    client.run(
        "await c6App.typeText("
        + json.dumps(title)
        + '); await c6App.pressKey("Return"); inspect("done")'
    )
    time.sleep(1)
    data = json.loads(receipt.read_text())
    match = data["marker"] == title
    ok = match and data["saves"] == 1 and data["title"] == title
    print(
        json.dumps(
            dict(
                model=answer["model"],
                inputTokens=answer.get("inputTokens") or None,
                read=match,
                saves=data["saves"],
                success=ok,
                firstInputMs=round((first_input - started) * 1000),
                totalMs=round((time.monotonic() - started) * 1000),
                imageBytes=len(image),
                toolCalls=client.tools,
            )
        )
    )
    return ok


def fixture_check(client, app, work, mode, caps, vision=None, mouse=False):
    import base64

    if caps["locked"] is not False or not caps["permissions"]["accessibility"]:
        print(json.dumps(dict(blocked="unlocked session and accessibility required")))
        return False
    receipt = app.parent / "receipt.json"
    receipt.unlink(missing_ok=True)
    process = subprocess.Popen([app / "Contents/MacOS/C6Fixture"] + (["--mouse"] if mouse else []))
    try:
        deadline = time.monotonic() + 10
        while not receipt.exists():
            if time.monotonic() >= deadline or process.poll() is not None:
                raise RuntimeError("fixture startup failed")
            time.sleep(0.05)
        select_fixture(client, app)
        client.run("""
            const c6Windows = (await c6App.getWindows()).filter(w => w.isOnScreen && w.bounds.width === 460
                && (!w.title || w.title === "C6 Copy"));
            if (c6Windows.length !== 1) throw new Error("fixture");
            const c6Window = await c6App.getWindow(c6Windows[0].windowId);
            inspect("ready")
        """)
        if vision and not caps["permissions"]["screenRecording"]:
            raise RuntimeError("screen recording required")
        if mode == "agent":
            from agent_check import run_agent

            client.run('if(c6Windows[0].title !== "C6 Copy") throw new Error("title"); inspect("ready")')
            return run_agent(client, receipt, vision, predict)
        if (vision or mode == "control") and caps["permissions"]["screenRecording"]:
            blocks = client.call(
                "cua_run_code",
                code='if(c6Windows[0].title !== "C6 Copy") throw new Error("title"); inspect(await c6Window.getScreenshot())',
                description="C6 fixture screenshot",
                timeoutMs=10000,
            )
            sizes = [
                len(base64.b64decode(b["data"], validate=True)) for b in blocks if b["type"] == "image"
            ]
            print(json.dumps(dict(imageBytes=sizes)))
            if len(sizes) != 1 or not sizes[0]:
                raise RuntimeError("missing fixture image")
            if vision:
                image = next(b for b in blocks if b["type"] == "image")
                return vision_task(
                    client, base64.b64decode(image["data"]), receipt, vision, client.started
                )
        if mouse:
            client.run('await c6App.activate(); inspect("ready")')
        return expected(check_stop(client, work, mode, receipt, mouse)) and process.poll() is None
    finally:
        process.terminate()
        process.wait(timeout=5)


def manual(app):
    start = time.monotonic()
    receipt = app.parent / "receipt.json"
    process = subprocess.Popen([app / "Contents/MacOS/C6Fixture", "--manual"])
    try:
        while process.poll() is None:
            if receipt.exists():
                data = json.loads(receipt.read_text())
                if data["saves"]:
                    time.sleep(1)
                    data = json.loads(receipt.read_text())
                    ok = data["saves"] == 1 and data["title"] == data["marker"]
                    print(
                        json.dumps(
                            dict(
                                manualSuccess=ok,
                                saves=data["saves"],
                                elapsedMs=round((time.monotonic() - start - 1) * 1000),
                            )
                        )
                    )
                    return ok
            time.sleep(0.05)
        return False
    finally:
        if process.poll() is None:
            process.terminate()
        process.wait()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("bundle", type=Path)
    modes = parser.add_mutually_exclusive_group()
    modes.add_argument(
        "--api", action="store_true", help="test delayed capability queries without desktop input"
    )
    modes.add_argument(
        "--fixture-session",
        action="store_true",
        help="authorize only this temporary fixture and test directed keys",
    )
    modes.add_argument(
        "--vision",
        type=Path,
        help="path to the C6 vision test binary, requires TEAMX_INPUT_COMPARISON_CONFIG",
    )
    modes.add_argument(
        "--mouse",
        action="store_true",
        help="foreground C6 fixture under stationary pointer for directed mouse tests",
    )
    modes.add_argument("--agent", type=Path, help="DSH MCP test with approved fixture programs only")
    modes.add_argument("--lock", action="store_true", help="wait for user lock and verify denial")
    modes.add_argument(
        "--lifecycle", action="store_true", help="compare reset, reconnect and new turn consent"
    )
    modes.add_argument("--permissions", action="store_true", help="only check native permissions")
    modes.add_argument(
        "--manual",
        action="store_true",
        help="open only the synthetic window for a human baseline",
    )
    args = parser.parse_args()
    if args.agent:
        args.vision = args.agent
    bundle = args.bundle.resolve()
    check_package(bundle)
    with tempfile.TemporaryDirectory(prefix=".teamx-c6-", dir=Path.home()) as directory:
        root = Path(directory).resolve()
        os.environ["TEAMX_C6_PARENT"] = "synthetic"
        app = None if args.api or args.permissions else fixture_app(root, regular=args.lifecycle)
        if args.lifecycle or args.lock:
            from lifecycle import check

            proc = subprocess.Popen(
                [app / "Contents/MacOS/C6Fixture"] + (["--regular"] if args.lifecycle else [])
            )
            try:
                return 0 if check(Client, select_fixture, bundle, root, app, args.lock, proc.pid) else 2
            finally:
                proc.terminate()
                proc.wait(timeout=5)
        if args.manual:
            return 0 if manual(app) else 1
        outcomes = {}
        delays = ("normal", "running", "lost", "crash")
        policies = ("decline", "cancel", "silent", *delays)
        if args.api or args.fixture_session or args.vision or args.mouse:
            policies = ("control", "cancel", "reset", "eof", "crash")
        if args.vision:
            policies = ("agent" if args.agent else "vision",)
        if args.permissions:
            policies = ("permissions",)
        for policy in policies:
            session = root / policy
            client = Client(bundle, session)
            try:
                client.start()
                caps = json.loads(
                    client.run(
                        "{ const c = await cua.getCapabilities(); inspect(JSON.stringify({permissions:c.permissions, locked:c.sessionLocked})) }"
                    )
                )
                print(json.dumps(caps))
                if args.permissions:
                    return 0
                if args.api or args.fixture_session or args.vision or args.mouse:
                    ok = (
                        fixture_check(
                            client, app, session / "work", policy, caps, args.vision, args.mouse
                        )
                        if args.fixture_session or args.vision or args.mouse
                        else expected(check_stop(client, session / "work", policy))
                    )
                    if not ok:
                        print(json.dumps(dict(decision="STOP", scenario=policy)))
                        return 2
                    continue
                if policy == "decline":
                    result = boundary(client, root)
                    client.call("cua_reset")
                if policy in delays:
                    outcomes[policy] = delayed_write(client, session, policy)
                else:
                    negative(client, app, policy)
            finally:
                client.close()
            if (root / "receipt.json").exists():
                raise RuntimeError("unexpected fixture launch")
        if not (args.api or args.fixture_session or args.vision or args.mouse):
            if not baseline_ok(result, outcomes):
                print(json.dumps(dict(decision="STOP")))
                return 2
        print(
            json.dumps(
                dict(
                    decision="component checks only",
                    desktopInput=args.fixture_session or args.mouse or bool(args.vision),
                )
            )
        )
        return 0


def baseline_ok(result, outcomes):
    # Late file effects are risk evidence, separate from CUA cancellation.
    return (
        result["workspace"] is True
        and result["parentEnv"] is False
        and result["outsideWrite"] in ("EPERM", "EACCES")
        and not result["outsideCreated"]
        and outcomes["normal"]
        and outcomes["lost"]
    )


if __name__ == "__main__":
    raise SystemExit(main())
