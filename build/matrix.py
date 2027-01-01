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


DEFAULT_APPLICATIONS = ['teamx/auth/local', 'teamx/auth/opencsg', 'teamx/model-gateway/opencsg']


def check_application_packages(packages, applications):
    explicit = applications is not None
    ids = applications if explicit else DEFAULT_APPLICATIONS
    assert ('boot' in packages) == (not explicit) and 'boot/selected' in packages
    for path, plugin in [('internal/authn/opencsg', 'teamx/auth/opencsg'),
                         ('internal/authn/opencsg/gateway', 'teamx/model-gateway/opencsg')]:
        assert (path in packages) == (plugin in ids), (path, ids)
    if explicit:
        assert {p for p in packages if p.startswith('builtin/application/')} == {
            'builtin/application/' + plugin.removeprefix('teamx/') for plugin in ids}


def evidence(records, binary, result, selected, applications=None):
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
    assert recipe['composition'].get('application_plugins') == applications
    # Historical published modules predate the split startup packages.
    if applications is not None:
        module = 'github.com/go-aie/teamx'
        check_application_packages({p['ImportPath'].removeprefix(module + '/') for p in packages}, applications)
        files = next(i['files'] for i in sdk['inputs'] if i['module'] == module)
        check_application_packages({str(Path(path).parent) for path in files if path.endswith('.go')}, applications)
    entry = sdk['request']['modulePath']
    violations = gate.dependencies(packages, selected, entry)
    assert not violations, violations
    for package in packages:
        assert not package['ImportPath'].startswith(('github.com/RussellLuo/gordis', 'github.com/go-aie/teamx/build'))
    return {'metadata': recipe['metadata'], 'composition': link['composition'],
            'binary_sha256': sha(binary), 'record_path': str(records), 'dependency_gate': 'passed'}


def check_login_config(cell, binary, env, applications):
    server = """[server]
listen = "127.0.0.1:18088"
access_mode = "proxy"
public_base_url = "https://delivery.invalid"
trusted_proxies = ["127.0.0.1"]
"""
    outcomes = {}
    for provider in ('local', 'opencsg', 'gateway'):
        login = 'local' if provider == 'local' else 'opencsg'
        options = '' if login == 'local' else 'issuer="https://iam.example"\nclient_id="fixture"\nallowed_subjects=["fixture"]\n'
        hub = 'hub_origin="https://hub.example"\n' if provider == 'gateway' else ''
        plugin = 'teamx/auth/' + login if not hub else 'teamx/model-gateway/opencsg'
        for profile in (True, False):
            name = provider + ('-profile' if profile else '-legacy')
            home = cell / name
            home.mkdir(mode=0o700)
            path = home / 'config.toml'
            if profile:
                config = ('[profile]\nversion=1\nbundles=["managed"]\n[[profile.instances]]\nid="login"\n'
                          f'plugin="teamx/auth/{login}"\n[profile.instances.config]\n' + options)
                if hub:
                    config += ('[[profile.instances]]\nid="gateway"\nplugin="teamx/model-gateway/opencsg"\n'
                               '[profile.instances.config]\n' + hub)
            else:
                config = f'[deployment]\nmode="multi-user"\n[deployment.authentication]\nprovider="{login}"\n' + options + hub
            path.write_text(server + config)
            path.chmod(0o600)
            result = gate.command([str(binary), 'access', 'init', '--config', str(path)], cell, dict(env, HOME=str(home)))
            if plugin in applications:
                assert result['exit'] == 0 and (home / 'auth/admin-token').is_file(), result
                outcomes[name] = 'initialized'
            else:
                field = 'profile.instances' if profile else 'deployment.authentication.'
                assert result['exit'] != 0 and field in result['stderr'], result
                action = '__check-profile' if profile else '__check-deployment'
                check = gate.command([str(binary), 'service', action, str(path), 'srt'], cell, dict(env, HOME=str(home)))
                assert check['exit'] != 0 and field in check['stderr'], check
                assert path.read_text() == server + config
                assert not any((home / f).exists() for f in ('auth', 'users.json', 'spaces.json', 'first-access.json'))
                outcomes[name] = result['stderr'].strip()
    return outcomes


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--applications', action='store_true', help='Audit independent login, gateway, routing and platform choices')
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
    fresh = dict(env, GOMODCACHE=str(out / 'sdk-module-cache')) if not args.applications else env
    if not args.applications:
        run('sdk-download', ['go', 'mod', 'download', '-json', 'github.com/RussellLuo/gordis/build@' + SDK], ROOT / 'build', fresh)
    builder = out / 'teamx-build'
    run('builder', ['go', 'build', '-mod=readonly', '-o', builder, './cmd/teamx-build'], ROOT / 'build', fresh)
    run('sdk-verify', ['go', 'mod', 'verify'], ROOT / 'build', fresh)
    summary = {'combinations': [], 'sdk_resolution': 'pinned version, no replacement', 'fresh_cache': not args.applications,
               'head': run('head', ['git', 'rev-parse', 'HEAD']).strip()}
    cases = []
    if args.applications:
        cases = [('local', ['gitlab', 'lark'], ['teamx/auth/local'], None),
                 ('personal', ['gitlab'], [], None),
                 ('login', [], ['teamx/auth/opencsg'], None),
                 ('auto', [], [], 'opencsg-auto'),
                 ('all', [], DEFAULT_APPLICATIONS, None)]
    else:
        for mask in (7, 0, 1, 2, 4, 3, 5, 6, 8):
            platforms = [p for i, p in enumerate(gate.PROVIDERS) if mask & 1 << i]
            cases.append(('lark-external', ['lark'], None, None) if mask == 8 else
                         ('-'.join(platforms) or 'none', platforms, None, None))
    for name, selected, applications, routing in cases:
        external = name == 'lark-external'
        print('checking ' + name, flush=True)
        cell = out / name
        cell.mkdir()
        value = {'schema_version': 1, 'teamx_version': 'v0.0.0', 'platforms': selected}
        if applications is not None:
            value.update(application_plugins=applications, resource_variant='selected/v1')
        if routing:
            value['model_routing'] = routing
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
            row.update(evidence(records, binary, result, selected, applications))
            if applications is not None:
                run(name + '-verify', [builder, '-recipe', recipe, '-source', ROOT,
                    '-verify-binary', binary, '-build-record', records])
                if name == 'all':
                    # Same platform and routing choices, different application capabilities.
                    login_record = json.loads((out / 'login-build.json').read_text())
                    swapped = json.loads(login_record['stdout'])['RecordPath']
                    run('swapped-record', [builder, '-recipe', recipe, '-source', ROOT,
                        '-verify-binary', binary, '-build-record', swapped], expected=1)
                    rejection = json.loads((out / 'swapped-record.json').read_text())
                    assert 'candidate composition/recipe differs' in rejection['stderr'], rejection
                row['login_config'] = check_login_config(cell, binary, env, applications)
            row['smoke'] = gate.smoke(cell, binary, env, selected, external, guidance=True,
                                      model_routing=routing, application_plugins=applications)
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
    if not args.applications:
        subprocess.run(['go', 'clean', '-modcache'], env=fresh, check=True)
    print(out / 'summary.json', flush=True)
    return 0 if summary['status'] == 'passed' else 1


if __name__ == '__main__':
    raise SystemExit(main())
