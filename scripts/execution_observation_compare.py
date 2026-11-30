#!/usr/bin/env python3
"""Compare two built Linux e2e binaries against one pinned disposable runtime.

No installation, service changes or external model. Run as an ordinary UID;
the Go opt-in tests enforce their own runtime prerequisites as well.
"""

import argparse
import json
import os
from pathlib import Path
import subprocess


def add_scan_counts(report, trace):
    scans = []
    for line in trace.splitlines():
        # Include unfinished execve lines: the timestamp belongs to the entry,
        # and its resumed line does not repeat the executable name.
        if 'execve("/bin/ps",' in line:
            scans.append(float(line.split()[1]))
    for route in ("native", "srt"):
        for window in report.get(route, {}).values():
            window["ps_count"] = sum(
                window["start_ns"] / 1e9 <= at < window["end_ns"] / 1e9
                for at in scans
            )
    report["all_ps_count"] = len(scans)
    return report


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--baseline", type=Path, required=True)
    parser.add_argument("--candidate", type=Path, required=True)
    parser.add_argument("--runtime-root", type=Path, required=True)
    parser.add_argument("--output", type=Path, required=True)
    parser.add_argument("--pairs", type=int, default=3, choices=range(1, 11))
    args = parser.parse_args()
    if os.geteuid() == 0:
        parser.error("run as the ordinary acceptance UID")
    runtime = args.runtime_root.resolve(strict=True)
    binaries = {
        "baseline": args.baseline.resolve(strict=True),
        "candidate": args.candidate.resolve(strict=True),
    }
    args.output.mkdir(mode=0o700)  # Never overwrite earlier measurements.
    output = args.output.resolve()
    env = {
        "PATH": f"{runtime}/node/bin:{runtime}/tools/usr/bin:/usr/bin:/bin",
        "HOME": str(output),
        "TMPDIR": str(output),
        "TEAMX_EXECUTION_RUNTIME_ROOT": str(runtime),
        "TEAMX_EXECUTION_LOAD": "1",
    }
    results = []
    for pair in range(args.pairs):
        order = ("baseline", "candidate") if pair % 2 == 0 else ("candidate", "baseline")
        for label in order:
            stem = output / f"{pair + 1}-{label}"
            report_file = stem.with_suffix(".json")
            trace_file = stem.with_suffix(".trace")
            with stem.with_suffix(".log").open("w") as log:
                result = subprocess.run(
                    ["strace", "-f", "-ttt", "-e", "trace=execve,wait4,waitid",
                     "-o", str(trace_file), str(binaries[label]), "-test.v",
                     "-test.run=^TestLinuxExecutionObservationLoad$", "-test.timeout=4m"],
                    env={**env, "TEAMX_EXECUTION_REPORT": str(report_file)},
                    stdout=log, stderr=subprocess.STDOUT, timeout=270, check=False,
                )
            report = add_scan_counts(json.loads(report_file.read_text()), trace_file.read_text())
            report["label"], report["pair"] = label, pair + 1
            report_file.write_text(json.dumps(report, indent=2) + "\n")
            results.append(report)
            (output / "summary.json").write_text(json.dumps(results, indent=2) + "\n")
            if result.returncode or report["status"] != "passed":
                raise SystemExit(f"{stem.name} failed; inspect the preserved log and processes")
            print(stem.name, "passed", flush=True)


if __name__ == "__main__":
    main()
