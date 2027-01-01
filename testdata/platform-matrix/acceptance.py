#!/usr/bin/env python3
"""Audit public platform compositions; retain failures and evidence per cell.

This is the P2r.2 product-entry gate, not P5 packaging or real-provider acceptance.
"""
import argparse
import collections
import hashlib
import json
import os
import re
from pathlib import Path
import selectors
import shlex
import subprocess
import time
import urllib.error
import urllib.parse
import urllib.request

PROVIDERS = ('gitlab', 'lark', 'scion', 'gmail')
CHANNELS = {'gitlab': ('events', 'todos'), 'lark': ('messages',), 'scion': ('workitems',), 'gmail': ('messages',)}
LABELS = {'gitlab': 'GitLab', 'lark': 'Lark', 'scion': 'Scion', 'gmail': 'Gmail'}
PREFIX = 'github.com/go-aie/teamx/'
# These checks constrain selected native value contracts. They never exempt
# their packages from the unselected-provider dependency gate below.
NATIVE_VALUE_CONTRACTS = {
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
    for provider in PROVIDERS:
        for prefix in (f'builtin/platforms/{provider}', f'internal/app/builtinplatforms/{provider}',
                       f'internal/platform/{provider}', f'internal/platform/{provider}oauth'):
            base = PREFIX + prefix
            if package == base or package.startswith(base + '/'):
                return provider
    if package == PREFIX + 'internal/platform/larkauth':
        return 'lark'
    if package == PREFIX + 'internal/platform/gitlabauth':
        return 'gitlab'
    if package == PREFIX + 'internal/platform/scionauth':
        return 'scion'
    if package == PREFIX + 'internal/workspace/scion' or package.startswith(PREFIX + 'internal/workspace/scion/'):
        return 'scion'
    return None


def dependencies(packages, selected, entry="example.com/teamx-platform-matrix/cmd/teamx"):
    for package in packages:
        if package['ImportPath'] in NATIVE_VALUE_CONTRACTS:
            for imported in package.get('Imports', []):
                assert not (imported in ('os', 'syscall') or
                            imported.startswith(('os/', 'syscall/'))), (package['ImportPath'], imported)
            for dep in package.get('Deps', []):
                assert not (('.' in dep.split('/')[0] and dep not in NATIVE_VALUE_CONTRACTS[package['ImportPath']]) or
                            dep in ('net', 'os/exec', 'net/http') or dep.startswith('net/http/')), (package['ImportPath'], dep)
    graph = {p['ImportPath']: p.get('Imports', []) for p in packages}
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


def source_inputs(packages, root):
    inputs = {}
    for package in packages:
        directory = Path(package.get('Dir', '/'))
        if not directory.is_relative_to(root):
            continue
        for name in package.get('GoFiles', []) + package.get('CgoFiles', []) + package.get('EmbedFiles', []):
            path = directory / name
            inputs[str(path.relative_to(root))] = hashlib.sha256(path.read_bytes()).hexdigest()
    return dict(sorted(inputs.items()))


def m1_query_probe(cell, binary, env, packages, selected):
    """One migrated family only. Retain the other Room implementations visibly."""
    allowed = json.loads((Path(__file__).with_name('m1-residuals.json')).read_text())
    for key in ('room_provider_files', 'room_handler_methods', 'unselected_contract_packages'):
        assert allowed[key] == [], 'completed migration allowlist must stay empty: ' + key
    result = command(['go', 'tool', 'nm', str(binary)], cell, env)
    assert result['exit'] == 0, result['stderr']
    (cell / 'go-tool-nm.txt').write_text(result['stdout'])
    symbols = {line.split()[-1] for line in result['stdout'].splitlines() if line.split()}
    legacy = [PREFIX + 'internal/room.(*roomManager).' + name for name in
              ('serveGitLabProjects', 'listGitLabProjects', 'checkGitLabProjectsLocked')]
    assert not any(symbol in symbols for symbol in legacy), 'replaced project handler retained'
    owned = [PREFIX + 'internal/app/builtinplatforms/gitlab.' + name for name in
             ('decodeProjects', 'projectQuery', 'memberProjectsResult', 'configureProjects')]
    owned += [PREFIX + 'internal/platform/gitlab.' + name for name in ('ListProjects', 'GetProject')]
    for symbol in owned:
        assert (symbol in symbols) == ('gitlab' in selected), symbol
    room = next(p for p in packages if p['ImportPath'] == PREFIX + 'internal/room')
    residual_files = [f for f in room['GoFiles'] if any(v in f for v in PROVIDERS)]
    assert set(residual_files) <= set(allowed['room_provider_files']), residual_files
    handlers = sorted({match.group(1) for symbol in symbols
                       if (match := re.match(re.escape(PREFIX) +
                           r'internal/room\.\(\*(?:roomManager|serverAccess)\)\.(serve(?:GitLab|Lark|Scion)[A-Za-z]+)$', symbol))})
    assert set(handlers) <= set(allowed['room_handler_methods']), handlers
    contract_packages = [p['ImportPath'] for p in packages
                         if any(p['ImportPath'].startswith(PREFIX + 'internal/platform/' + v) for v in PROVIDERS)
                         and owner_of(p['ImportPath']) is None]
    assert set(contract_packages) <= set(allowed['unselected_contract_packages']), contract_packages
    report = {'status': 'passed', 'family': 'GitLab projects M1',
              'selected_symbols': [symbol for symbol in owned if symbol in symbols],
              'residual_room_provider_files': residual_files, 'residual_room_handlers': handlers,
              'retained_contract_packages': contract_packages,
              'limits': allowed['shared_consumers_note']}
    save(cell / 'm1-query-probe.json', report)
    return report



def m2d_gmail_probe(cell, binary, env, packages, selected):
    """Gmail is optional independently of all CLI/profile providers."""
    symbols = {line.split()[-1] for line in (cell / 'go-tool-nm.txt').read_text().splitlines() if line.split()}
    closure = [p['ImportPath'] for p in packages if owner_of(p['ImportPath']) == 'gmail']
    assert bool(closure) == ('gmail' in selected), closure
    owned = [PREFIX + 'internal/platform/gmail.' + name for name in ('Begin', 'Refresh', '(*Reader).Read', '(*Source).NewRunner')]
    for symbol in owned:
        assert (symbol in symbols) == ('gmail' in selected), symbol
    help_result = command([str(binary), 'platforms', 'connect', 'start', '--help'], cell, env)
    assert help_result['exit'] == 0, help_result
    for marker in ('Gmail', '--only-platform', '--notifications', '--account-username EMAIL'):
        assert (marker in help_result['stdout']) == ('gmail' in selected), (marker, help_result)
    data = binary.read_bytes()
    for marker in (b'Gmail personal Desktop OAuth', b'Configure the Google Desktop application once in Settings',
                   b'Gmail personal read-only REST tools'):
        assert (marker in data) == ('gmail' in selected), marker
    report = {'status': 'passed', 'family': 'M2d Gmail selected authorization/read/notification boundary',
              'native_dependency_closure': closure, 'selected_symbols': [s for s in owned if s in symbols],
              'native_connection_help_selected': 'gmail' in selected}
    save(cell / 'm2d-gmail-probe.json', report)
    return report


def m2c_lark_probe(cell, binary, env, packages, selected):
    """Full native closure, original API family, member grammar and UI gate."""
    symbols = {line.split()[-1] for line in (cell / 'go-tool-nm.txt').read_text().splitlines() if line.split()}
    legacy = ('serveLarkRead', 'readLark', 'serveLarkChats', 'listLarkChats', 'checkLarkChatsLocked',
              'serveLarkAuth', 'serveLarkAuthQRCode', 'startLarkSetupLocked', 'runLarkSetup',
              'runLarkAuth', 'startLarkAuthorizeLocked', 'completeLarkAuthorizationLocked',
              'startLarkConnectLocked', 'cancelLarkConnectLocked', 'configureLarkNotification',
              'currentLarkForTargetLocked')
    for name in legacy:
        assert PREFIX + 'internal/room.(*roomManager).' + name not in symbols, name
    owned = [PREFIX + 'internal/app/builtinplatforms/lark.' + name for name in
             ('projectActionTarget', 'projectActionReceipt', 'ToolGrantPlan',
              'bindProfileAuthorization', 'validAuthorizationTargets',
              'configureRangeFlags', 'projectMemberCapabilities')]
    for symbol in owned:
        assert (symbol in symbols) == ('lark' in selected), symbol
    closure = [p['ImportPath'] for p in packages if owner_of(p['ImportPath']) == 'lark']
    assert bool(closure) == ('lark' in selected), closure
    help_result = command([str(binary), 'platforms', '--help'], cell, env)
    assert help_result['exit'] == 0, help_result
    chats = re.search(r'^  chats\s+', help_result['stdout'], re.MULTILINE) is not None
    assert chats == ('lark' in selected), help_result
    member_help = command([str(binary), 'platforms', 'member', 'notifications', '--help'], cell, env)
    assert member_help['exit'] == 0, member_help
    for flag in ('--group-message-mode', '--private-scope', '--add-chat-id', '--group-at-me'):
        assert (flag.lstrip('-') in member_help['stdout'] + member_help['stderr']) == ('lark' in selected), flag
    report = {'status': 'passed', 'family': 'M2c full Lark platform boundary',
              'removed_room_symbols': list(legacy), 'selected_symbols': [s for s in owned if s in symbols],
              'native_dependency_closure': closure, 'chats_command_selected': chats,
              'member_notification_grammar_selected': 'lark' in selected}
    save(cell / 'm2c-lark-probe.json', report)
    return report

def m2a_scion_probe(cell, binary, env, packages, selected):
    symbols = {line.split()[-1] for line in (cell / 'go-tool-nm.txt').read_text().splitlines() if line.split()}
    legacy = ('serveScionAuth', 'logoutScionLocked', 'listScionRepositories',
              'checkScionRepositoriesLocked', 'serveScionRepositories',
              'configureScionNotification', 'reserveScionMemberNotificationsLocked',
              'advanceScionWorkspace', 'serveScionWorkspaceRetry')
    assert not any(PREFIX + 'internal/room.(*roomManager).' + name in symbols for name in legacy)
    owned = [PREFIX + 'internal/app/builtinplatforms/scion.' + name for name in
             ('(*authentication).Authenticate', '(*authentication).Cleanup', 'decodeRepositories',
              'configureRepositoryDraft', 'normalizeWorkspace')]
    owned += [PREFIX + 'internal/platform/scion.' + name for name in
              ('Login', 'Logout', 'ListRepositories', 'ReadRepository', 'VerifyRepository')]
    for symbol in owned:
        assert (symbol in symbols) == ('scion' in selected), symbol
    closure = [p['ImportPath'] for p in packages if owner_of(p['ImportPath']) == 'scion']
    assert bool(closure) == ('scion' in selected), closure
    report = {'status': 'passed', 'selected_symbols': [s for s in owned if s in symbols],
              'scion_packages': closure, 'legacy_room_symbols': []}
    save(cell / 'm2a-scion-probe.json', report)
    return report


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


def m2b_migrated_families_probe(cell, selected, packages=None):
    """Full GitLab boundary: production graph, actual symbols and migrated owners."""
    symbols = {line.split()[-1] for line in (cell / 'go-tool-nm.txt').read_text().splitlines() if line.split()}
    core = [s for s in symbols if s.startswith(PREFIX + 'internal/room.') or s.startswith(PREFIX + 'internal/platform/registry.')]
    # These CLI bridges validate frozen generic selection evidence and delegate
    # patch construction/validation to the selected NotificationGroup. They do
    # not implement native GitLab handlers or import the native provider. The
    # package/ownership gates below still exclude native code from empty core.
    selection_bridges = {PREFIX + 'internal/room.' + name for name in
                         ('gitlabMemberSelectionApplication', 'platformMemberFromGitLabSelection')}
    assert not any(re.search('GitLab|gitlab', s) for s in core if s not in selection_bridges), 'native GitLab handler/rule in common owners'
    owned = [PREFIX + 'internal/app/builtinplatforms/gitlab.' + name for name in
             ('prepareLogin', '(*Authorization).Run', '(*Authorization).callback',
              '(*Authorization).complete', 'startConnection', 'groupConfigApplied',
              'upgradeGroupSettings', 'normalizeWorkspace', 'projectActionTarget', 'projectActionReceipt')]
    owned += [PREFIX + 'internal/platform/gitlaboauth.' + name for name in ('Open', '(*Catalog).Update')]
    for symbol in owned:
        assert (symbol in symbols) == ('gitlab' in selected), symbol
    closure = [] if packages is None else [p['ImportPath'] for p in packages if owner_of(p['ImportPath']) == 'gitlab']
    if packages is not None:
        assert bool(closure) == ('gitlab' in selected), closure
    report = {'status': 'passed', 'family': 'M2b complete GitLab platform boundary',
              'selected_symbols': [s for s in owned if s in symbols], 'native_packages': closure,
              'limits': 'Local product composition; real provider writes, Linux upgrade and daily deployment were not exercised.'}
    save(cell / 'm2b-migrated-families-probe.json', report)
    return report


def smoke(cell, binary, env, selected, external=False, guidance=False, inspect_ui=None, model_routing=None, application_plugins=None):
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
    expected = selected + (['local-example'] if external else [])
    if application_plugins is not None:
        assert catalog['application_plugins'] == sorted(application_plugins), catalog
        expected.extend(plugin.removeprefix('teamx/').replace('/', '-') for plugin in application_plugins)
    if model_routing:
        expected.append(model_routing)
    assert sorted(catalog['extensions']) == sorted(expected), catalog
    assert sorted(t.get('provider', '') for t in catalog['tools'] if t.get('provider')) == sorted(selected), catalog
    assert sorted((n['provider'], n['channel']) for n in catalog['notifications']) == sorted(
        (p, channel) for p in selected for channel in CHANNELS[p]), catalog
    assert list(home.iterdir()) == [], 'static composition acquired resources'
    help_result = command([str(binary), '--help'], cell, runtime_env, 15)
    save(cell / 'help.json', help_result)
    assert help_result['exit'] == 0, help_result
    projects_help = command([str(binary), 'platforms', 'projects', '--help'], cell, runtime_env, 15)
    save(cell / 'projects-help.json', projects_help)
    assert (projects_help['exit'] == 0) == ('gitlab' in selected), projects_help
    if 'gitlab' in selected:
        assert '--page-token' in projects_help['stdout'], projects_help
    for args, flag in ((['platforms', 'member', 'notifications', '--help-all'], 'scion-repository'),
                       (['platforms', 'selection', 'update', '--help'], 'repository-created-at-ms')):
        result = command([str(binary)] + args, cell, runtime_env, 15)
        assert result['exit'] == 0, result
        assert (flag in result['stderr'] + result['stdout']) == ('scion' in selected), result
    declaration = ', '.join(sorted(selected)) or 'none'
    assert 'Selected platform declarations: ' + declaration in help_result['stdout'], help_result['stdout']
    assert list(home.iterdir()) == [], 'offline help acquired resources'
    guidance_result = home / 'guidance-calls.json'
    fixture = cell / 'guidance-acp.py'
    if guidance:
        original = (Path(__file__).resolve().parents[1] / 'external-tool/acp_fixture.py').read_text()
        begin = original.index('  for args,body in ')
        finish = original.index('  path=pathlib.Path', begin)
        commands = [['platforms', 'skill'] + ([] if not topic else ['--topic', topic]) for topic in ('', 'notifications', 'tools', 'selection')]
        if external:
            commands += [['tools', 'list'], ['tools', 'skill', 'local-echo'], ['tools', 'skill', 'local-echo', '--topic', 'stdin-example']]
        original = original[:begin] + "  for args in " + repr(commands) + ":\n   p=subprocess.run([os.environ['TEAMX_CLI']]+args,stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=15)\n   reports.append({'args':args,'code':p.returncode,'stdout':p.stdout.decode(),'stderr':p.stderr.decode()})\n" + original[finish:]
        fixture.write_text(original)
        fixture.chmod(0o700)
    teams = home / 'teams' / 'matrix'
    teams.mkdir(parents=True)
    save(teams / 'team.json', {'id': 'matrix', 'name': 'Matrix', 'description': 'Isolated public entry acceptance',
        'opening_message': 'No model is executed.', 'runtime': {
            'dsh': {'binary_path': str(fixture) if guidance else '/usr/bin/false', 'artifact': {'source': 'unused-offline', 'version': '1'}},
            'model': {'protocol': 'openai-completions', 'base_url': 'http://127.0.0.1:1/v1',
                      'model_id': 'fixture' if guidance else 'unused', 'api_key_env': 'TEAMX_MATRIX_FIXTURE_KEY'}},
        'members': [{'id': 'A', 'name': 'A', 'instructions': 'No model is executed.'}]})
    (home / 'token').write_text(TOKEN)
    (home / 'token').chmod(0o600)
    config = home / 'config.toml'
    config.write_text('[server]\nlisten="127.0.0.1:0"\ndata_dir="./data"\nteams_dir="./teams"\n'
        '[access]\noperator_id="' + OWNER + '"\nlogin_enabled=true\nadmin_token_file="./token"\n'
        '[env]\nTEAMX_MATRIX_FIXTURE_KEY="unused-offline-only"\n' +
        ('TEAMX_EXTERNAL_RESULT=' + json.dumps(str(guidance_result)) + '\n' if guidance else '') +
        ''.join(key + '=' + json.dumps(value) + '\n' for key, value in program_values.items()))
    config.chmod(0o600)
    control_help = command([str(binary), 'access', 'gitlab-applications', '--help'], cell, runtime_env)
    assert (control_help['exit'] == 0) == ('gitlab' in selected), control_help
    connect_help = command([str(binary), 'platforms', 'connect', 'start', '--help'], cell, runtime_env)
    assert connect_help['exit'] == 0, connect_help
    assert ('--application-id' in connect_help['stdout']) == bool({'gitlab', 'gmail'} & set(selected)), connect_help
    assert ('--account-username' in connect_help['stdout']) == bool({'gitlab', 'gmail'} & set(selected)), connect_help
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
            if inspect_ui:
                report['embedded_resources'] = inspect_ui(ready['endpoint'])

            def request(path, body=None):
                data = None if body is None else json.dumps(body).encode()
                req = urllib.request.Request(ready['endpoint'] + path, data=data,
                        headers={'Authorization': 'Bearer ' + TOKEN, 'Content-Type': 'application/json'})
                with urllib.request.urlopen(req, timeout=20) as response:
                    return json.load(response)

            query_routes = {}
            for path in ('/v1/platform/gitlab/projects', '/v1/platforms/projects', '/v1/platforms/member/projects'):
                req = urllib.request.Request(ready['endpoint'] + path,
                    headers={'Authorization': 'Bearer ' + TOKEN})
                try:
                    with urllib.request.urlopen(req, timeout=10) as response:
                        status = response.status
                except urllib.error.HTTPError as error:
                    status = error.code
                assert status == (405 if 'gitlab' in selected else 404), (path, status)
                query_routes[path] = status
            report['m1_query_routes'] = query_routes
            group_routes = ['/v1/platforms/gitlab/' + a for a in
                            ('prepare', 'initialize', 'applications', 'login', 'status', 'cancel', 'logout', 'connect')]
            group_routes += ['/v1/platform/gitlab/notifications' + a for a in ('', '/configure', '/sync')]
            report['m2b_routes'] = {}
            for path in group_routes:
                req = urllib.request.Request(ready['endpoint'] + path, headers={'Authorization': 'Bearer ' + TOKEN})
                try:
                    with urllib.request.urlopen(req, timeout=10) as response:
                        status = response.status
                except urllib.error.HTTPError as error:
                    status = error.code
                assert (status != 404) == ('gitlab' in selected), (path, status)
                report['m2b_routes'][path] = status

            routes = ['/v1/platform/scion/repositories', '/v1/platform/scion/workspace/retry']
            routes += ['/v1/platforms/scion/' + a for a in ('discover', 'login', 'status', 'cancel', 'logout')]
            report['m2a_scion_routes'] = {}
            for path in routes:
                req = urllib.request.Request(ready['endpoint'] + path, headers={'Authorization': 'Bearer ' + TOKEN})
                try:
                    with urllib.request.urlopen(req, timeout=10) as response:
                        status = response.status
                except urllib.error.HTTPError as error:
                    status = error.code
                assert status == (405 if 'scion' in selected else 404), (path, status)
                report['m2a_scion_routes'][path] = status
            lark_routes = ['/v1/platforms/lark/' + a for a in
                           ('discover', 'setup', 'login', 'permissions', 'logout', 'status', 'cancel', 'qrcode')]
            lark_routes += ['/v1/platform/lark/' + a for a in
                            ('messages', 'message', 'target', 'chats', 'notifications', 'notifications/configure', 'notifications/sync')]
            lark_routes += ['/v1/platforms/chats']
            report['m2c_lark_routes'] = {}
            for path in lark_routes:
                req = urllib.request.Request(ready['endpoint'] + path, headers={'Authorization': 'Bearer ' + TOKEN})
                try:
                    with urllib.request.urlopen(req, timeout=10) as response:
                        status = response.status
                except urllib.error.HTTPError as error:
                    status = error.code
                assert (status != 404) == ('lark' in selected), (path, status)
                report['m2c_lark_routes'][path] = status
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
            assert sorted(t.get('provider', '') for t in bindings['catalog'] if t.get('provider')) == sorted(selected), bindings
            # Read actual member-bound guidance through the public endpoints.
            cli_env = dict(runtime_env, TEAMX_ENDPOINT=ready['endpoint'], TEAMX_ADMIN_TOKEN_FILE=str(home / 'token'))
            members = command([str(binary), 'member', 'list', '--room', identity['room_id'], '--json'], home, cli_env, 20)
            assert members['exit'] == 0, members
            member = json.loads(members['stdout'])['members'][0]
            if external:
                binding = {'agent_id': member['agent_id'], 'membership_id': member['membership_id'], 'tool': 'local-echo'}
                bound = request('/v1/tools/bind', dict(common, **identity, expected_binding_revision=0, binding=binding, enabled=True))
                assert len(bound['bindings']) == 1, bound
            if guidance:
                def human(args):
                    value = command([str(binary)] + args, home, cli_env, 25)
                    assert value['exit'] == 0, value
                    return value
                human(['member', 'run', '--room', identity['room_id'], '--agent', member['agent_id']])
                human(['send', '--room', identity['room_id'], '--text', 'Read deterministic offline guidance', '--id', 'matrix-guidance'])
                deadline = time.monotonic() + 30
                while not guidance_result.exists():
                    assert time.monotonic() < deadline, log_path.read_text()
                    time.sleep(.05)
                reports = json.loads(guidance_result.read_text())
                assert all(r['code'] == 0 for r in reports), reports
                for item in reports[:4]:
                    for provider in PROVIDERS:
                        marker = LABELS[provider]
                        if provider not in selected:
                            assert marker not in item['stdout'], (provider, item)
                report['effective_guidance'] = 'passed'
                if external:
                    discovered = json.loads(reports[4]['stdout'])
                    assert [t['name'] for t in discovered] == ['local-echo'], discovered
                    assert discovered[0]['skill_topics'] == ['stdin-example'], discovered
                    for item in reports[5:]:
                        assert 'tools run local-echo' in item['stdout'] and '{{ENTRY}}' not in item['stdout'], item
                    report['external_skill'] = 'passed'
                human(['member', 'pause', '--room', identity['room_id'], '--agent', member['agent_id'], '--cancel'])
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
    selection = parser.add_mutually_exclusive_group()
    selection.add_argument('--platforms', nargs='*', choices=PROVIDERS,
                        help='Check only this platform set; omit to check all eight combinations.')
    selection.add_argument('--all-combinations', action='store_true',
                           help='M3 joint gate: check all 16 selections of the four built-in platforms.')
    args = parser.parse_args()
    root, out = Path(args.teamx_root).resolve(), Path(args.output).resolve()
    out.mkdir(mode=0o700, parents=True, exist_ok=False)
    env = {k: v for k, v in os.environ.items() if not k.startswith(('TEAMX_', 'DSH_', 'GITLAB_', 'SCION_', 'LARK_', 'FEISHU_'))}
    env['GOWORK'] = 'off'
    result = {'teamx_root': str(root), 'go_version': command(['go', 'version'], root, env)['stdout'].strip(),
              'head': command(['git', 'rev-parse', 'HEAD'], root, env)['stdout'].strip(),
              'dirty': command(['git', 'status', '--porcelain'], root, env)['stdout'], 'combinations': []}
    # Keep the complete configuration first, followed by the empty and subset products.
    masks = (7, 0, 1, 2, 4, 3, 5, 6)
    if args.all_combinations:
        masks = (15,) + tuple(range(15))
    elif args.platforms is not None:
        masks = (sum(1 << i for i, p in enumerate(PROVIDERS) if p in args.platforms),)
    result['expected_combinations'] = len(masks)
    result['selection_mode'] = 'all-four-platforms' if args.all_combinations else 'explicit' if args.platforms is not None else 'original-eight'
    shared_inputs = {}
    for mask in masks:
        selected = sorted(p for i, p in enumerate(PROVIDERS) if mask & 1 << i)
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
            inputs = source_inputs(packages, root)
            for path, digest in inputs.items():
                assert shared_inputs.setdefault(path, digest) == digest, 'production input changed between cells: ' + path
            save(cell / 'source-inputs.json', inputs)
            row['source_inputs_sha256'] = hashlib.sha256(json.dumps(inputs, sort_keys=True).encode()).hexdigest()
            binary = cell / 'teamx'
            built = command(['go', 'build', '-mod=mod', '-o', str(binary), './cmd/teamx'], module, env)
            save(cell / 'build.json', built)
            assert built['exit'] == 0, built['stderr']
            row['build'] = 'passed'
            row['binary_sha256'] = hashlib.sha256(binary.read_bytes()).hexdigest()
            row['m1_query_probe'] = m1_query_probe(cell, binary, env, packages, selected)
            row['m2a_scion_probe'] = m2a_scion_probe(cell, binary, env, packages, selected)
            row['m2c_lark'] = m2c_lark_probe(cell, binary, env, packages, selected)
            row['m2d_gmail'] = m2d_gmail_probe(cell, binary, env, packages, selected)
            row['m2b_migrated_families_probe'] = m2b_migrated_families_probe(cell, selected, packages)
            row['smoke'] = smoke(cell, binary, env, selected)
            assert source_inputs(packages, root) == inputs, 'production inputs changed during acceptance'
            row['status'] = 'failed' if row['dependency_gate'] == 'failed' else 'smoke-passed'
        except Exception as error:
            row['status'] = 'failed'
            row['error'] = repr(error)
        result['combinations'].append(row)
        save(cell / 'result.json', row)
        save(out / 'result.json', result)
        print(name + ': ' + row['status'] + (': ' + row['error'] if 'error' in row else ''), flush=True)
    result['status'] = 'failed' if any(c['status'] == 'failed' for c in result['combinations']) else 'smoke-passed'
    actual_sets = {tuple(c['selected']) for c in result['combinations']}
    result['unique_combinations'] = len(actual_sets)
    assert len(actual_sets) == len(masks), 'incomplete or duplicate selections'
    assert all((root / path).is_file() and hashlib.sha256((root / path).read_bytes()).hexdigest() == digest
               for path, digest in shared_inputs.items()), 'production inputs changed after a cell completed'
    result['limits'] = ['No real provider accounts, models or remote business writes.',
                        'No populated-account worker, credential recovery or saved-data acceptance in this fresh-root smoke.',
                        'No filesystem tracing of CLI existence probes; native execution tripwires only.',
                        'P5 resources, packaging and archives are outside this gate.']
    save(out / 'result.json', result)
    print(json.dumps({'status': result['status'], 'result': str(out / 'result.json')}), flush=True)
    return 1 if result['status'] == 'failed' else 0


if __name__ == '__main__':
    raise SystemExit(main())
