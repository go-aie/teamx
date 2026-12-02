#!/usr/bin/env python3
"""P5a.2: audit actual Gordis candidates with the public platform matrix gate."""
import argparse
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import subprocess

ROOT = Path(__file__).resolve().parent.parent
spec = importlib.util.spec_from_file_location('platform_matrix', ROOT / 'testdata/platform-matrix/acceptance.py')
gate = importlib.util.module_from_spec(spec)
spec.loader.exec_module(gate)
SDK = 'v0.0.0-20261202100700-2752aefedf05'


def sha(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def evidence(records, binary, result, selected):
    recipe = json.loads((records / 'recipe.json').read_text())
    sdk = json.loads((records / 'record.json').read_text())
    link = json.loads((records / 'manifest-link.json').read_text())
    assert sha(binary) == result['BinarySHA256'] == sdk['binarySHA256'] == link['binary_sha256']
    assert sha(records / 'recipe.json') == link['recipe_sha256']
    assert sha(records / 'record.json') == link['build_record_sha256']
    assert recipe['composition'] == link['composition']
    assert recipe['sdk_version'] == SDK
    assert recipe['composition']['platforms'] == selected
    for filename, expected in sdk['generatedSHA256'].items():
        assert sha(records / 'project' / filename) == expected, filename
    for item in sdk['inputs']:
        for filename, expected in item['files'].items():
            assert sha(Path(item['directory']) / filename) == expected, filename
    packages = list(gate.objects((records / 'dependencies.json').read_text()))
    entry = sdk['request']['modulePath']
    violations = gate.dependencies(packages, selected, entry)
    assert not violations, violations
    for package in packages:
        assert not package['ImportPath'].startswith(('github.com/RussellLuo/gordis', 'github.com/go-aie/teamx/build'))
    return {'metadata': recipe['metadata'], 'composition': link['composition'],
            'binary_sha256': sha(binary), 'record_path': str(records), 'dependency_gate': 'passed'}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--output', required=True, type=Path)
    args = parser.parse_args()
    out = args.output.resolve()
    out.mkdir(parents=True, exist_ok=False)
    env = {k: v for k, v in os.environ.items() if not k.startswith(('TEAMX_', 'DSH_', 'GITLAB_', 'SCION_', 'LARK_', 'FEISHU_'))}
    env.update(GOWORK='off', GOTOOLCHAIN='local')

    def run(name, argv, cwd=ROOT, extra=None, expected=0):
        result = gate.command(list(map(str, argv)), cwd, extra or env, 360)
        gate.save(out / (name + '.json'), result)
        assert result['exit'] == expected, result
        return result['stdout']

    # An empty module cache proves the pinned SDK is fetched, with checksum
    # verification and no neighboring Gordis checkout or local replacement.
    fresh = dict(env, GOMODCACHE=str(out / 'sdk-module-cache'))
    run('sdk-download', ['go', 'mod', 'download', '-json', 'github.com/RussellLuo/gordis/build@' + SDK], ROOT / 'build', fresh)
    builder = out / 'teamx-build'
    run('builder', ['go', 'build', '-mod=readonly', '-o', builder, './cmd/teamx-build'], ROOT / 'build', fresh)
    run('sdk-verify', ['go', 'mod', 'verify'], ROOT / 'build', fresh)
    summary = {'combinations': [], 'sdk_resolution': 'fresh cache, pinned version, no replacement',
               'head': run('head', ['git', 'rev-parse', 'HEAD']).strip()}
    for mask in (7, 0, 1, 2, 4, 3, 5, 6, 8):
        external = mask == 8
        selected = ['lark'] if external else [p for i, p in enumerate(gate.PROVIDERS) if mask & 1 << i]
        name = 'lark-external' if external else '-'.join(selected) or 'none'
        print('checking ' + name, flush=True)
        cell = out / name
        cell.mkdir()
        value = {'schema_version': 1, 'teamx_version': 'v0.0.0', 'platforms': selected}
        if external:
            value['tools'] = [{'package': 'example.com/teamx-local-tool', 'module': 'example.com/teamx-local-tool',
                               'version': 'v0.0.0', 'name': 'local-example',
                               'source_directory': str(ROOT / 'testdata/external-tool')}]
        recipe = cell / 'input.json'
        gate.save(recipe, value)
        row = {'name': name}
        try:
            result = json.loads(run(name + '-build', [builder, '-recipe', recipe, '-source', ROOT,
                                                     '-output-dir', cell / 'candidate']))
            binary, records = Path(result['BinaryPath']), Path(result['RecordPath'])
            row.update(evidence(records, binary, result, selected))
            row['smoke'] = gate.smoke(cell, binary, env, selected, external, guidance=True)
            version = run(name + '-version', [binary, '--version'])
            meta = row['metadata']
            assert version == f"teamx {meta['version']} commit={meta['commit']} dirty={str(meta['dirty']).lower()}\n"
            row['status'] = 'passed'
            binary.unlink()
        except Exception as error:
            row.update(status='failed', error=repr(error))
        summary['combinations'].append(row)
        gate.save(out / 'summary.json', summary)
        print(name + ': ' + row['status'] + (': ' + row['error'] if 'error' in row else ''), flush=True)
    summary['status'] = 'passed' if all(r['status'] == 'passed' for r in summary['combinations']) else 'failed'
    summary['limits'] = ['Native host only; no resources/archives/install acceptance.',
                         'TeamX and external fixture are explicit local mappings, not published module evidence.',
                         'No real provider accounts/models/remote writes.']
    gate.save(out / 'summary.json', summary)
    builder.unlink()
    # Go creates read-only module-cache files; let Go remove only this private cache.
    subprocess.run(['go', 'clean', '-modcache'], env=fresh, check=True)
    print(out / 'summary.json', flush=True)
    return 0 if summary['status'] == 'passed' else 1


if __name__ == '__main__':
    raise SystemExit(main())
