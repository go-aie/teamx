#!/usr/bin/env python3
"""Run P5b.4 service acceptance in serial disposable systemd containers.

For service adoption use --archive --next-archive --deployment-only to check
the actual standard or opencsg SRT deployment. --archives optionally consumes a broader
selection matrix. The existing Ubuntu systemd image needs Python, bubblewrap,
socat, curl and CA certificates. No ports or live data paths are mounted.
"""
import argparse
import hashlib
import json
import os
from pathlib import Path
import subprocess
import tarfile
import time

ROOT = Path(__file__).resolve().parent.parent


def command(*args, timeout=1800):
    result = subprocess.run(list(map(str, args)), capture_output=True, text=True, timeout=timeout)
    assert result.returncode == 0, result.stderr + result.stdout[-2000:]
    return result.stdout


def host_state():
    state = command('systemctl', 'show', 'teamx.service', '-p', 'MainPID', '-p', 'ActiveState',
                    '-p', 'ExecMainStartTimestamp', '-p', 'FragmentPath')
    values = dict(line.split('=', 1) for line in state.splitlines() if '=' in line)
    pid = values['MainPID']
    if pid != '0':
        values['executable'] = os.readlink('/proc/' + pid + '/exe')
    path = values['FragmentPath']
    if path:
        values['unit_sha256'] = hashlib.sha256(Path(path).read_bytes()).hexdigest()
    return values


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    archive_input = parser.add_mutually_exclusive_group(required=True)
    archive_input.add_argument('--archives', type=Path, help='completed archive matrix directory')
    archive_input.add_argument('--archive', type=Path, help='single actual-deployment archive with passed full smoke report')
    parser.add_argument('--output', required=True, type=Path, help='fresh evidence directory')
    parser.add_argument('--image', required=True, help='pre-existing systemd image; pinned image ID is recorded')
    parser.add_argument('--source', type=Path, default=ROOT, help='frozen source supplying installed resource gate')
    parser.add_argument('--resume', action='store_true', help='recheck completed receipts; preserve failed attempts before retry')
    parser.add_argument('--only', nargs='+', help='run named available cells early; receipt remains explicitly partial')
    parser.add_argument('--deployment-only', action='store_true', help='qualify the actual service profile with SRT, without repeating all selections')
    parser.add_argument('--next-archive', type=Path, help='real second version of the actual deployment composition')
    parser.add_argument('--migrate-profile', choices=('standard', 'opencsg'),
                        help='upgrade the historical standard archive using the selected target installer, then roll back')
    parser.add_argument('--other-archive', type=Path, help='exact service archive of a different composition for deployment-only refusal')
    parser.add_argument('--srt-probe', type=Path, help='compiled testdata/linux-delivery SRT/DSH/ACP probe')
    parser.add_argument('--retain-failed', action='store_true', help='stop but retain a failed disposable container for diagnosis')
    args = parser.parse_args()
    if args.migrate_profile:
        assert args.deployment_only and args.archive and args.next_archive
    assert os.uname().sysname == 'Linux' and os.geteuid() == 0
    archives = args.archives.resolve() if args.archives else args.archive.resolve().parent
    source, out = args.source.resolve(), args.output.resolve()
    out.mkdir(parents=True, mode=0o700, exist_ok=args.resume)
    assert args.resume or not list(out.iterdir()), 'use a new evidence directory'
    if args.archive:
        assert args.deployment_only
        archive = args.archive.resolve()
        stem = archive.name.removesuffix('.tar.gz')
        with tarfile.open(archive, 'r|gz') as tar:
            for member in tar:
                if member.name == stem + '/manifest.json':
                    manifest_bytes = tar.extractfile(member).read()
                    manifest = json.loads(manifest_bytes)
                    break
            else:
                raise AssertionError('missing archive manifest')
        smoke = json.loads((archives / (stem + '-report.json')).read_text())
        assert smoke['status'] == 'passed' and smoke['smoke_level'] == 'full'
        assert manifest['profile'] in ('standard', 'opencsg') and manifest['target'] == 'linux-amd64'
        assert smoke['profile'] == manifest['profile'] and smoke['composition'] == manifest['composition']
        assert smoke['target'] == manifest['target']
        if args.migrate_profile and 'source_commit' not in smoke:
            # Legacy reports bind the commit through the whole manifest.
            assert smoke['manifest_sha256'] == hashlib.sha256(manifest_bytes).hexdigest()
        else:
            assert smoke['source_commit'] == manifest['source']['commit']
        matrix = {'status': 'passed', 'archives': [{
            'name': '-'.join(manifest['composition']['platforms']), 'status': 'passed',
            'archive': str(archive), 'sha256': smoke['archive_sha256'],
            'composition': manifest['composition'], 'profile': manifest['profile'], 'target': manifest['target']}]}
    else:
        matrix = json.loads((archives / 'summary.json').read_text())
    assert args.only or matrix['status'] == 'passed'
    standard = [r for r in matrix['archives'] if r['profile'] == 'standard' and r['name'] != 'none-next']
    assert args.only or args.deployment_only or len(standard) == 8 and len(matrix['archives']) == 11
    assert all(r['status'] == 'passed' and r['target'] == 'linux-amd64' for r in matrix['archives'])
    image = json.loads(command('docker', 'image', 'inspect', args.image))[0]['Id']
    before = host_state()
    if args.resume and (out / 'summary.json').exists():
        previous = json.loads((out / 'summary.json').read_text())
        assert before == previous['host_before'] and image == previous['image']
        (out / ('summary-before-resume-' + str(time.time_ns()) + '.json')).write_text(
            json.dumps(previous, indent=2) + '\n')
    summary = {'status': 'incomplete', 'host_before': before, 'image': image, 'installations': [],
               'requested_cells': args.only,
               'scope': 'actual service profile with SRT' if args.deployment_only else 'selection matrix',
               'verifier_sha256': {name: hashlib.sha256((ROOT / 'build' / name).read_bytes()).hexdigest()
                    for name in ('linux_delivery_matrix.py', 'linux_delivery_acceptance.py')},
               'limits': ['Ubuntu systemd containers, native amd64 kernel; no host reboot acceptance.',
                          'Unsigned development archives; no real models, SSO or provider writes.',
                          'Installed HTTP/Skills checked here; Chromium consumes saved bytes separately.']}

    def archived(row):
        path = Path(row['archive']).resolve()
        assert hashlib.sha256(path.read_bytes()).hexdigest() == row['sha256']
        if args.deployment_only and args.other_archive and path == args.other_archive.resolve():
            return Path('/other') / path.name
        if args.deployment_only and path == args.next_archive.resolve():
            return Path('/next') / path.name
        assert path.is_relative_to(archives)
        return Path('/archives') / path.relative_to(archives)

    default = matrix['archives'][0] if args.deployment_only and args.archive else next(r for r in standard if r['composition']['default'])
    empty = next((r for r in standard if not r['composition']['platforms']), None)
    next_row = next((r for r in matrix['archives'] if r['name'] == 'none-next'), None)
    cells = [(r, False) for r in standard] + [(default, True), (empty, True)]
    if args.deployment_only:
        assert not args.only and args.next_archive and args.srt_probe
        assert args.next_archive.is_file() and args.srt_probe.is_file()
        next_row = {'archive': str(args.next_archive.resolve()),
                    'sha256': hashlib.sha256(args.next_archive.read_bytes()).hexdigest()}
        next_smoke = json.loads(args.next_archive.with_name(args.next_archive.name.removesuffix('.tar.gz') + '-report.json').read_text())
        assert next_smoke['status'] == 'passed' and next_smoke['smoke_level'] == 'full'
        assert next_smoke['target'] == default['target'] and next_smoke['archive_sha256'] == next_row['sha256']
        if args.migrate_profile:
            assert default['profile'] == 'standard' and default['composition']['default']
            assert default['composition']['resource_variant'] == 'legacy-full/v1'
            assert next_smoke['profile'] == args.migrate_profile and next_smoke['composition'] != default['composition']
            summary['migration_target'] = args.migrate_profile
            summary['scope'] = 'historical standard migration, retained SRT runtime and rollback'
            summary['limits'][-1] = 'Resource checks use full archive smoke. No browser or IAM login.'
            if args.migrate_profile == 'opencsg':
                summary['verifier_sha256']['scion.json'] = hashlib.sha256(
                    (source / 'testdata/linux-delivery/scion.json').read_bytes()).hexdigest()
        else:
            assert next_smoke['profile'] == default['profile'] and next_smoke['composition'] == default['composition']
        if default['composition'].get('application_plugins') == ['teamx/auth/local']:
            assert args.other_archive and not args.migrate_profile, 'local-only acceptance requires the original standard archive'
            summary['scope'] = 'local password login, SRT, replacement refusal, upgrade and recovery'
        cells = [(default, True)]
        summary['srt_probe_sha256'] = hashlib.sha256(args.srt_probe.read_bytes()).hexdigest()
    if args.only:
        cells = [(r, srt) for r, srt in cells if r['name'] + ('-multi-user-srt' if srt else '-personal-native') in args.only]
        assert len(cells) == len(set(args.only)), 'requested cells must have completed archive receipts'
    try:
        for row, srt in cells:
            name = row['name'] + ('-multi-user-srt' if srt else '-personal-native')
            print(name, flush=True)
            cell = out / name
            if args.resume and cell.exists():
                cleanup = json.loads((cell / 'cleanup.json').read_text())
                assert cleanup['removed'] is True
                assert subprocess.run(['docker', 'inspect', cleanup['container']], capture_output=True).returncode != 0
            if args.resume and (cell / 'report.json').exists():
                prior = json.loads((cell / 'report.json').read_text())
                same_driver = prior.get('verifier_sha256') == summary['verifier_sha256']
                if args.deployment_only and args.other_archive:
                    same_driver = same_driver and prior.get('other_archive_sha256') == hashlib.sha256(args.other_archive.read_bytes()).hexdigest()
                if prior['status'] == 'passed' and same_driver:
                    assert prior['archive_sha256'] == row['sha256'] and prior['composition'] == row['composition']
                    assert prior.get('migration_target') == args.migrate_profile
                    assert prior['execution'] == ('srt' if srt else 'native')
                    if row in (default, empty):
                        assert any('consistent backup and original-path restore' in check for check in prior['checks'])
                    if row == empty or args.deployment_only:
                        assert next_row and prior['next_archive_sha256'] == next_row['sha256']
                    summary['installations'].append(dict(prior, name=name))
                    continue
            if cell.exists():
                assert args.resume
                cell.rename(out / (name + '-prior-' + str(time.time_ns())))
            cell.mkdir()
            container = 'teamx-p5b4-' + str(os.getpid()) + '-' + name
            other = empty if row['composition']['platforms'] else default
            argv = ['python3', '/gate/linux_delivery_acceptance.py', '--archive', archived(row)]
            if args.migrate_profile:
                argv += ['--migrate-profile', args.migrate_profile, '--runtime-only']
            if args.deployment_only and args.other_archive:
                assert args.other_archive.is_file()
                other_row = {'archive': str(args.other_archive.resolve()), 'sha256': hashlib.sha256(args.other_archive.read_bytes()).hexdigest()}
                argv += ['--other', archived(other_row)]
                summary['other_archive_sha256'] = other_row['sha256']
            if srt:
                argv += ['--srt']
            if row in (default, empty):
                argv += ['--restore']
                if not args.deployment_only:
                    argv += ['--other', archived(other)]
            if row == empty or args.deployment_only:
                assert next_row, 'empty-platform upgrade requires the second archive version'
                argv += ['--next', archived(next_row)]
            extra_mounts = []
            if args.deployment_only:
                argv += ['--srt-probe', '/probe/' + args.srt_probe.name]
                extra_mounts = ['-v', str(args.next_archive.resolve().parent) + ':/next:ro',
                                '-v', str(args.srt_probe.resolve()) + ':/probe/' + args.srt_probe.name + ':ro']
                if args.other_archive:
                    extra_mounts += ['-v', str(args.other_archive.resolve().parent) + ':/other:ro']
            try:
                # systemd derives a unit's default TasksMax from the container
                # PID budget. 256 leaves only 38 tasks, below the locked Node /
                # SRT / DSH launch closure; retain a bounded budget with headroom.
                command('docker', 'run', '-d', '--name', container, '--privileged', '--cgroupns=private',
                        '--network', 'none', '--memory', '2g', '--cpus', '1.5', '--pids-limit', '1024',
                        '--tmpfs', '/run', '--tmpfs', '/run/lock', '-e', 'TEAMX_P5B4_CONTAINER=1',
                        '-v', str(source) + ':/source:ro', '-v', str(archives) + ':/archives:ro',
                        '-v', str(cell) + ':/evidence:rw', '-v', str(ROOT / 'build') + ':/gate:ro', *extra_mounts, image, '/sbin/init')
                inspect = json.loads(command('docker', 'inspect', container))[0]
                (cell / 'container.json').write_text(json.dumps(inspect, indent=2) + '\n')
                assert inspect['HostConfig']['NetworkMode'] == 'none' and not inspect['HostConfig']['PortBindings']
                result = subprocess.run(['docker', 'exec', container, *map(str, argv)], capture_output=True,
                                        text=True, timeout=1800)
                (cell / 'driver.log').write_text(result.stdout + result.stderr)
                assert result.returncode == 0, name + ': inspect ' + str(cell / 'driver.log')
                report = json.loads((cell / 'report.json').read_text())
                assert report['status'] == 'passed' and report['archive_sha256'] == row['sha256']
                if args.deployment_only:
                    assert report['next_archive_sha256'] == next_row['sha256']
                    probes = ['srt-initial', 'srt-upgraded']
                    if args.migrate_profile:
                        assert report['next_commit'] == next_smoke['source_commit']
                        probes.extend(('srt-retained', 'srt-rollback'))
                    assert all(report[probe]['real_dsh_acp'] and report[probe]['normal_close'] for probe in probes)
                report['verifier_sha256'] = summary['verifier_sha256']
                (cell / 'report.json').write_text(json.dumps(report, indent=2) + '\n')
                summary['installations'].append(dict(report, name=name))
            finally:
                subprocess.run(['docker', 'stop', '-t', '30', container], capture_output=True, timeout=45)
                passed = (cell / 'report.json').exists() and json.loads((cell / 'report.json').read_text()).get('status') == 'passed'
                retained = args.retain_failed and not passed
                if not retained:
                    removed = subprocess.run(['docker', 'rm', container], capture_output=True, timeout=45)
                    assert removed.returncode == 0, 'inspect and remove test container: ' + container
                (cell / 'cleanup.json').write_text(json.dumps({'container': container, 'removed': not retained}) + '\n')
            assert host_state() == before, 'existing host service changed during acceptance'
            (out / 'summary.json').write_text(json.dumps(summary, indent=2) + '\n')
        summary['status'] = 'partial-passed' if args.only else 'passed'
    finally:
        summary['host_after'] = host_state()
        summary['host_unchanged'] = summary['host_after'] == before
        (out / 'summary.json').write_text(json.dumps(summary, indent=2) + '\n')
    assert summary['host_unchanged']
    print(out / 'summary.json', flush=True)


if __name__ == '__main__':
    main()
