#!/usr/bin/env python3
"""Scan release bytes and nested tar archives using private, external rules.

TEAMX_RELEASE_PRIVACY_VALUES is a JSON array of strings. No values or matching
content are printed. Rules are optional for ordinary releases; callers can
require them for a specific sanitization release using --require-rules.
"""
import argparse
import base64
import gzip
import json
import os
from pathlib import Path
import tarfile
import urllib.parse


def needles(values):
    if not isinstance(values, list) or not all(isinstance(v, str) and v for v in values):
        raise ValueError('Privacy rules must be an array of nonempty strings')
    return tuple(set(form for value in values for form in (
        value.encode(), base64.b64encode(value.encode()),
        urllib.parse.quote(value, safe='').encode())))


def scan_stream(stream, name, rules, counts):
    counts['files'] += 1
    if any(value in name.encode() for value in rules):
        raise ValueError('Private value found in an archive path')
    if name.endswith(('.tar.gz', '.tgz', '.tar')):
        with tarfile.open(fileobj=stream, mode='r|*') as archive:
            for member in archive:
                if any(value in (member.name + '\n' + member.linkname).encode() for value in rules):
                    raise ValueError('Private value found in an archive path or link')
                if member.isfile():
                    with archive.extractfile(member) as content:
                        scan_stream(content, member.name, rules, counts)
        return
    if name.endswith('.gz'):
        with gzip.GzipFile(fileobj=stream) as content:
            scan_stream(content, name[:-3], rules, counts)
        return
    overlap = max((len(value) for value in rules), default=1) - 1
    previous = b''
    while chunk := stream.read(1024 * 1024):
        counts['bytes'] += len(chunk)
        data = previous + chunk
        if any(value in data for value in rules):
            raise ValueError('Private value found in release content')
        previous = data[-overlap:] if overlap else b''


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('paths', nargs='+', type=Path)
    parser.add_argument('--require-rules', action='store_true')
    args = parser.parse_args()
    values = json.loads(os.environ.get('TEAMX_RELEASE_PRIVACY_VALUES') or '[]')
    rules = needles(values)
    if not rules:
        if args.require_rules:
            raise ValueError('Required private privacy rules are missing')
        print('No private privacy rules configured; exact-value scan not run')
        return
    counts = {'files': 0, 'bytes': 0}
    for path in args.paths:
        if not path.exists():
            raise ValueError('Release scan input is missing')
        files = sorted(path.rglob('*')) if path.is_dir() else [path]
        for file in files:
            if file.is_symlink():
                raise ValueError('Release scan input must not contain filesystem symlinks')
            if file.is_file():
                with file.open('rb') as content:
                    scan_stream(content, str(file), rules, counts)
    if not counts['files']:
        raise ValueError('Release scan input is empty')
    print(json.dumps({'status': 'passed', 'rules': len(values), **counts}))


if __name__ == '__main__':
    try:
        main()
    except (ValueError, OSError, tarfile.TarError, EOFError):
        # Neither private rules nor untrusted archive content belong in CI logs.
        raise SystemExit('Release privacy scan failed; publication blocked')
