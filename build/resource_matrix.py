#!/usr/bin/env python3
"""P5b.3b: actual selected Go/embed inputs, binary bytes, HTTP assets and Skills.

Uses the existing public matrix fixture and the same SDK/build/package admission.
Does not install, publish, call real models/platforms or make custom archives.
"""
import argparse
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import shutil
import subprocess
import urllib.error
import urllib.request

ROOT = Path(__file__).resolve().parent.parent
spec = importlib.util.spec_from_file_location('matrix', ROOT / 'build/matrix.py')
matrix = importlib.util.module_from_spec(spec)
spec.loader.exec_module(matrix)
gate = matrix.gate


def sha_bytes(raw):
    return hashlib.sha256(raw).hexdigest()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--output', required=True, type=Path)
    selection = parser.add_mutually_exclusive_group()
    selection.add_argument('--platforms', nargs='*', choices=gate.PROVIDERS, help='Check one selected combination; omit for the original resource matrix.')
    selection.add_argument('--representatives', action='store_true',
                           help='M3: empty, each single provider, original three and all four; retain candidates.')
    args = parser.parse_args()
    out = args.output.resolve()
    out.mkdir(parents=True, exist_ok=False)
    env = {k: v for k, v in os.environ.items() if not k.startswith(('TEAMX_', 'DSH_', 'GITLAB_', 'SCION_', 'LARK_', 'FEISHU_'))}
    env.update(GOWORK='off', GOTOOLCHAIN='local', GOFLAGS=' ', CGO_ENABLED='0')

    def run(name, argv, cwd=ROOT):
        result = gate.command(list(map(str, argv)), cwd, env, 600)
        gate.save(out / (name + '.json'), result)
        assert result['exit'] == 0, result
        return result['stdout']

    before = run('worktree-before', ['git', 'status', '--porcelain', '--untracked-files=all'])
    before_diff = run('diff-before', ['git', 'diff', '--binary', 'HEAD'])
    builder = out / 'teamx-build'
    run('builder', ['go', 'build', '-mod=readonly', '-trimpath', '-o', builder, './cmd/teamx-build'], ROOT / 'build')
    inventory = json.loads((ROOT / 'internal/web/resources.json').read_text())
    summary = {'combinations': [], 'head': run('head', ['git', 'rev-parse', 'HEAD']).strip()}
    default_inputs = None
    # Default and a concrete exclusion first, then the other six and external
    # selected/excluded pairs through identical source derivation.
    masks = (7, 3, 0, 1, 2, 4, 5, 6, 16, 17) if args.platforms is None else (sum(1 << i for i,p in enumerate(gate.PROVIDERS) if p in args.platforms),)
    if args.representatives:
        masks = (0, 1, 2, 4, 8, 7, 15)
    summary['expected_combinations'] = len(masks)
    summary['selection_mode'] = 'm3-representatives' if args.representatives else 'explicit' if args.platforms is not None else 'original-matrix'
    for mask in masks:
        external = mask in (16, 17)
        selected = ['lark'] if mask == 16 else [] if mask == 17 else sorted(p for i, p in enumerate(gate.PROVIDERS) if mask & 1 << i)
        name = ('lark-external' if mask == 16 else 'none-external') if external else '-'.join(selected) or 'none'
        print('checking ' + name, flush=True)
        cell = out / name
        cell.mkdir()
        value = {'schema_version': 1, 'teamx_version': 'v0.0.0', 'platforms': selected,
                 'resource_variant': 'selected/v1', 'profile': 'standard'}
        if external:
            value['tools'] = [{'package': 'example.com/teamx-local-tool', 'module': 'example.com/teamx-local-tool',
                               'version': 'v0.0.0', 'name': 'local-example',
                               'source_directory': str(ROOT / 'testdata/external-tool')}]
        recipe = cell / 'input.json'
        gate.save(recipe, value)
        row = {'name': name}
        try:
            result = json.loads(run(name + '-build', [builder, '-recipe', recipe, '-source', ROOT, '-output-dir', cell / 'candidate']))
            binary, records = Path(result['BinaryPath']), Path(result['RecordPath'])
            row.update(matrix.evidence(records, binary, result, selected))
            packages=list(gate.objects((records / 'dependencies.json').read_text()))
            row['m1_query_probe']=gate.m1_query_probe(cell,binary,env,packages,selected)
            row['m2a_scion_probe']=gate.m2a_scion_probe(cell,binary,env,packages,selected)
            row['m2b_probe']=gate.m2b_migrated_families_probe(cell,selected,packages)
            row['m2c_probe']=gate.m2c_lark_probe(cell,binary,env,packages,selected)
            row['m2d_probe']=gate.m2d_gmail_probe(cell,binary,env,packages,selected)
            accepted = json.loads(run(name + '-verify', [builder, '-recipe', recipe, '-source', ROOT,
                                                       '-verify-binary', binary, '-build-record', records]))
            resources = accepted['recipe']['resources']
            derived = Path(resources['directory'])
            expected = set(inventory['assets'])
            for provider, names in inventory['platforms'].items():
                if provider not in selected:
                    expected.difference_update(names)
            sdk = json.loads((records / 'record.json').read_text())
            main = next(i for i in sdk['inputs'] if i['module'] == 'github.com/go-aie/teamx')
            actual = {name.removeprefix('internal/web/') for name in main['files'] if name.startswith('internal/web/assets/')}
            assert actual == expected, (actual ^ expected)
            for path, original in resources['original_inputs'].items():
                if path.endswith('.go') and path != 'internal/web/embed.go':
                    assert resources['derived_inputs'][path] == original, path
            data = binary.read_bytes()
            assert ('系统保存的飞书登录会保留。'.encode() in data) == ('lark' in selected)

            assert (b'# Local echo\nUse tools run {{ENTRY}}' in data) == external
            for provider, names in inventory['platforms'].items():
                for asset in names:
                    assert ((ROOT / 'internal/web' / asset).read_bytes() in data) == (provider in selected), asset
            # Platform-owned guidance/help disappear through the Go dependency
            # boundary rather than text rewriting or runtime filtering.
            for provider in gate.PROVIDERS:
                for asset in (ROOT / 'internal/app/builtinplatforms' / provider / 'guidance').glob('*.md'):
                    assert (asset.read_bytes() in data) == (provider in selected), str(asset)
            if mask == 7:
                default_inputs = main['files']
                for path, digest in main['files'].items():
                    # Development embeds full; the original-three selection has
                    # declared JS/CSS/embed derivations. Check those exact bytes,
                    # preserving original-source checks for every other input.
                    transformed = {item['path'] for item in resources['transforms']}
                    expected_digest = resources['derived_inputs'][path] if path in transformed else matrix.sha(ROOT / path)
                    assert expected_digest == digest, path

            def inspect_ui(endpoint):
                served = cell / 'served-assets'
                served.mkdir()
                for asset in inventory['assets']:
                    if asset == 'assets/index.html':
                        route = '/'
                    elif asset.endswith('.html'):
                        continue  # special access/recovery status routes
                    else:
                        route = '/ui/' + asset.removeprefix('assets/')
                    try:
                        request = urllib.request.Request(endpoint + route, headers={'Authorization': 'Bearer ' + gate.TOKEN})
                        with urllib.request.urlopen(request, timeout=15) as response:
                            content = response.read()
                        assert asset in expected, 'omitted resource is served: ' + asset
                        assert sha_bytes(content) == resources['derived_inputs']['internal/web/' + asset], asset
                        target = served / asset.removeprefix('assets/')
                        target.parent.mkdir(parents=True, exist_ok=True)
                        target.write_bytes(content)
                    except urllib.error.HTTPError as error:
                        assert asset not in expected and error.code == 404, (asset, error.code)
                return {'assets': len(expected), 'served_bytes': 'match actual SDK embed inputs', 'omitted_routes': '404'}

            row['smoke'] = gate.smoke(cell, binary, env, selected, external, guidance=True, inspect_ui=inspect_ui)
            run(name + '-browser', ['node', ROOT / 'internal/web/tests/selected_resources_browser.mjs',
                                    cell / 'served-assets', json.dumps(selected), cell / 'browser'])
            # Same exact candidate enters production package input acceptance.
            run(name + '-packaging', ['node', ROOT / 'scripts/package.mjs', '--offline', '--accept-only',
                                      '--recipe', recipe, '--binary', binary, '--build-record', records,
                                      '--accept-report', cell / 'accepted.json'])
            row.update(status='passed', embedded_assets=len(expected), original_inputs=len(resources['original_inputs']),
                       derived_inputs=len(resources['derived_inputs']), transformations=resources['transforms'])
            # Keep the full default for a real archive and the empty selection
            # for deterministic repetition; other binaries/views are recoverable.
            if not args.representatives and mask not in (7, 0):
                binary.unlink()
                shutil.rmtree(derived)
        except Exception as error:
            row.update(status='failed', error=repr(error))
        summary['combinations'].append(row)
        gate.save(out / 'summary.json', summary)
        print(name + ': ' + row['status'] + (': ' + row['error'] if 'error' in row else ''), flush=True)
        if row['status'] != 'passed':
            break
    if not args.representatives and args.platforms is None and len(summary['combinations']) == 10 and all(r['status'] == 'passed' for r in summary['combinations']):
        ordinary_recipe = out / 'ordinary.json'
        gate.save(ordinary_recipe, {'schema_version': 1, 'teamx_version': 'v0.0.0', 'profile': 'standard'})
        ordinary = json.loads(run('ordinary-default', [builder, '-recipe', ordinary_recipe, '-source', ROOT,
                                                      '-output-dir', out / 'ordinary']))
        sdk = json.loads((Path(ordinary['RecordPath']) / 'record.json').read_text())
        inputs = next(i['files'] for i in sdk['inputs'] if i['module'] == 'github.com/go-aie/teamx')
        assert inputs == default_inputs, 'ordinary/default-selected actual compiler inputs differ'
        Path(ordinary['BinaryPath']).unlink()
        repeated = json.loads(run('repeat-none', [builder, '-recipe', out / 'none/input.json', '-source', ROOT,
                                                '-output-dir', out / 'repeated-none']))
        first = next((out / 'none/candidate').glob('*.build/recipe.json'))
        resources = json.loads(first.read_text())['resources']
        repeated_resources = json.loads((Path(repeated['RecordPath']) / 'recipe.json').read_text())['resources']
        assert {k: v for k, v in resources.items() if k != 'directory'} == {k: v for k, v in repeated_resources.items() if k != 'directory'}
        Path(repeated['BinaryPath']).unlink()
        shutil.rmtree(repeated_resources['directory'])
        summary['ordinary_default_inputs'] = 'identical to selected default actual SDK inputs'
        summary['repeat_none'] = 'identical generator/rules/original/derived/transforms except explicit output directory'
    run('root-modules', ['go', 'mod', 'verify'])
    run('build-modules', ['go', 'mod', 'verify'], ROOT / 'build')
    assert run('worktree-after', ['git', 'status', '--porcelain', '--untracked-files=all']) == before
    assert run('diff-after', ['git', 'diff', '--binary', 'HEAD']) == before_diff
    summary['status'] = 'passed' if len(summary['combinations']) == len(masks) and all(r['status'] == 'passed' for r in summary['combinations']) else 'failed'
    summary['limits'] = ['Native macOS/Linux host only; no installation or old-data joint acceptance.',
                         'Explicit local TeamX/external fixture mappings; not published source resolution.',
                         'No signing, deployment or real provider/model writes.']
    gate.save(out / 'summary.json', summary)
    return 0 if summary['status'] == 'passed' else 1


if __name__ == '__main__':
    raise SystemExit(main())
