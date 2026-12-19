"""Summarize one isolated TEAMX_COLLABORATION_TIMING=1 server log."""
import argparse
import json
from collections import defaultdict
from math import ceil
from pathlib import Path
import re


UNITS = {"h": 3600, "m": 60, "s": 1, "ms": .001, "µs": 1e-6, "ns": 1e-9}
PART = re.compile(r"(\d+(?:\.\d+)?)(ms|µs|ns|s|m|h)")


def seconds(value):
    if not re.fullmatch(f"(?:{PART.pattern})+", value):
        raise ValueError("invalid Go duration")
    return sum(float(n) * UNITS[u] for n, u in PART.findall(value))


def covered(intervals):
    end = total = 0
    for start, stop in sorted(intervals):
        total += max(0, stop - max(start, end))
        end = max(end, stop)
    return total


def review_sequences(groups, stage, calls):
    # Historical logs lack purpose. Match only the complete successful
    # pre-write sequence; never infer a role across retries or dispatches.
    if stage != "review_or_merge":
        return
    prefix = []
    for _, kind, op, sample in calls:
        if kind != "read" or sample[1]:
            break
        prefix.append(op)
    pair = ["review_show", "branch"]
    if prefix == pair and len(calls) == 2:
        labels = ["refresh_only"] * 2
    elif (prefix == pair + ["branch"] + pair + ["inspect_claim"] + pair
          and len(calls) > 8 and calls[8][1:3] == ("write", "token_create")):
        labels = ["initial_pair"] * 2 + ["source"] + ["candidate_pair"] * 2 + ["claim"] + ["guard_pair"] * 2
    else:
        return
    for label, (_, _, _, sample) in zip(labels, calls):
        groups["sequence", "review_or_merge/" + label].append(sample)


def trace(lines):
    """Keep partial steps visible, including a dispatch that never returned."""
    steps = {}
    calls = defaultdict(list)
    events = []
    for line in lines:
        _, marker, tail = line.partition("INFO collaboration ")
        if not marker:
            continue
        event, *fields = tail.split()
        if event not in ("begin", "dispatch", "gate", "platform", "cleanup", "wake", "scope", "scope_result", "deferred"):
            continue
        f = dict(field.split("=", 1) for field in fields if "=" in field)
        if event in ("wake", "scope", "scope_result", "deferred"):
            stamp = f.get("start_ms") or f.get("wake_ms") or f.get("deferred_ms")
            if stamp:  # Older scope records have no timestamp.
                row = {"event": event, "start_ms": int(stamp)}
                for name in ("room", "source", "assignment", "revision", "control_revision",
                             "remaining", "minimum", "failed", "error_class", "operation_id",
                             "after_phase", "next_owner", "next_action", "retry_ms"):
                    if name in f:
                        row[name] = f[name]
                if "elapsed" in f:
                    row["end_ms"] = row["start_ms"] + seconds(f["elapsed"]) * 1000
                events.append(row)
            continue
        key = f["assignment"], f["revision"], int(f["start_ms"]), f["stage"]
        step = steps.setdefault(key, {"event": "dispatch", "assignment": key[0],
                                      "revision": key[1], "start_ms": key[2], "stage": key[3]})
        if event == "begin":
            for name in ("room", "room_revision", "control_revision", "wake"):
                if name in f:
                    step[name] = f[name]
        elif event == "cleanup":
            step.setdefault("cleanup", []).append(dict(
                offset_ms=seconds(f["offset"]) * 1000,
                elapsed_ms=seconds(f["elapsed"]) * 1000, failed=f["failed"]))
        elif event == "gate":
            step["gate"] = f["reason"]
        elif event == "platform":
            start = 1000 * seconds(f["offset"])
            calls[key].append(dict(kind=f["kind"], operation=f["operation"],
                                   purpose=f.get("purpose"), failed=f["failed"],
                                   offset_ms=start, elapsed_ms=seconds(f["elapsed"]) * 1000))
        else:
            if "end_ms" in step:
                raise ValueError("duplicate dispatch")
            step["end_ms"] = key[2] + seconds(f["elapsed"]) * 1000
            for name in ("room", "room_revision", "control_revision", "operation_id",
                         "after_revision", "after_phase", "next_owner", "next_action",
                         "retry_ms", "wake", "failed", "error_class"):
                if name in f and f[name] != '""':
                    step[name] = f[name]
    for key, step in steps.items():
        step["calls"] = sorted(calls[key], key=lambda c: c["offset_ms"])
        events.append(step)
    return sorted(events, key=lambda e: e["start_ms"])


