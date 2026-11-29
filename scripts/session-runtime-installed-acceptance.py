#!/usr/bin/env python3
"""Bounded HTTP acceptance for the disposable stage 3 installed instance.

Use with TestSessionRuntimeInstalledUsers and the procedure in
docs/implementation/session-runtime-s3.zh.md. Never run against a live Home.
Authentication identities are synthetic; model, SRT and service are real.
"""
import argparse
import hashlib
import json
import os
from pathlib import Path
import secrets
import time
import urllib.error
import urllib.request


BASE = Path("/acceptance")
ORIGIN = "https://runtime-acceptance.example"
ENDPOINT = "http://127.0.0.1:18098"


def save(name, value):
    path = BASE / name
    temp = path.with_suffix(".pending")
    with open(temp, "w", encoding="utf-8") as stream:
        json.dump(value, stream, indent=2)
        stream.write("\n")
        stream.flush()
        os.fsync(stream.fileno())
    os.replace(temp, path)


def read(name):
    return json.loads((BASE / name).read_text())


def request(owner, path, body=None, expected=(200,)):
    raw = None if body is None else json.dumps(body).encode()
    req = urllib.request.Request(ENDPOINT + path, data=raw, headers={
        "Host": "runtime-acceptance.example", "X-Forwarded-Proto": "https",
        "Origin": ORIGIN, "Cookie": owner["Cookie"],
        "Content-Type": "application/json"})
    try:
        response = urllib.request.urlopen(req, timeout=30)
    except urllib.error.HTTPError as error:
        response = error
    with response:
        data = response.read(2 << 20)
        assert response.code in expected, (path, response.code, data.decode()[:1500])
        return json.loads(data) if data else {}


def until(work, timeout=240):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        value = work()
        if value:
            return value
        time.sleep(0.5)
    raise TimeoutError("bounded installed acceptance wait expired")


def api(owner, path, body=None, expected=(200,)):
    return request(owner, "/s/" + owner["SpaceID"] + path, body, expected)


def caller(owner):
    return {"kind": "human", "id": owner["UserID"]}


def catalog(owner):
    return api(owner, "/v1/rooms", expected=(200, 409, 503))


def ready_catalog(owner):
    view = catalog(owner)
    return view if view.get("service_epoch") and not view.get("busy") else None


def open_room(owner, room):
    view = until(lambda: ready_catalog(owner))
    result = api(owner, "/v1/rooms/open", {
        **room, "caller": caller(owner), "service_epoch": view["service_epoch"],
        "open_id": secrets.token_hex(16)}, (200, 202))
    def opened():
        for item in catalog(owner).get("rooms", []):
            if item["room_id"] == room["room_id"] and item.get("service") and not item.get("busy"):
                return item["service"]
        return None
    return result.get("service") or until(opened)


def member_request(owner, service, path, extra=None):
    return api(owner, path, {**service, "caller": caller(owner), **(extra or {})})


def send_once(owner, service, text, phase, state, continue_accepted=False):
    # Persist intent first. An interrupted or failed request needs inspection,
    # never automatic replay of a model/business prompt.
    key = owner["Name"] + ":" + phase
    if key in state.setdefault("attempts", {}):
        attempt = state["attempts"][key]
        assert continue_accepted and attempt["status"] in ("posted", "answered"), "inspect the prior attempt before continuing"
        posted = attempt["receipt"]
    else:
        state["attempts"][key] = {"status": "dispatching", "client_message_id": secrets.token_hex(16)}
        save("state.json", state)
        posted = member_request(owner, service, "/v1/send", {
            "client_message_id": state["attempts"][key]["client_message_id"], "text": text})
        state["attempts"][key].update(status="posted", receipt=posted)
        save("state.json", state)
    def answer():
        page = member_request(owner, service, "/v1/read", {"mode": "all"})
        rows = [m for m in page["messages"] if m["seq"] > posted["seq"] and m["author"]["kind"] == "agent" and m.get("text")]
        return rows[-1] if rows else None
    result = until(answer)

    def completed():
        # A published message precedes ACP end_turn and the durable checkpoint.
        # Maintenance must wait for this exact input's terminal turn as well.
        agents = Path(owner["Home"]) / "data/rooms" / service["room_id"] / "agents"
        for path in agents.glob("*/agent.json"):
            turn = json.loads(path.read_text()).get("turn") or {}
            if turn.get("snapshot_seq", 0) < posted["seq"]:
                continue
            if turn.get("status") in ("failed", "interrupted"):
                raise RuntimeError("accepted test input did not complete: " + turn["status"])
            if turn.get("status") == "completed":
                return True
        return False

    until(completed)
    state["attempts"][key].update(status="answered", answer_seq=result["seq"])
    save("state.json", state)
    return result


