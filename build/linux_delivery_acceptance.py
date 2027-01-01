#!/usr/bin/env python3
"""P5b.4 Linux service gate, run inside a disposable systemd container only.

Mount the frozen source at /source, archives read-only at /archives, and a
fresh private evidence directory at /evidence. Never mount a live installation.
The caller owns container creation/removal; no host service command is issued.
"""
import argparse
import hashlib
import http.client
import json
import os
from pathlib import Path
import pwd
import subprocess
import tarfile
import time


def digest(path):
    value = hashlib.sha256()
    with path.open('rb') as stream:
        for block in iter(lambda: stream.read(1 << 20), b''):
            value.update(block)
    return value.hexdigest()


def read(path):
    return json.loads(path.read_text())


def migration_space(home, release, account, profile):
    """Seed a suspended Space while the isolated source service is stopped."""
    users, spaces = read(home / 'users.json'), read(home / 'spaces.json')
    assert not users['users'] and not spaces['spaces']
    owner, sid = 'owner_' + '1' * 32, '2' * 32
    root = home / 'spaces' / sid
    for directory in (home / 'spaces', root, root / 'data', root / 'teams'):
        directory.mkdir(mode=0o700, exist_ok=True)
        os.chown(directory, account.pw_uid, account.pw_gid)
    record = dict(id=sid, owner_user_id=owner, name='Offline migration', version=1, status='active',
                  roots=dict(home=str(root), data=str(root / 'data'), teams=str(root / 'teams')))
    users['source'] = ['opencsg', 'https://iam.opencsg.com']
    users['users'] = [dict(id=owner, auth_version=1, status='active', default_space=record,
                           external_identity=dict(provider=users['source'][0], authority=users['source'][1],
                                                  subject='offline-delivery-only'))]
    spaces['spaces'] = [dict(record, status='suspended', version=2)]
    files = {home / 'users.json': json.dumps(users), home / 'spaces.json': json.dumps(spaces),
             root / 'config.toml': f"""[server]
data_dir = './data'
teams_dir = './teams'
[models]
schema_version = 1
version = 1
[runtime.dsh]
binary_path = '{release}/bin/dsh'
"""}
    if profile == 'opencsg':
        # Synthetic unverified CLI profile, no login or external platform calls.
        files[root / 'data/platform-connections.json'] = Path('/source/testdata/linux-delivery/scion.json').read_text()
    for path, content in files.items():
        path.write_text(content)
        path.chmod(0o600)
        os.chown(path, account.pw_uid, account.pw_gid)
    return {path: digest(path) for path in files}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--archive', required=True, type=Path)
    parser.add_argument('--other', type=Path, help='cross-composition refusal on representative installations')
    parser.add_argument('--next', type=Path)
    parser.add_argument('--migrate-profile', choices=('standard', 'opencsg'))
    parser.add_argument('--srt', action='store_true', help='multi-user SRT instead of personal native')
    parser.add_argument('--srt-probe', type=Path, help='explicit compiled installed DSH/ACP probe')
    parser.add_argument('--restore', action='store_true')
    parser.add_argument('--runtime-only', action='store_true', help='focus final runtime acceptance; archive full smoke owns HTTP/resources')
    args = parser.parse_args()
    assert Path('/.dockerenv').exists() and Path('/proc/1/comm').read_text().strip() == 'systemd'
    assert os.environ.get('TEAMX_P5B4_CONTAINER') == '1' and os.geteuid() == 0
    root, home, evidence = Path('/opt/teamx'), Path('/var/lib/teamx'), Path('/evidence')
    assert not root.exists() and not home.exists(), 'use a fresh disposable container'
    assert not (evidence / 'report.json').exists(), 'preserve prior evidence'
    # Host evidence stays under its private parent; only synthetic container
    # materials are made traversable by the dedicated service account.
    evidence.chmod(0o755)
    for archive in (args.archive, args.other, args.next):
        if archive:
            assert any(archive.resolve().is_relative_to(p) for p in ('/archives', '/next', '/other'))
            assert digest(archive) == Path(str(archive) + '.sha256').read_text().split()[0]
    report = {'status': 'failed', 'target': 'linux-amd64',
              'archive_sha256': digest(args.archive), 'checks': [],
              'deployment': 'multi-user' if args.srt else 'personal',
              'execution': 'srt' if args.srt else 'native', 'real_platforms': False,
              'real_models': False, 'host_reboot': False,
              'scope': 'disposable Ubuntu systemd container; original installer and service CLI'}

    def run(name, argv, ok=True, timeout=600):
        result = subprocess.run(list(map(str, argv)), capture_output=True, text=True, timeout=timeout)
        (evidence / (name + '.json')).write_text(json.dumps(
            {'argv': list(map(str, argv)), 'exit': result.returncode,
             'stdout': result.stdout, 'stderr': result.stderr}, indent=2) + '\n')
        if ok:
            assert result.returncode == 0, name + ': ' + result.stderr[-1500:]
        return result

    cli = root / 'current/bin/teamx'

    def service(name, *argv, ok=True):
        return run(name, [cli, 'service', *argv], ok)

    def login_local(credential):
        # Use the named password path so this exercises the selected verifier.
        conn = http.client.HTTPConnection('127.0.0.1', 18088, timeout=15)
        try:
            conn.request('POST', '/v1/access/login',
                         json.dumps({'name': credential['name'], 'password': credential['token']}),
                         {'Content-Type': 'application/json', 'Host': 'delivery.invalid',
                          'Origin': 'https://delivery.invalid', 'X-Forwarded-Proto': 'https'})
            response = conn.getresponse()
            assert response.status == 200 and response.getheader('Set-Cookie')
            assert json.load(response)['user_id'] == credential['id']
        finally:
            conn.close()

    def state(name):
        value = json.loads(service(name, 'status').stdout)
        assert value['installation_id'] == report['installation_id'], value
        assert value['status'] == ('running' if args.srt else 'setup_required'), value
        assert value['authenticated'] is True
        if args.srt:
            assert value['ready'] is True and value['deployment_mode'] == 'multi-user'
        return value

    def inventory():
        return {str(p.relative_to(home)): (p.stat().st_mode, digest(p))
                for p in sorted(home.rglob('*')) if p.is_file() and not p.is_symlink()}

    try:
        with tarfile.open(args.archive, 'r:gz') as archive:
            stem = args.archive.name.removesuffix('.tar.gz')
            (evidence / 'install.sh').write_bytes(archive.extractfile(stem + '/install.sh').read())
            manifest = json.load(archive.extractfile(stem + '/manifest.json'))
        assert manifest['target'] == report['target'] and manifest['profile'] in ('standard', 'opencsg')
        report['profile'] = manifest['profile']
        report['source_commit'] = manifest['source']['commit']
        report['composition'] = manifest['composition']
        config = "[server]\nlisten = '127.0.0.1:18088'\n"
        local = args.srt and manifest['composition'].get('application_plugins') == ['teamx/auth/local']
        if local:
            config += """access_mode = 'proxy'
public_base_url = 'https://delivery.invalid'
trusted_proxies = ['127.0.0.1']
[profile]
version = 1
bundles = ['managed']
[[profile.instances]]
id = 'login'
plugin = 'teamx/auth/local'
"""
        elif args.srt:
            config += """access_mode = 'proxy'
public_base_url = 'https://delivery.invalid'
trusted_proxies = ['127.0.0.1']
[deployment]
mode = 'multi-user'
[deployment.authentication]
provider = 'opencsg'
issuer = 'https://iam.opencsg.com'
client_id = 'offline-delivery-only'
client_secret_file = '/evidence/oidc-secret'
allowed_subjects = ['offline-delivery-only']
"""
            (evidence / 'oidc-secret').write_text('synthetic-offline-only')
            (evidence / 'oidc-secret').chmod(0o600)
            account = pwd.getpwnam('teamx')
            os.chown(evidence / 'oidc-secret', account.pw_uid, account.pw_gid)
        else:
            config += "[deployment]\nmode = 'personal'\n"
        (evidence / 'initial.toml').write_text(config)
        (evidence / 'initial.toml').chmod(0o600)
        install = ['bash', evidence / 'install.sh', '--archive', args.archive,
                   '--server-root', root, '--home', home, '--bin-dir', '/usr/local/bin',
                   '--user', 'teamx', '--deployment-config', evidence / 'initial.toml']
        if args.srt:
            install += ['--execution', 'srt', '--srt-endpoint', 'http://127.0.0.1:18088']
            if args.srt_probe:
                install += ['--srt-endpoint', 'http://127.0.0.1:18089']
        run('install', install)
        report['installation_id'] = read(root / 'installation.json')['instance_id']
        release = (root / 'current').resolve()
        assert cli.resolve() == release / 'bin/teamx'
        assert read(root / 'service.json')['composition'] == report['composition']
        assert read(root / 'service.json').get('profile', 'standard') == report['profile']
        assert read(release / 'manifest.json') == manifest
        report['installed_binary'] = str(cli.resolve())
        state('initial-status')
        if local:
            # Do not write the one-time credential to the evidence directory.
            credential = json.loads(subprocess.check_output(
                ['runuser', '-u', 'teamx', '--', cli, 'access', 'users', 'create', '--name', 'alice'], timeout=30))
            login_local(credential)
            report['checks'].append('local account creation and named password login')
        properties = run('systemd-properties', ['systemctl', 'show', 'teamx.service',
                         '-p', 'User', '-p', 'MainPID', '-p', 'ActiveState', '-p', 'NoNewPrivileges',
                         '-p', 'CapabilityBoundingSet', '-p', 'AmbientCapabilities']).stdout
        props = dict(line.split('=', 1) for line in properties.splitlines() if '=' in line)
        account = pwd.getpwnam('teamx')
        assert props['User'] == str(account.pw_uid) and account.pw_uid != 0
        assert props['ActiveState'] == 'active'
        process = Path('/proc') / props['MainPID']
        assert process.joinpath('exe').resolve() == cli.resolve()
        assert next(line for line in process.joinpath('status').read_text().splitlines()
                    if line.startswith('Uid:')).split()[1:] == [str(account.pw_uid)] * 4
        if args.srt:
            assert props['NoNewPrivileges'] == 'yes'
            assert props['CapabilityBoundingSet'] == props['AmbientCapabilities'] == ''
            descriptors = list((home / 'execution').glob('*.json'))
            assert descriptors and all(read(p) for p in descriptors), 'installed SRT descriptor'
        report['systemd'] = props
        report['checks'].append('original installer; authenticated status; physical binary and ordinary UID')

        def probe_execution(name, expected, retained=None):
            if not args.srt_probe:
                return
            assert args.srt and any(args.srt_probe.is_relative_to(p) for p in ('/gate', '/probe'))
            physical = retained or cli.resolve().parent.parent
            descriptor = home / 'execution' / (physical.name + '.json')
            target = evidence / name
            # Apply the same kernel constraints as the installed systemd unit.
            run(name, ['setpriv', '--reuid=' + str(account.pw_uid), '--regid=' + str(account.pw_gid),
                       '--init-groups', '--no-new-privs', '--bounding-set=-all', '--inh-caps=-all',
                       '--ambient-caps=-all', args.srt_probe, descriptor, physical, target])
            probe = read(target / 'report.json')
            assert probe['status'] == 'passed' and probe['uid'] == account.pw_uid
            routed = 'github.com/go-aie/teamx/builtin/modelrouting/opencsg' in expected['composition']['entries']
            assert probe['profile'] == expected['profile'] and probe['mock_auto'] == routed
            assert probe['model_turns'] == (4 if routed else 2) and probe['real_model'] is False
            if 'scn' in expected['dependencies']:
                version = run(name + '-scion', ['runuser', '-u', 'teamx', '--', 'env',
                    'PATH=' + str(physical / 'bin') + ':' + str(physical / 'runtime/node/bin'),
                    physical / 'bin/teamx-scion', '--version'])
                assert version.stdout.strip() == read(physical / 'manifest.json')['dependencies']['scn']['expected_version']
            report[name] = probe

        if args.srt_probe:
            os.chown(evidence, account.pw_uid, account.pw_gid)
            probe_execution('srt-initial', manifest)
        if not args.runtime_only:
            # The same installed binary gets an independent offline ACP context to
            # expose ready UI resources and actual member-bound Skills. It never
            # receives the service Home, deployment credentials or real accounts.
            resource_output = evidence / 'resources'
            resource_output.mkdir()
            os.chown(resource_output, account.pw_uid, account.pw_gid)
            # The evidence mount contains synthetic material only. Allow the
            # ordinary account to traverse it, while keeping reports private.
            evidence.chmod(0o755)
            run('installed-resources', ['runuser', '-u', 'teamx', '--', 'python3',
                '/source/build/installed_resources.py', '--release', release, '--output', resource_output])
            report['installed_guidance'] = read(resource_output / 'installed-resources.json')
            report['checks'].append('installed HTTP bytes match SDK; omitted resources 404; effective offline Skills')
        if args.other and not args.migrate_profile:
            report['other_archive_sha256'] = digest(args.other)
            before, current = inventory(), os.readlink(root / 'current')
            refused = service('cross-composition-refusal', 'upgrade', '--archive', args.other,
                              '--backup-dir', '/var/lib/rejected-backup', ok=False)
            assert refused.returncode != 0 and 'cross-composition' in refused.stderr, refused.stderr
            assert not Path('/var/lib/rejected-backup').exists()
            assert before == inventory() and current == os.readlink(root / 'current')
            assert run('pid-after-refusal', ['systemctl', 'show', 'teamx.service', '-p', 'MainPID', '--value']).stdout.strip() == props['MainPID']
            state('status-after-refusal')
            report['checks'].append('cross-composition archive refused before stop/backup; PID/current/Home unchanged')
        token = (home / 'auth/admin-token').read_bytes()
        if args.restore:
            service('backup', 'backup', '--backup-dir', '/var/lib/acceptance-backup')
            stopped = run('stopped-after-backup', ['systemctl', 'is-active', 'teamx.service'], ok=False)
            assert stopped.stdout.strip() == 'inactive'
            if args.migrate_profile:
                saved = migration_space(home, release, account, args.migrate_profile)
                report['space_files'] = {str(path): value for path, value in saved.items()}
            service('start-after-backup', 'start')
            state('status-after-backup')
        if args.next:
            if args.migrate_profile:
                report['migration_target'] = args.migrate_profile
                assert args.restore and args.srt
                with tarfile.open(args.next, 'r:gz') as target:
                    stem = args.next.name.removesuffix('.tar.gz')
                    installer = evidence / 'target-install.sh'
                    installer.write_bytes(target.extractfile(stem + '/install.sh').read())
                    product = json.load(target.extractfile(stem + '/manifest.json'))
                assert product['profile'] == args.migrate_profile
                upgrade = ['bash', installer, '--upgrade', '--archive', args.next, '--server-root', root,
                           '--backup-dir', '/var/lib/upgrade-backup']
                before = inventory()
                pid = ['systemctl', 'show', 'teamx.service', '-p', 'MainPID', '--value']
                original_pid = run('before-implicit-pid', pid).stdout.strip()
                rejected = run('implicit-migration', upgrade, ok=False)
                assert rejected.returncode and 'cross-composition' in rejected.stderr
                assert (root / 'current').resolve() == release and not Path('/var/lib/upgrade-backup').exists()
                assert inventory() == before
                assert run('after-implicit-pid', pid).stdout.strip() == original_pid
                state('after-implicit-refusal')
                if args.other:
                    assert args.migrate_profile == 'opencsg'
                    report['other_archive_sha256'] = digest(args.other)
                    refused = run('scion-dependency', ['bash', installer, '--upgrade', '--archive', args.other,
                                  '--profile', 'standard', '--server-root', root, '--backup-dir', '/var/lib/rejected-backup'], ok=False)
                    assert refused.returncode and 'platform-connections.json' in refused.stderr, refused.stderr
                    assert not Path('/var/lib/rejected-backup').exists()
                    assert (root / 'current').resolve() == release and inventory() == before
                    assert run('after-scion-pid', pid).stdout.strip() == original_pid
                    state('after-scion-refusal')
                    report['checks'].append('standard refused Scion in suspended Space before stop or backup')
                run('migrate', [*upgrade, '--profile', args.migrate_profile])
            else:
                product = manifest
                service('same-composition-upgrade', 'upgrade', '--archive', args.next,
                        '--backup-dir', '/var/lib/upgrade-backup')
            assert (root / 'current').resolve() != release
            state('upgraded-status')
            assert (home / 'auth/admin-token').read_bytes() == token
            report['next_archive_sha256'] = digest(args.next)
            report['checks'].append('real second version upgrade; same installation and admin token')
            selected = read(root / 'current/manifest.json')
            assert selected['profile'] == product['profile'] and selected['composition'] == product['composition']
            registered = read(root / 'service.json')
            assert registered.get('profile', 'standard') == selected['profile'] and registered['composition'] == selected['composition']
            report['next_commit'] = selected['source']['commit']
            service('restart-upgraded', 'restart')
            state('restarted-status')
            if local:
                login_local(credential)
                report['checks'].append('local password and owner preserved across upgrade and restart')
            probe_execution('srt-upgraded', selected)
        if args.migrate_profile:
            assert all(digest(path) == value for path, value in saved.items())
            probe_execution('srt-retained', manifest, release)
            service('backup-migrated', 'backup', '--backup-dir', '/var/lib/migrated-backup')
            migrated = read(Path('/var/lib/migrated-backup/backup.json'))
            assert migrated['current'] == (root / 'current').resolve().name
            assert {p['release'] for p in migrated['programs']} == {release.name, migrated['current']}
            service('restore-migrated', 'restore', '--from', '/var/lib/migrated-backup',
                    '--backup-dir', '/var/lib/pre-migrated-restore')
            state('after-migrated-restore')
            assert all(digest(path) == value for path, value in saved.items())
            rejected = service('unrelated-rollback', 'restore', '--rollback-migration', '--from',
                               '/var/lib/acceptance-backup', '--backup-dir', '/var/lib/unrelated', ok=False)
            assert rejected.returncode and not Path('/var/lib/unrelated').exists()
            state('after-rollback-refusal')
            service('rollback', 'restore', '--rollback-migration', '--from', '/var/lib/upgrade-backup',
                    '--backup-dir', '/var/lib/pre-rollback')
            assert (root / 'current').resolve() == release
            assert read(root / 'service.json')['composition'] == manifest['composition']
            assert (home / 'auth/admin-token').read_bytes() == token
            state('after-rollback')
            service('restart-original', 'restart')
            state('restarted-original-status')
            assert all(digest(path) == value for path, value in saved.items())
            probe_execution('srt-rollback', manifest)
            report['checks'].append('explicit migration, restart, migrated restore and bound rollback')
        if args.restore:
            service('restore', 'restore', '--from', '/var/lib/acceptance-backup',
                    '--backup-dir', '/var/lib/pre-restore-backup')
            assert (root / 'current').resolve() == release
            assert (home / 'auth/admin-token').read_bytes() == token
            state('restored-status')
            if local:
                login_local(credential)
                report['checks'].append('local password and owner preserved across restore')
            report['checks'].append('consistent backup and original-path restore preserve identity/token/program')
        service('stop', 'stop')
        time.sleep(1.5)
        stopped = run('stopped', ['systemctl', 'is-active', 'teamx.service'], ok=False)
        assert stopped.stdout.strip() == 'inactive'
        report['checks'].append('explicit stop remains stopped')
        report['status'] = 'passed'
    finally:
        run('final-journal', ['journalctl', '-u', 'teamx.service', '--no-pager', '-n', '100'], ok=False)
        run('final-stop', ['systemctl', 'stop', 'teamx.service'], ok=False)
        (evidence / 'report.json').write_text(json.dumps(report, indent=2) + '\n')


if __name__ == '__main__':
    main()
