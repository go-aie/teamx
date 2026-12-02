#!/usr/bin/env python3
"""Audit eight public platform compositions; retain failures and evidence per cell.

This is the P2r.2 product-entry gate, not P5 packaging or real-provider acceptance.
"""
import argparse
import collections
import hashlib
import json
import os
from pathlib import Path
import selectors
import shlex
import subprocess
import time
import urllib.error
import urllib.parse
import urllib.request

PROVIDERS = ('gitlab', 'lark', 'scion')
CHANNELS = {'gitlab': ('events', 'todos'), 'lark': ('messages',), 'scion': ('workitems',)}
PREFIX = 'github.com/go-aie/teamx/'
PURE_VALUE_PACKAGES = {
    PREFIX + 'internal/platform/gitlab/types': set(),
    PREFIX + 'internal/platform/lark/types': {PREFIX + 'internal/platform', PREFIX + 'internal/identity'},
    PREFIX + 'internal/platform/scion/types': set(),
    PREFIX + 'internal/workspace/scion/config': {PREFIX + 'internal/workspace'},
}
OWNER = 'owner_' + '1' * 32
TOKEN = 'isolated-platform-matrix-only-12345'


def save(path, value):
    path.write_text(json.dumps(value, ensure_ascii=False, indent=2) + '\n')


def command(argv, cwd, env, timeout=180):
    start = time.monotonic()
    p = subprocess.run(argv, cwd=cwd, env=env, capture_output=True, timeout=timeout)
    return {'args': argv, 'exit': p.returncode, 'seconds': round(time.monotonic() - start, 3),
            'stdout': p.stdout.decode(), 'stderr': p.stderr.decode()}


def objects(raw):
    decoder = json.JSONDecoder()
    while raw.strip():
        value, n = decoder.raw_decode(raw.lstrip())
        yield value
        raw = raw.lstrip()[n:]


def owner_of(package):
    if package in PURE_VALUE_PACKAGES:
        return None  # Exact value package; dependencies() verifies its closure below.
    for provider in PROVIDERS:
        for prefix in (f'builtin/platforms/{provider}', f'internal/app/builtinplatforms/{provider}',
                       f'internal/platform/{provider}', f'internal/platform/{provider}oauth'):
            base = PREFIX + prefix
            if package == base or package.startswith(base + '/'):
                if package.startswith(PREFIX + f'internal/platform/{provider}/settings'):
                    continue  # Pure persisted values; not a native runtime implementation.
                return provider
    if package == PREFIX + 'internal/workspace/scion' or package.startswith(PREFIX + 'internal/workspace/scion/'):
        return 'scion'
    return None


def dependencies(packages, selected):
    for package in packages:
        if package['ImportPath'] in PURE_VALUE_PACKAGES:
            for imported in package.get('Imports', []):
                assert not (imported in ('os', 'syscall') or
                            imported.startswith(('os/', 'syscall/'))), (package['ImportPath'], imported)
            for dep in package.get('Deps', []):
                assert not (('.' in dep.split('/')[0] and dep not in PURE_VALUE_PACKAGES[package['ImportPath']]) or
                            dep in ('net', 'os/exec', 'net/http') or dep.startswith('net/http/')), (package['ImportPath'], dep)
    graph = {p['ImportPath']: p.get('Imports', []) for p in packages}
    entry = 'example.com/teamx-platform-matrix/cmd/teamx'
    paths, pending = {entry: [entry]}, collections.deque([entry])
    while pending:
        parent = pending.popleft()
        for child in graph.get(parent, []):
            if child not in paths:
                paths[child] = paths[parent] + [child]
                pending.append(child)
    violations = []
    for package in sorted(graph):
        provider = owner_of(package)
        if provider and provider not in selected:
            violations.append({'provider': provider, 'package': package, 'chain': paths.get(package, [])})
    return violations