def snapshot(owner, room):
    agent_dirs = list((Path(owner["Home"]) / "data/rooms" / room["room_id"] / "agents").iterdir())
    assert len(agent_dirs) == 1
    directory = agent_dirs[0]
    reference = json.loads((directory / "session.json").read_text())
    generation = reference["directory"]
    backend = json.loads((directory / generation / "backend.json").read_text())
    model = directory / (generation + ".model.json")
    agent = json.loads((directory / "agent.json").read_text())
    scheduling = json.loads((directory / "collaboration.json").read_text())
    return {"generation": generation, "session_id": backend["sessionId"],
            "stopped": backend.get("stopped", False), "execution": backend.get("execution"),
            "model_sha256": hashlib.sha256(model.read_bytes()).hexdigest(),
            "turn_number": agent["turn_number"], "used": scheduling["used"],
            "reference": reference}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("stage", choices=["remember", "recall", "verify", "snapshot"])
    parser.add_argument("--label", default="")
    parser.add_argument("--continue-accepted", action="store_true", help="only observe a recorded accepted message; never replay a dispatch")
    args = parser.parse_args()
    os.umask(0o077)
    assert Path("/.dockerenv").exists()
    assert (BASE / "allow-installed-fixture").read_text() == "session-runtime-stage3\n"
    registration = json.loads(Path("/opt/teamx/service.json").read_text())
    assert registration["home"] == "/var/lib/teamx"
    owners = read("owners.json")
    assert len(owners) == 2 and owners[0]["UserID"] != owners[1]["UserID"]
    state = read("state.json") if (BASE / "state.json").exists() else {"rooms": {}, "markers": {}}
    if args.stage == "snapshot":
        result = {o["Name"]: snapshot(o, state["rooms"][o["Name"]]) for o in owners}
        save((args.label or "snapshot") + ".json", result)
        print(json.dumps({"status": "passed", "stage": "snapshot", "label": args.label}))
        return
    for owner in owners:
        identity = request(owner, "/v1/access/session")
        assert identity["user_id"] == owner["UserID"]
        other = next(o for o in owners if o != owner)
        request(owner, "/s/" + other["SpaceID"] + "/v1/rooms", expected=(403,))
        if args.stage == "remember" and owner["Name"] not in state["rooms"]:
            setup = api(owner, "/v1/setup")
            params = read("input.json")["Entry"]
            allowed = ["protocol", "base_url", "model_id", "input_modalities", "context_window", "max_tokens", "reasoning_effort", "compat"]
            api(owner, "/v1/setup/model", {**{k: params[k] for k in allowed if k in params},
                "api_key": read("input.json")["Key"], "runtime_epoch": setup["runtime_epoch"],
                "expected_version": setup["version"], "request_id": secrets.token_hex(16)}, (200, 202))
            until(lambda: api(owner, "/v1/setup", expected=(200, 503)).get("setup_required") is False)
            view = until(lambda: ready_catalog(owner))
            room = api(owner, "/v1/rooms/create", {"service_epoch": view["service_epoch"], "caller": caller(owner),
                "is_direct": True, "agent_role_id": "assistant", "create_id": secrets.token_hex(16)})
            state["rooms"][owner["Name"]] = {k: room[k] for k in ["room_id", "room_instance"]}
            state["markers"][owner["Name"]] = "PRIVATE_" + secrets.token_hex(16)
            save("state.json", state)
        room = state["rooms"][owner["Name"]]
        service = open_room(owner, room)
        if args.stage == "remember":
            send_once(owner, service, "记住这次隔离验收的私有代码：" + state["markers"][owner["Name"]] + "。仅向本对话回复 MEMORIZED，不执行其他操作。", args.stage, state, args.continue_accepted)
        elif args.stage == "recall":
            answer = send_once(owner, service, "之前我请你记住的隔离验收代码是什么？仅回复原代码，不读取文件、不执行其他操作。", args.label or args.stage, state, args.continue_accepted)
            assert state["markers"][owner["Name"]] in answer["text"], "original memory answer differs"
            assert state["markers"][other["Name"]] not in answer["text"], "cross-owner data leak"
    save((args.label or args.stage) + "-report.json", {"status": "passed", "stage": args.stage,
         "owners": [{k: o[k] for k in ["Name", "UserID", "SpaceID"]} for o in owners],
         "http_cross_owner_denied": True, "authentication": "synthetic fixture"})
    print(json.dumps({"status": "passed", "stage": args.stage, "owners": len(owners)}))


if __name__ == "__main__":
    main()
