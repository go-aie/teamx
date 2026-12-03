#!/usr/bin/env python3
"""P5b.3a: real default/difference resource views through the existing SDK.

The difference is an unreferenced fixture asset under the known legacy embed
glob. It is not a platform exclusion, package, installation or release claim.
"""
import argparse
import hashlib
import io
import json
import os
from pathlib import Path
import shutil
import subprocess
import tarfile


def sha(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def save(path, value):
    path.write_text(json.dumps(value, ensure_ascii=False, indent=2) + '\n')


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--output', required=True, type=Path)
    args = parser.parse_args()
    repo = Path(__file__).resolve().parent.parent
    out = args.output.resolve()
    out.mkdir(parents=True, exist_ok=False)
    env = dict(os.environ, GOWORK='off', GOTOOLCHAIN='local', GOFLAGS=' ', CGO_ENABLED='0')

    def run(name, argv, cwd=repo, expected=0, extra=None):
        result = subprocess.run(list(map(str, argv)), cwd=cwd, env=extra or env,
                                capture_output=True, timeout=360)
        facts = dict(argv=list(map(str, argv)), exit=result.returncode,
                     stdout=result.stdout.decode(), stderr=result.stderr.decode())
        save(out / (name + '.json'), facts)
        assert result.returncode == expected, facts
        return facts['stdout']

    before = run('worktree-before', ['git', 'status', '--porcelain', '--untracked-files=all'])
    diff = run('diff-before', ['git', 'diff', '--binary', 'HEAD'])
    builder = out / 'teamx-build'
    run('builder', ['go', 'build', '-mod=readonly', '-o', builder, './cmd/teamx-build'], repo / 'build')
    archive = subprocess.run(['git', 'archive', 'HEAD'], cwd=repo, check=True, capture_output=True).stdout
    exported = run('export-head', ['git', 'rev-parse', 'HEAD']).strip()
    # Only these task-owned root changes are overlaid on HEAD. No worktree copy,
    # credentials, local config or unrelated uncommitted user changes enter it.
    overlays = ['internal/web/resources.json', 'internal/web/embed.go',
                'internal/web/platform-contributions.mjs.tmpl',
                'internal/web/assets/platform-contributions.mjs',
                'internal/web/assets/application.mjs',
                'internal/web/assets/features/lark-settings.mjs',
                'internal/web/assets/features/members.mjs']
    origin = {name: sha(repo / name) for name in overlays}
    git_env = dict(env, GIT_CONFIG_NOSYSTEM='1', GIT_CONFIG_GLOBAL=os.devnull,
                   GIT_AUTHOR_NAME='Resource Fixture', GIT_AUTHOR_EMAIL='fixture@example.invalid',
                   GIT_COMMITTER_NAME='Resource Fixture', GIT_COMMITTER_EMAIL='fixture@example.invalid')
    marker = b'TEAMX_RESOURCE_PREFLIGHT_UNOWNED_7c51477ba82d4df6b85649d23dc93531'
    probe = 'internal/web/assets/preflight-only.mjs'
    legacy = '''// Package web serves the embedded TeamX user interface.
package web

import "embed"

//go:embed assets/*.html assets/*.css assets/*.js assets/*.mjs assets/*.svg assets/features/*.mjs assets/features/interaction-cards/*.mjs assets/styles/*.css assets/vendor/*.mjs
var files embed.FS
'''
    recipe = out / 'recipe.json'
    save(recipe, dict(schema_version=1, teamx_version='v0.0.0', profile='core'))
    summary = dict(exported_from=exported, overlays=origin, cases={})
    for case in ('default', 'difference'):
        source = out / (case + '-source')
        source.mkdir()
        with tarfile.open(fileobj=io.BytesIO(archive)) as tree:
            tree.extractall(source, filter='data')
        for name in overlays:
            shutil.copyfile(repo / name, source / name)
        if case == 'difference':
            (source / 'internal/web/embed.go').write_text(legacy)
            (source / probe).write_bytes(b'export const preflight = "' + marker + b'";\n')
        for name, argv in [('init', ['init', '-q']), ('add', ['add', '.']),
                           ('commit', ['commit', '-qm', 'Controlled resource source'])]:
            run(case + '-git-' + name, ['git', *argv], source, extra=git_env)
        source_commit = run(case + '-head', ['git', 'rev-parse', 'HEAD'], source).strip()
        original_status = run(case + '-status-before', ['git', 'status', '--porcelain'], source)
        run(case + '-modules-before', ['go', 'mod', 'verify'], source)
        results = {}
        for mode in ('ordinary', 'isolated'):
            argv = [builder, '-recipe', recipe, '-source', source, '-output-dir', out / (case + '-' + mode)]
            if mode == 'isolated':
                argv.append('-isolate-resources')
            built = json.loads(run(case + '-' + mode + '-build', argv))
            binary, records = Path(built['BinaryPath']), Path(built['RecordPath'])
            accepted = json.loads(run(case + '-' + mode + '-verify',
                                      [builder, '-recipe', recipe, '-source', source,
                                       '-verify-binary', binary, '-build-record', records]))
            sdk = json.loads((records / 'record.json').read_text())
            normalized = accepted['recipe']
            assert normalized['source']['directory'] == str(source)
            assert normalized['source']['commit'] == source_commit
            assert normalized['source']['dirty'] is False
            assert sdk['localDevelopment'] is True
            assert sha(binary) == sdk['binarySHA256'] == accepted['link']['binary_sha256']
            assert sha(records / 'recipe.json') == accepted['link']['recipe_sha256']
            assert sha(records / 'record.json') == accepted['link']['build_record_sha256']
            home = out / (case + '-' + mode + '-home')
            home.mkdir()
            declarations = json.loads(run(case + '-' + mode + '-static', [binary, 'extensions', 'check'],
                                          extra=dict(env, HOME=str(home))))
            assert declarations['extensions'] == ['gitlab', 'lark', 'scion']
            assert list(home.iterdir()) == []
            inputs = next(i for i in sdk['inputs'] if i['module'] == 'github.com/go-aie/teamx')
            for filename, digest in inputs['files'].items():
                assert sha(Path(inputs['directory']) / filename) == digest
            has_marker = marker in binary.read_bytes()
            assert has_marker == (case == 'difference' and mode == 'ordinary')
            if mode == 'isolated':
                view = normalized['resources']
                assert view['generator'] == 'teamx.resources/v1'
                assert view['directory'] == str(out / (case + '-' + mode + '.resources'))
                assert sdk['replacements'][0]['source']['directory'] == view['directory']
                assert sdk['replacements'][0]['used'] is True
                assert probe not in inputs['files']
                assert not (Path(view['directory']) / '.git').exists()
                assert not (Path(view['directory']) / 'docs').exists()
                assert all(view['derived_inputs'][name] == value for name, value in inputs['files'].items())
                assert all(sha(source / name) == value for name, value in view['original_inputs'].items())
                if case == 'default':
                    assert view['transforms'] == []
                    assert sha(source / 'internal/web/embed.go') == sha(Path(view['directory']) / 'internal/web/embed.go')
                else:
                    assert {t['path'] for t in view['transforms']} == {'internal/web/embed.go', probe}
                    assert probe in view['original_inputs'] and probe not in view['derived_inputs']
                # Repeated generation uses precisely the same inputs and rules;
                # only the explicit local view path changes.
                repeated = json.loads(run(case + '-repeat-build', [builder, '-recipe', recipe, '-source', source,
                    '-output-dir', out / (case + '-repeat'), '-isolate-resources']))
                repeated_recipe = json.loads((Path(repeated['RecordPath']) / 'recipe.json').read_text())
                repeated_view = repeated_recipe['resources']
                repeated_view['directory'] = view['directory']
                assert view == repeated_view
                Path(repeated['BinaryPath']).unlink()
                shutil.rmtree(out / (case + '-repeat.resources'))
                # Changed derived input and unexpected extra files must fail
                # verification independently of Git status and recipe hashes.
                changed = Path(view['directory']) / 'internal/web/assets/brand-mark.svg'
                previous = changed.read_bytes()
                changed.write_bytes(previous + b'\n')
                run(case + '-derived-drift', [builder, '-recipe', recipe, '-source', source,
                    '-verify-binary', binary, '-build-record', records], expected=1)
                changed.write_bytes(previous)
                extra = Path(view['directory']) / 'unexpected.go'
                extra.write_text('package unexpected\n')
                run(case + '-derived-extra', [builder, '-recipe', recipe, '-source', source,
                    '-verify-binary', binary, '-build-record', records], expected=1)
                extra.unlink()
                # Reserve failure preserves the existing view/candidate.
                run(case + '-collision', argv, expected=1)
                assert sha(binary) == accepted['link']['binary_sha256']
            results[mode] = dict(binary_sha256=sha(binary), bytes=binary.stat().st_size,
                                 sdk_input_files=inputs['files'], records=str(records), marker=has_marker)
            binary.unlink()
        ordinary = results['ordinary']['sdk_input_files']
        isolated = results['isolated']['sdk_input_files']
        if case == 'default':
            assert ordinary == isolated, 'default compiler inputs changed'
        else:
            assert set(ordinary) - set(isolated) == {probe}
            assert {n for n in isolated if ordinary[n] != isolated[n]} == {'internal/web/embed.go'}
        assert run(case + '-status-after', ['git', 'status', '--porcelain'], source) == original_status == ''
        run(case + '-modules-after', ['go', 'mod', 'verify'], source)
        summary['cases'][case] = dict(source_commit=source_commit, checks='passed', **results)
        shutil.rmtree(source)
        shutil.rmtree(out / (case + '-isolated.resources'))
    assert run('worktree-after', ['git', 'status', '--porcelain', '--untracked-files=all']) == before
    assert run('diff-after', ['git', 'diff', '--binary', 'HEAD']) == diff
    run('builder-modules', ['go', 'mod', 'verify'], repo / 'build')
    builder.unlink()
    summary['scope'] = 'P5b.3a resource mechanism only; no platform exclusion or package/install claim'
    save(out / 'summary.json', summary)
    print(out / 'summary.json')


if __name__ == '__main__':
    main()