def main_source(selected):
    imports = '\n'.join(f'    "{PREFIX}builtin/platforms/{p}"' for p in selected)
    values = ', '.join(f'{p}.Extension()' for p in selected)
    return f'''package main
import (
    "fmt"
    "os"
    "{PREFIX}boot"
    "{PREFIX}extension"
{imports}
)
func main() {{
    selected, err := extension.Compose({values})
    if err == nil {{ err = boot.Run(selected, os.Args[1:], os.Stdout, os.Stderr) }}
    if err != nil {{ fmt.Fprintln(os.Stderr, err); os.Exit(1) }}
}}
'''


def smoke(cell, binary, env, selected):
    home = cell / 'home'
    home.mkdir(mode=0o700)
    native = cell / 'native'
    native.mkdir()
    calls = cell / 'native-calls.log'
    for name in ('glab', 'teamx-gitlab', 'lark-cli', 'scn', 'teamx-scion'):
        script = native / name
        script.write_text('#!/bin/sh\nprintf "%s\\n" "$0 $*" >> ' + shlex.quote(str(calls)) + '\nexit 91\n')
        script.chmod(0o700)
    runtime_env = dict(env, HOME=str(home), PATH=str(native) + os.pathsep + env.get('PATH', ''))
    # Bind every platform program to an isolated tripwire. Nothing can use a
    # developer's CLI installation or credentials during this no-account smoke.
    overrides = {'TEAMX_GLAB_BIN': 'glab', 'TEAMX_GITLAB_BIN': 'teamx-gitlab',
                 'TEAMX_LARK_BIN': 'lark-cli', 'TEAMX_SCN_BIN': 'scn', 'TEAMX_SCION_BIN': 'teamx-scion'}
    program_values = {key: str(native / value) for key, value in overrides.items()}
    runtime_env.update(program_values)
    checked = command([str(binary), 'extensions', 'check'], cell, runtime_env, 15)
    save(cell / 'extensions-command.json', checked)
    assert checked['exit'] == 0, checked['stderr']
    catalog = json.loads(checked['stdout'])
    save(cell / 'extensions.json', catalog)
    assert sorted(catalog['extensions']) == sorted(selected), catalog
    assert sorted(t['provider'] for t in catalog['tools']) == sorted(selected), catalog
    assert sorted((n['provider'], n['channel']) for n in catalog['notifications']) == sorted(
        (p, channel) for p in selected for channel in CHANNELS[p]), catalog
    assert list(home.iterdir()) == [], 'static composition acquired resources'
    help_result = command([str(binary), '--help'], cell, runtime_env, 15)
    save(cell / 'help.json', help_result)
    assert help_result['exit'] == 0, help_result
    declaration = ', '.join(sorted(selected)) or 'none'
    assert 'Selected platform declarations: ' + declaration in help_result['stdout'], help_result['stdout']
    assert list(home.iterdir()) == [], 'offline help acquired resources'
    teams = home / 'teams' / 'matrix'
    teams.mkdir(parents=True)
    save(teams / 'team.json', {'id': 'matrix', 'name': 'Matrix', 'description': 'Isolated public entry acceptance',
        'opening_message': 'No model is executed.', 'runtime': {
            'dsh': {'binary_path': '/usr/bin/false', 'artifact': {'source': 'unused-offline', 'version': '1'}},
            'model': {'protocol': 'openai-completions', 'base_url': 'http://127.0.0.1:1/v1',
                      'model_id': 'unused', 'api_key_env': 'TEAMX_MATRIX_FIXTURE_KEY'}},
        'members': [{'id': 'A', 'name': 'A', 'instructions': 'No model is executed.'}]})
    (home / 'token').write_text(TOKEN)
    (home / 'token').chmod(0o600)
    config = home / 'config.toml'
    config.write_text('[server]\nlisten="127.0.0.1:0"\ndata_dir="./data"\nteams_dir="./teams"\n'
        '[access]\noperator_id="' + OWNER + '"\nlogin_enabled=true\nadmin_token_file="./token"\n'
        '[env]\nTEAMX_MATRIX_FIXTURE_KEY="unused-offline-only"\n' +
        ''.join(key + '=' + json.dumps(value) + '\n' for key, value in program_values.items()))
    config.chmod(0o600)
    report = {'static_registration': 'passed', 'help': 'passed', 'selected': selected}
    log_path = cell / 'server.log'
    with log_path.open('wb') as log:
        process = subprocess.Popen([str(binary), 'serve', '--config', str(config)], cwd=home,
                                   env=runtime_env, stdout=subprocess.PIPE, stderr=log)
        try:
            with selectors.DefaultSelector() as selector:
                selector.register(process.stdout, selectors.EVENT_READ)
                assert selector.select(30), 'readiness timed out'
                line = process.stdout.readline()
            assert line, log_path.read_text()
            ready = json.loads(line)
            save(cell / 'ready.json', ready)

            def request(path, body=None):
                data = None if body is None else json.dumps(body).encode()
                req = urllib.request.Request(ready['endpoint'] + path, data=data,
                        headers={'Authorization': 'Bearer ' + TOKEN, 'Content-Type': 'application/json'})
                with urllib.request.urlopen(req, timeout=20) as response:
                    return json.load(response)

            common = {'service_epoch': ready['service_epoch'], 'caller': {'kind': 'human', 'id': OWNER}}
            query = urllib.parse.urlencode({'service_epoch': ready['service_epoch'], 'caller_id': OWNER})
            platforms = request('/v1/platforms?' + query)
            save(cell / 'platforms.json', platforms)
            assert sorted(g['provider'] for g in platforms['platform_guidance']) == sorted(selected), platforms
            assert platforms['platforms'] == [], platforms
            room = request('/v1/rooms/create', dict(common, team_id='matrix', create_id='matrix', name='Matrix'))
            identity = {key: room[key] for key in ('room_id', 'room_instance')}
            save(cell / 'room.json', room)
            opened = request('/v1/rooms/open', dict(common, **identity, open_id='matrix-open'))
            deadline = time.monotonic() + 25
            while opened['status'] == 'running':
                assert time.monotonic() < deadline, opened
                time.sleep(.05)
                opened = request('/v1/rooms/open?' + query + '&open_id=matrix-open')
            save(cell / 'opened.json', opened)
            assert opened['status'] == 'completed', opened
            room_query = query + '&' + urllib.parse.urlencode(identity)
            bindings = request('/v1/tools/bindings?' + room_query)
            save(cell / 'tools.json', bindings)
            assert sorted(t['provider'] for t in bindings['catalog']) == sorted(selected), bindings
            unavailable = {}
            for provider in PROVIDERS:
                if provider in selected:
                    continue
                try:
                    action = 'applications' if provider == 'gitlab' else 'status'
                    request('/v1/platforms/' + provider + '/' + action + '?' + query)
                    raise AssertionError('unselected platform route accepted: ' + provider)
                except urllib.error.HTTPError as error:
                    payload = error.read().decode()
                    unavailable[provider] = {'status': error.code, 'body': payload}
                    assert error.code in (400, 404), (provider, error.code, payload)
            report.update(startup='passed', room_open='passed', tool_registration='passed',
                          platform_registration='passed', unselected_routes=unavailable)
        finally:
            process.terminate()
            try:
                code = process.wait(timeout=35)
            except subprocess.TimeoutExpired:
                process.kill()
                process.wait()
                raise AssertionError('shutdown did not settle')
            finally:
                process.stdout.close()
            report['server_exit'] = code
            assert code == 0, (code, log_path.read_text())
    paths = sorted(str(p.relative_to(home)) for p in home.rglob('*'))
    save(cell / 'runtime-paths.json', paths)
    report['native_calls'] = calls.read_text().splitlines() if calls.exists() else []
    assert not report['native_calls'], report['native_calls']
    report['native_execution'] = 'none (program path probing is not traced)'
    report['runtime_paths'] = paths
    report['excluded_platform_paths'] = [path for path in paths
        if any(provider not in selected and provider in Path(path).parts for provider in PROVIDERS)]
    assert not report['excluded_platform_paths'], report['excluded_platform_paths']
    return report


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--teamx-root', required=True)
    parser.add_argument('--output', required=True)
    parser.add_argument('--platforms', nargs='*', choices=PROVIDERS,
                        help='Check only this platform set; omit to check all eight combinations.')
    args = parser.parse_args()
    root, out = Path(args.teamx_root).resolve(), Path(args.output).resolve()
    out.mkdir(parents=True, exist_ok=False)
    env = {k: v for k, v in os.environ.items() if not k.startswith(('TEAMX_', 'DSH_', 'GITLAB_', 'SCION_', 'LARK_', 'FEISHU_'))}
    env['GOWORK'] = 'off'
    result = {'teamx_root': str(root), 'go_version': command(['go', 'version'], root, env)['stdout'].strip(),
              'head': command(['git', 'rev-parse', 'HEAD'], root, env)['stdout'].strip(),
              'dirty': command(['git', 'status', '--porcelain'], root, env)['stdout'], 'combinations': []}
    # Keep the complete configuration first, followed by the empty and subset products.
    masks = (7, 0, 1, 2, 4, 3, 5, 6)
    if args.platforms is not None:
        masks = (sum(1 << i for i, p in enumerate(PROVIDERS) if p in args.platforms),)
    for mask in masks:
        selected = [p for i, p in enumerate(PROVIDERS) if mask & 1 << i]
        name = '-'.join(selected) or 'none'
        print('checking ' + name, flush=True)
        cell = out / name
        module = cell / 'module'
        entry = module / 'cmd' / 'teamx'
        entry.mkdir(parents=True)
        (module / 'go.mod').write_text('module example.com/teamx-platform-matrix\n\ngo 1.27\n\nrequire github.com/go-aie/teamx v0.0.0\n')
        source = main_source(selected)
        assert '/internal/' not in source
        (entry / 'main.go').write_text(source)
        row = {'name': name, 'selected': selected, 'entry_sha256': hashlib.sha256(source.encode()).hexdigest()}
        try:
            replaced = command(['go', 'mod', 'edit', '-replace=github.com/go-aie/teamx=' + str(root)], module, env)
            assert replaced['exit'] == 0, replaced['stderr']
            listed = command(['go', 'list', '-mod=mod', '-deps', '-json', './cmd/teamx'], module, env)
            (cell / 'go-list-deps.json').write_text(listed['stdout'])
            assert listed['exit'] == 0, listed['stderr']
            packages = list(objects(listed['stdout']))
            row['excluded_dependency_violations'] = dependencies(packages, selected)
            row['dependency_gate'] = 'failed' if row['excluded_dependency_violations'] else 'passed'
            binary = cell / 'teamx'
            built = command(['go', 'build', '-mod=mod', '-o', str(binary), './cmd/teamx'], module, env)
            save(cell / 'build.json', built)
            assert built['exit'] == 0, built['stderr']
            row['build'] = 'passed'
            row['binary_sha256'] = hashlib.sha256(binary.read_bytes()).hexdigest()
            row['smoke'] = smoke(cell, binary, env, selected)
            row['status'] = 'failed' if row['dependency_gate'] == 'failed' else 'smoke-passed'
        except Exception as error:
            row['status'] = 'failed'
            row['error'] = repr(error)
        result['combinations'].append(row)
        save(cell / 'result.json', row)
        save(out / 'result.json', result)
        print(name + ': ' + row['status'] + (': ' + row['error'] if 'error' in row else ''), flush=True)
    result['status'] = 'failed' if any(c['status'] == 'failed' for c in result['combinations']) else 'smoke-passed'
    result['limits'] = ['No real provider accounts, models or remote business writes.',
                        'No populated-account worker, credential recovery or saved-data acceptance in this fresh-root smoke.',
                        'No filesystem tracing of CLI existence probes; native execution tripwires only.',
                        'P5 resources, packaging and archives are outside this gate.']
    save(out / 'result.json', result)
    print(json.dumps({'status': result['status'], 'result': str(out / 'result.json')}), flush=True)
    return 1 if result['status'] == 'failed' else 0


if __name__ == '__main__':
    raise SystemExit(main())
