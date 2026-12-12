"""Expose the package's CUA tools through a single-use loopback MCP endpoint."""

import base64
import json
import re
import secrets
import threading
import time
from http.server import BaseHTTPRequestHandler, HTTPServer

OBSERVE = "inspect(await c6Window.getScreenshot())"
SAVE = re.compile(r'await c6App\.typeText\("([0-9A-F]{8})"\); await c6App\.pressKey\("Return"\)')


class FixtureTools:
    def __init__(self, client):
        self.client = client
        self.actions = []
        self.image_bytes = []
        self.title = None
        self.first_input = None
        self.denied = 0

    def call(self, params):
        name = params.get("name")
        args = params.get("arguments", {})
        code = args.get("code", "")
        if name == "cua_get_api_reference" and not args and not self.actions:
            self.actions.append("reference")
            return self.client.request("tools/call", name=name, arguments={})
        if (
            name == "cua_run_code"
            and isinstance(code, str)
            and set(args) <= {"code", "timeoutMs", "description"}
        ):
            match = SAVE.fullmatch(code)
            if code == OBSERVE and self.actions in (["reference"], ["reference", "observe", "save"]):
                self.actions.append("observe")
            elif match and self.actions == ["reference", "observe"] and len(self.image_bytes) == 1:
                self.title = match[1]
                self.actions.append("save")
                self.first_input = time.monotonic()
            else:
                return self.reject()
            result = self.client.request(
                "tools/call",
                name=name,
                arguments=dict(code=code, description="C6 " + self.actions[-1], timeoutMs=10000),
            )
            if not result.get("isError") and code == OBSERVE:
                for block in result["content"]:
                    if block["type"] == "image":
                        self.image_bytes.append(len(base64.b64decode(block["data"], validate=True)))
            return result
        return self.reject()

    def reject(self):
        self.denied += 1
        return {
            "isError": True,
            "content": [
                {
                    "type": "text",
                    "text": "Only the exact approved fixture steps are allowed. Never repeat input.",
                }
            ],
        }


def run_agent(client, receipt, binary, predict):
    tools = FixtureTools(client)
    path = "/" + secrets.token_hex(32)

    class Handler(BaseHTTPRequestHandler):
        def log_message(self, *args):
            pass

        def do_POST(self):
            size = int(self.headers.get("Content-Length", "0"))
            if self.path != path or not 0 < size <= 131072:
                self.send_error(404)
                return
            req = json.loads(self.rfile.read(size))
            method = req.get("method")
            if "id" not in req:
                self.send_response(202)
                self.end_headers()
                return
            reply = dict(jsonrpc="2.0", id=req["id"])
            if method == "initialize":
                reply["result"] = dict(
                    protocolVersion=req["params"]["protocolVersion"],
                    capabilities={"tools": {}},
                    serverInfo=dict(name="c6", version="1"),
                )
            elif method == "tools/list":
                reply["result"] = {"tools": client.catalog}
            elif method == "tools/call":
                reply["result"] = tools.call(req["params"])
            elif method == "ping":
                reply["result"] = {}
            else:
                reply["error"] = dict(code=-32601, message="unsupported")
            raw = json.dumps(reply).encode()
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(raw)))
            self.end_headers()
            self.wfile.write(raw)

    with HTTPServer(("127.0.0.1", 0), Handler) as server:
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        try:
            answer = predict(binary, endpoint=f"http://127.0.0.1:{server.server_port}{path}")
        finally:
            server.shutdown()
            thread.join()
            print(
                json.dumps(
                    dict(actions=tools.actions, denied=tools.denied, imageBytes=tools.image_bytes)
                )
            )
    data = json.loads(receipt.read_text())
    ok = (
        tools.actions == ["reference", "observe", "save", "observe"]
        and len(tools.image_bytes) == 2
        and all(tools.image_bytes)
        and answer["imageParts"] >= 2
        and answer["toolEvents"] > 0
        and data["marker"] == tools.title == data["title"] == answer["title"]
        and data["saves"] == 1
    )
    print(
        json.dumps(
            dict(
                success=ok,
                correctTitle=data["title"] == data["marker"],
                validReply=bool(answer["title"]),
                toolEvents=answer["toolEvents"],
                model=answer["model"],
                saves=data["saves"],
                inputTokens=answer["inputTokens"],
                imageParts=answer["imageParts"],
                firstInputMs=round((tools.first_input - client.started) * 1000)
                if tools.first_input
                else None,
                totalMs=round((time.monotonic() - client.started) * 1000),
            )
        )
    )
    return ok
