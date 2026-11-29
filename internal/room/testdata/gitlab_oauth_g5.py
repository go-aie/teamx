#!/usr/bin/env python3
"""Run the opt-in G5 acceptance with an existing OAuth connection, without eval."""

import argparse
import os
from pathlib import Path
import subprocess


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("phase", choices=("browser", "read", "refresh", "boundary", "revoked"))
    parser.add_argument("--root", type=Path, required=True)
    parser.add_argument("--origin", required=True, help="explicit HTTPS GitLab origin")
    parser.add_argument("--project", required=True, help="explicit canonical project")
    parser.add_argument("--source", type=Path)
    parser.add_argument("--logout-after-boundary", action="store_true")
    args = parser.parse_args()
    repo = Path(__file__).resolve().parents[3]
    env = os.environ.copy()
    env.update(TEAMX_G5_PHASE=args.phase, TEAMX_G5_ROOT=str(args.root.resolve()),
               TEAMX_G5_PROJECT=args.project, TEAMX_G5_GITLAB_ORIGIN=args.origin)
    if args.source:
        env["TEAMX_G5_SOURCE"] = str(args.source.resolve())
    if args.logout_after_boundary:
        if args.phase != "boundary":
            parser.error("--logout-after-boundary requires boundary")
        env["TEAMX_G5_LOGOUT_AFTER_BOUNDARY"] = "1"
    for key, name in (("TEAMX_GITLAB_BIN", "teamx-gitlab"), ("TEAMX_GLAB_BIN", "glab")):
        if (repo / "bin" / name).is_file():
            env.setdefault(key, str(repo / "bin" / name))
    timeout = "4h5m" if args.phase in ("browser", "boundary") else "4m"
    return subprocess.call(["go", "test", "-tags=e2e", "./internal/room", "-run",
                            "^TestRealGitLabOAuthG5$", "-count=1", "-v", "-timeout=" + timeout],
                           cwd=repo, env=env)


if __name__ == "__main__":
    raise SystemExit(main())
