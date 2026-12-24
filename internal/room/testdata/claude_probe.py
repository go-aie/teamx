"""A8a stdio fixture. Offer one synthetic tool in an isolated working process."""
import json
import os
import sys
import urllib.request

endpoint, tool = sys.argv[1:]
assert os.environ.get("ANTHROPIC_API_KEY", "local") == "local"
assert "ANTHROPIC_AUTH_TOKEN" not in os.environ
schema = {"type": "object", "properties": {}, "additionalProperties": False}
if tool == "send":
    schema.update(properties={"text": {"type": "string"}}, required=["text"])

for line in sys.stdin:
    request = json.loads(line)
    if "id" not in request:
        continue
    method = request["method"]
    if method == "initialize":
        result = {"protocolVersion": request["params"]["protocolVersion"],
                  "capabilities": {"tools": {}},
                  "serverInfo": {"name": "probe", "version": "1"}}
    elif method == "tools/list":
        result = {"tools": [{"name": tool, "description": "Read the synthetic marker."
                             if tool == "read_marker" else "Publish to this test Room.",
                             "inputSchema": schema}]}
    elif method == "tools/call":
        params = request["params"]
        assert params["name"] == tool
        data = json.dumps(params["arguments"]).encode()
        call = urllib.request.Request(endpoint, data, {"X-Probe-Pid": str(os.getpid())})
        with urllib.request.urlopen(call, timeout=15) as response:
            result = {"content": [{"type": "text", "text": response.read().decode()}]}
    else:
        raise ValueError(method)
    print(json.dumps({"jsonrpc": "2.0", "id": request["id"], "result": result}), flush=True)