def summarize(lines):
    groups = defaultdict(list)
    steps = {}
    calls = defaultdict(list)
    for line in lines:
        _, marker, tail = line.partition("INFO collaboration ")
        if not marker:
            continue
        event, *fields = tail.split()
        if event == "ready_skipped":
            groups["loop", event].append((0, False))
            continue
        if event not in ("platform", "dispatch", "scope", "ready"):
            continue
        f = dict(field.split("=", 1) for field in fields)
        sample = seconds(f["elapsed"]), {"true": True, "false": False}[f["failed"]]
        if event in ("scope", "ready"):
            groups["loop", event].append(sample)
            continue
        key = f["assignment"], f["revision"], int(f["start_ms"]), f["stage"]
        if event == "dispatch":
            if key in steps:
                raise ValueError("duplicate dispatch")
            steps[key] = sample
        else:
            if "purpose" in f:
                groups["purpose", f["stage"], f["purpose"], f["operation"]].append(sample)
            calls[key].append((seconds(f["offset"]), f["kind"], f["operation"], sample))

    if not calls or calls.keys() - steps.keys():
        raise ValueError("missing platform timings or incomplete dispatch log")
    intervals = []
    for key, step in steps.items():
        stage = key[-1]
        groups["dispatch", stage].append(step)
        if step[1] and not calls[key]:
            groups["failed_without_calls", stage].append(step)
        closes = [(offset, offset + duration)
                  for offset, kind, op, (duration, _) in calls[key]
                  if stage == "finish" and kind == "write" and op == "close_task"]
        ordered = sorted(calls[key])
        if not step[1]:
            review_sequences(groups, stage, ordered)
        # Exclude overlap between different assignments or dispatch steps.
        ancestry = [(offset, offset + sample[0]) for offset, _, op, sample in ordered
                    if op == "merge-base"]
        if ancestry:
            total = sum(end - start for start, end in ancestry)
            overlap = max(0, total - covered(ancestry))
            groups["merge_base_overlap", stage].append((overlap, step[1]))
        previous = None
        for offset, kind, op, sample in ordered:
            if stage == "finish" and previous == "branch" and op == "merge-base":
                groups["sequence", "finish/branch_then_merge-base"].append(sample)
            previous = op
            if offset + sample[0] > step[0] + 1e-6:
                raise ValueError("call outside dispatch")
            groups["kind", kind].append(sample)
            groups["stage", stage, kind].append(sample)
            groups["operation", kind, op].append(sample)
            if kind in ("read", "verify"):
                start = key[2] / 1000 + offset
                intervals.append((start, start + sample[0]))
                groups["combined", op].append(sample)
                groups["detail", stage, kind, op].append(sample)
                if len(closes) == 1:
                    begin, end = closes[0]
                    side = "overlap"
                    if offset + sample[0] <= begin:
                        side = "before"
                    elif offset >= end:
                        side = "after"
                    groups["close_task", side, op].append(sample)
    return groups, covered(intervals)


def report(lines, detail):
    groups, coverage = summarize(lines)
    print("group name count failed total_s p50_ms p95_ms")
    rows = []
    for (group, *labels), samples in groups.items():
        if group in ("detail", "close_task", "purpose") and not detail:
            continue
        times = sorted(t for t, _ in samples)
        count = len(times)
        failed = sum(f for _, f in samples)
        median = times[ceil(count * .5) - 1]
        p95 = times[ceil(count * .95) - 1]
        rows.append((group, sum(times), "/".join(labels), count, failed, median, p95))
    for group, total, name, count, failed, median, p95 in sorted(rows, key=lambda row: (row[0], -row[1])):
        print(group, name, count, failed, f"{total:.3f} {median*1000:.1f} {p95*1000:.1f}")
    print(f"read+verify interval union (s) {coverage:.3f}")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("log", type=Path)
    parser.add_argument("--detail", action="store_true", help="include stage/kind/operation")
    parser.add_argument("--trace", action="store_true", help="emit chronological JSON lines including partial steps")
    args = parser.parse_args()
    with args.log.open(encoding="utf-8") as lines:
        if args.trace:
            for row in trace(lines):
                print(json.dumps(row))
        else:
            report(lines, args.detail)
