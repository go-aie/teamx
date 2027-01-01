#!/usr/bin/env python3
"""P5a.1b: real minimal candidates, metadata and source/link evidence only.

Uses an explicit developer source and a clean tagged Git fixture exported from
HEAD. No credentials, model, platform CLI, installation or remote write is used.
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
    env = dict(os.environ, GOWORK='off', GOTOOLCHAIN='local')

    def run(name, argv, cwd=repo, expected=0, extra=None):
        process = subprocess.run(list(map(str, argv)), cwd=cwd, env=extra or env,
                                 capture_output=True, timeout=360)
        result = {'argv': list(map(str, argv)), 'exit': process.returncode,
                  'stdout': process.stdout.decode(), 'stderr': process.stderr.decode()}
        save(out / (name + '.json'), result)
        assert process.returncode == expected, result
        return result['stdout']

    builder = out / 'teamx-build'
    run('builder', ['go', 'build', '-mod=readonly', '-o', builder, './cmd/teamx-build'], repo / 'build')
    run('sdk-verify', ['go', 'mod', 'verify'], repo / 'build')
    fixture = out / 'release-source'
    fixture.mkdir()
    archive = subprocess.run(['git', 'archive', 'HEAD'], cwd=repo, check=True, capture_output=True).stdout
    with tarfile.open(fileobj=io.BytesIO(archive)) as tree:
        tree.extractall(fixture, filter='data')
    git_env = dict(env, GIT_CONFIG_NOSYSTEM='1', GIT_CONFIG_GLOBAL=os.devnull,
                   GIT_AUTHOR_NAME='Build Fixture', GIT_AUTHOR_EMAIL='fixture@example.invalid',
                   GIT_COMMITTER_NAME='Build Fixture', GIT_COMMITTER_EMAIL='fixture@example.invalid')
    run('fixture-init', ['git', 'init', '-q'], fixture, extra=git_env)
    run('fixture-add', ['git', 'add', '.'], fixture, extra=git_env)
    run('fixture-commit', ['git', 'commit', '-qm', 'Isolated TeamX metadata fixture'], fixture, extra=git_env)
    run('fixture-tag', ['git', 'tag', 'v0.0.0'], fixture, extra=git_env)
    fixture_commit = run('fixture-head', ['git', 'rev-parse', 'HEAD'], fixture).strip()
    save(out / 'fixture-origin.json', {'exported_from': run('source-head', ['git', 'rev-parse', 'HEAD']).strip(),
                                      'fixture_commit': fixture_commit, 'fixture_tag': 'v0.0.0'})
    release_recipe = out / 'release.json'
    save(release_recipe, {'schema_version': 1, 'teamx_version': 'v0.0.0', 'platforms': [],
                         'channel': 'release', 'version': 'v0.0.0'})
    summary = {}
    for channel, source, recipe in [('dev', repo, repo / 'build/recipes/minimal.json'),
                                    ('release', fixture, release_recipe)]:
        result = json.loads(run(channel + '-build', [builder, '-recipe', recipe, '-source', source,
                                                   '-output-dir', out / channel]))
        binary = Path(result['BinaryPath'])
        records = Path(result['RecordPath'])
        normalized = json.loads((records / 'recipe.json').read_text())
        sdk = json.loads((records / 'record.json').read_text())
        link = json.loads((records / 'manifest-link.json').read_text())
        assert sha(binary) == result['BinarySHA256'] == sdk['binarySHA256'] == link['binary_sha256']
        assert sha(records / 'recipe.json') == link['recipe_sha256']
        assert sha(records / 'record.json') == link['build_record_sha256']
        assert normalized['sdk_version'] == 'v0.0.0-20261202100700-2752aefedf05'
        assert sdk['localDevelopment'] is True
        assert len(sdk['replacements']) == 1
        assert sdk['replacements'][0]['module'] == 'github.com/go-aie/teamx'
        assert normalized['source']['directory'] == str(source)
        compiler = normalized.get('resources', {}).get('directory', str(source))
        assert sdk['replacements'][0]['source']['directory'] == compiler
        assert sdk['replacements'][0]['used'] is True
        meta = normalized['metadata']
        home = out / (channel + '-home')
        home.mkdir()
        static_env = dict(env, HOME=str(home))
        version = run(channel + '-version', [binary, '--version'], extra=static_env)
        assert version == f"teamx {meta['version']} commit={meta['commit']} dirty={str(meta['dirty']).lower()}\n"
        declarations = json.loads(run(channel + '-extensions', [binary, 'extensions', 'check'], extra=static_env))
        assert list(home.iterdir()) == [], 'static candidate validation acquired private files'
        expected = {'extensions': [], 'tools': [], 'notifications': []}
        if (source / 'boot/selected/run.go').exists():
            expected['application_plugins'] = ['teamx/auth/local', 'teamx/auth/opencsg', 'teamx/model-gateway/opencsg']
        assert declarations == expected, declarations
        if channel == 'release':
            assert meta == {'version': 'v0.0.0', 'commit': fixture_commit, 'dirty': False}
        else:
            assert meta['version'].startswith('dev-' + meta['commit'][:12])
        generated = records / 'project'
        for filename, expected in sdk['generatedSHA256'].items():
            assert sha(generated / filename) == expected
        for item in sdk['inputs']:
            for filename, expected in item['files'].items():
                assert sha(Path(item['directory']) / filename) == expected
        # Audit the actual SDK dependency closure; build-time dependencies must
        # not leak into the generated runtime.
        raw = (records / 'dependencies.json').read_text()
        decoder = json.JSONDecoder()
        imports = []
        while raw.strip():
            package, consumed = decoder.raw_decode(raw.lstrip())
            imports.append(package['ImportPath'])
            raw = raw.lstrip()[consumed:]
        for imported in imports:
            assert not imported.startswith(('github.com/RussellLuo/gordis',
                                            'github.com/go-aie/teamx/build',
                                            'github.com/go-aie/teamx/builtin/platforms/')), imported
        compile_commands = [c for c in sdk['commands'] if c['stage'] == 'compile']
        assert len(compile_commands) == 1 and '-ldflags' in compile_commands[0]['args']
        # Reusing the exact output must refuse and preserve the existing bytes.
        run(channel + '-collision', [builder, '-recipe', recipe, '-source', source,
                                    '-output-dir', out / channel], expected=1)
        assert sha(binary) == link['binary_sha256']
        summary[channel] = {'metadata': meta, 'composition': link['composition'],
                            'binary_sha256': sha(binary), 'record_path': str(records),
                            'local_mapping': str(source), 'checks': 'passed'}
    # A dirty release must fail before output publication.
    (fixture / 'fixture-dirty.txt').write_text('dirty\n')
    run('dirty-release-refused', [builder, '-recipe', release_recipe, '-source', fixture,
                                '-output-dir', out / 'dirty-release'], expected=1)
    assert not (out / 'dirty-release').exists()
    summary['scope'] = 'P5a.1b native metadata candidates; clean release fixture, not a published TeamX release'
    save(out / 'summary.json', summary)
    # Keep records and failure logs, remove recoverable export and large binaries.
    shutil.rmtree(fixture)
    builder.unlink()
    for value in ('dev', 'release'):
        built = json.loads(json.loads((out / (value + '-build.json')).read_text())['stdout'])
        Path(built['BinaryPath']).unlink()
    print(out / 'summary.json')


if __name__ == '__main__':
    main()
