#!/usr/bin/env python3
"""Resolve a published TeamX version without local mappings, then audit a native candidate.

This separate gate checks fixed module resolution and static assembly. The current
source's eight-combination runtime/guidance gate is build/matrix.py.
"""
import argparse
import json
import os
from pathlib import Path
import subprocess
import matrix


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--version', required=True)
    parser.add_argument('--output', required=True, type=Path)
    args = parser.parse_args()
    out = args.output.resolve()
    out.mkdir(parents=True, exist_ok=False)
    env = dict(os.environ, GOWORK='off', GOTOOLCHAIN='local', GOMODCACHE=str(out / 'module-cache'))

    def run(name, argv, extra=None):
        result = matrix.gate.command(list(map(str, argv)), matrix.ROOT / 'build', extra or env, 480)
        matrix.gate.save(out / (name + '.json'), result)
        assert result['exit'] == 0, result
        return result['stdout']

    # Fetch directly once into a new cache: proxy .info files may omit Origin.
    # We require its full commit rather than inventing distributionCommit.
    run('download', ['go', 'mod', 'download', '-json', 'github.com/go-aie/teamx@' + args.version],
        dict(env, GOPROXY='direct'))
    builder = out / 'teamx-build'
    run('builder', ['go', 'build', '-mod=readonly', '-o', builder, './cmd/teamx-build'])
    recipe = out / 'input.json'
    matrix.gate.save(recipe, {'schema_version': 1, 'teamx_version': args.version,
                             'version': args.version, 'channel': 'release'})
    result = json.loads(run('build', [builder, '-recipe', recipe, '-output-dir', out / 'candidate', '-timeout', '8m']))
    records, binary = Path(result['RecordPath']), Path(result['BinaryPath'])
    row = matrix.evidence(records, binary, result, list(matrix.gate.PROVIDERS))
    sdk = json.loads((records / 'record.json').read_text())
    assert not sdk['localDevelopment'] and not sdk['replacements']
    assert row['metadata']['version'] == args.version and not row['metadata']['dirty']
    home = out / 'static-home'
    home.mkdir()
    for name, argv in [('version', ['--version']), ('extensions', ['extensions', 'check']), ('help', ['--help'])]:
        run(name, [binary] + argv, dict(env, HOME=str(home)))
    assert not list(home.iterdir()), 'static commands acquired resources'
    row.update(status='passed', scope='Published fixed resolution/compilation/static assembly; current-source runtime matrix is separate.')
    matrix.gate.save(out / 'result.json', row)
    binary.unlink()
    builder.unlink()
    subprocess.run(['go', 'clean', '-modcache'], env=env, check=True)
    print(out / 'result.json')


if __name__ == '__main__':
    main()
