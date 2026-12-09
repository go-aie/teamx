#!/usr/bin/env python3
"""L3 final-archive acceptance on the target Linux host in a disposable container.

Reuse the ordinary installer/service and SRT gates. No live data or service
unit is mounted; models are optional, explicit and bounded. Run as host root.
"""
import argparse
import hashlib
import json
import os
from pathlib import Path
import subprocess


def run(*argv, timeout=900):
    result = subprocess.run(list(map(str, argv)), capture_output=True, text=True, timeout=timeout)
    if result.returncode:
        raise RuntimeError('Command failed: ' + str(argv[0]) + '\n' + result.stdout[-1500:] + result.stderr[-2500:])
    return result.stdout


def host_state():
    result = run('systemctl', 'show', 'teamx.service', '-p', 'MainPID', '-p', 'ActiveState', '-p', 'ExecMainStartTimestamp', '-p', 'FragmentPath')
    d = dict(line.split('=', 1) for line in result.splitlines() if '=' in line)
    if d['MainPID'] != '0':
        d['executable'] = os.readlink('/proc/' + d['MainPID'] + '/exe')
    if d['FragmentPath']:
        d['unit_sha256'] = hashlib.sha256(Path(d['FragmentPath']).read_bytes()).hexdigest()
    return d


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--archive', type=Path, required=True)
    parser.add_argument('--source', type=Path, required=True)
    parser.add_argument('--probes', type=Path, required=True, help='directory with room.test and srt-probe')
    parser.add_argument('--output', type=Path, required=True)
    parser.add_argument('--image', required=True, help='existing Ubuntu systemd image with pinned host tools')
    parser.add_argument('--model-config', type=Path, help='optional temporary directory with config.toml and only the selected model credential')
    args = parser.parse_args()
    assert os.uname().sysname == 'Linux' and os.geteuid() == 0
    out = args.output.resolve()
    out.mkdir(mode=0o700)
    archive, source, probes = args.archive.resolve(), args.source.resolve(), args.probes.resolve()
    smoke = json.loads((archive.parent / (archive.name.removesuffix('.tar.gz') + '-report.json')).read_text())
    assert smoke['status'] == 'passed' and smoke['smoke_level'] == 'full'
    digest = hashlib.sha256(archive.read_bytes()).hexdigest()
    assert digest == smoke['archive_sha256']
    assert all((probes / name).is_file() and os.access(probes / name, os.X_OK) and (probes / name).stat().st_mode & 0o005 == 0o005 for name in ('room.test', 'srt-probe')), 'probes must be readable/executable by the ordinary container UID'
    before = host_state()
    image = json.loads(run('docker', 'image', 'inspect', args.image))[0]['Id']
    name = 'teamx-running-input-l3-' + str(os.getpid())
    report = {'status': 'failed', 'archive_sha256': digest, 'image': image,
              'host_before': before, 'scope': 'isolated installed Linux amd64 standard/SRT; no live service adoption',
              'probe_sha256': {n: hashlib.sha256((probes / n).read_bytes()).hexdigest() for n in ('room.test', 'srt-probe')}}
    # Synthetic evidence is writable by the ordinary container account. Host
    # evidence remains private under its original 0700 parent.
    evidence = out / 'container'
    evidence.mkdir(mode=0o755)
    model = args.model_config.resolve() if args.model_config else None
    try:
        extra = ['-v', str(model) + ':/model-config:ro'] if model else []
        run('docker', 'run', '-d', '--name', name, '--privileged', '--cgroupns=private',
            '--network', 'bridge' if model else 'none', '--memory', '2g', '--cpus', '1.5', '--pids-limit', '1024',
            '--tmpfs', '/run', '--tmpfs', '/run/lock', '-e', 'TEAMX_P5B4_CONTAINER=1',
            '-v', str(source) + ':/source:ro', '-v', str(archive.parent) + ':/archives:ro',
            '-v', str(evidence) + ':/evidence:rw', '-v', str(probes) + ':/probe:ro',
            *extra, image, '/sbin/init')
        inspect = json.loads(run('docker', 'inspect', name))[0]
        assert inspect['HostConfig']['NetworkMode'] == ('bridge' if model else 'none') and not inspect['HostConfig']['PortBindings']
        (out / 'container.json').write_text(json.dumps(inspect, indent=2) + '\n')
        installed = run('docker', 'exec', name, 'python3', '/source/build/linux_delivery_acceptance.py',
                        '--archive', '/archives/' + archive.name, '--srt', '--srt-probe', '/probe/srt-probe', '--restore', '--runtime-only', timeout=1200)
        (out / 'installation.log').write_text(installed)
        receipt = json.loads((evidence / 'report.json').read_text())
        assert receipt['status'] == 'passed'
        release = str(Path(receipt['installed_binary']).parent.parent)
        account = run('docker', 'exec', name, 'id', '-u', 'teamx').strip()
        group = run('docker', 'exec', name, 'id', '-g', 'teamx').strip()
        run('docker', 'exec', name, 'install', '-d', '-o', account, '-g', group, '-m', '700', '/var/lib/teamx/probe-tmp')
        common = ['docker', 'exec', '-e', 'TEAMX_RUNNING_INPUT_SERVICE=1', '-e', 'TEAMX_RUNNING_INPUT_SRT=1',
                  '-e', 'TMPDIR=/var/lib/teamx/probe-tmp', '-e', 'HOME=/var/lib/teamx', '-e', 'PATH=/usr/bin:/bin',
                  '-e', 'TEAMX_RUNNING_INPUT_RELEASE=' + release, '-e', 'TEAMX_DSH_BINARY_PATH=' + release + '/runtime/node/bin/node',
                  '-e', 'TEAMX_DSH_BINARY_ARGS=' + json.dumps([release + '/runtime/dsh/node_modules/@deepseek-ai/dsh/lib/bin.js'])]
        cases = [('delivery', 'TestRunningInputDeliveryRuntime', False), ('boundaries', 'TestRunningInputServiceRuntime', False)]
        if model:
            # The supervisor alone can use the configured model; SRT children
            # retain only their two exact local callback origins.
            cases.append(('real-model', 'TestRunningInputDeliveryRuntime', True))
        rows = []
        for case, test, real in cases:
            target = '/var/lib/teamx/running-input-' + case
            env = ['-e', 'TEAMX_DSH_OUTPUT=' + target, '-e', 'TEAMX_RUNNING_INPUT_REAL_MODEL=' + ('1' if real else '0')]
            if real:
                env += ['-e', 'TEAMX_INPUT_COMPARISON_CONFIG=/model-config/config.toml']
            command = [*common, *env, name, 'setpriv', '--reuid=' + account, '--regid=' + group, '--init-groups',
                       '--no-new-privs', '--bounding-set=-all', '--inh-caps=-all', '--ambient-caps=-all',
                       '/probe/room.test', '-test.run=^' + test + '$', '-test.v', '-test.timeout=8m']
            with (out / (case + '.log')).open('w') as log:
                result = subprocess.run(command, stdout=log, stderr=subprocess.STDOUT, text=True, timeout=510)
            # Preserve failure evidence before asserting.
            subprocess.run(['docker', 'cp', name + ':' + target, str(out / case)], capture_output=True)
            assert result.returncode == 0, 'inspect ' + str(out / (case + '.log'))
            row = json.loads((out / case / 'report.json').read_text())
            assert row['status'] == 'passed' and row['srt'] is True
            rows.append({'case': case, 'report': case + '/report.json'})
        report.update(status='passed', installation='container/report.json', cases=rows, real_model=bool(model))
    finally:
        subprocess.run(['docker', 'stop', '-t', '30', name], capture_output=True, timeout=45)
        removed = subprocess.run(['docker', 'rm', name], capture_output=True, timeout=45)
        report['container_removed'] = removed.returncode == 0
        report['host_after'] = host_state()
        report['host_unchanged'] = before == report['host_after']
        (out / 'report.json').write_text(json.dumps(report, indent=2) + '\n')
    assert report['host_unchanged'] and report['container_removed']
    print(out / 'report.json')


if __name__ == '__main__':
    main()
