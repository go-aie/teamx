#!/usr/bin/env python3
"""M3.2L actual-composition runtime gate; no installer or service mutations.

Consume a frozen source, its selected/v1 SDK candidate, current Room test and
query-helper binaries, and an existing standard archive solely for locked
Node/DSH/SRT dependencies. Reuse the Linux delivery container and host inventory
contract. Every attempt requires a fresh output; failed receipts are retained.
"""
import argparse
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import subprocess
import time

ROOT = Path(__file__).resolve().parents[2]
spec = importlib.util.spec_from_file_location('linux_delivery', ROOT / 'build/linux_delivery_matrix.py')
delivery = importlib.util.module_from_spec(spec)
spec.loader.exec_module(delivery)


def sha(path):
    value = hashlib.sha256()
    with path.open('rb') as stream:
        for block in iter(lambda: stream.read(1 << 20), b''):
            value.update(block)
    return value.hexdigest()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    for name in ('source', 'candidate', 'room-tests', 'query-helper', 'runtime-archive', 'output'):
        parser.add_argument('--' + name, required=True, type=Path)
    parser.add_argument('--image', required=True)
    args = parser.parse_args()
    assert os.geteuid() == 0 and os.uname().sysname == 'Linux'
    out = args.output.resolve()
    out.mkdir(parents=True, exist_ok=False)
    out.chmod(0o700)
    source = args.source.resolve()
    assert source == ROOT, 'run the verifier from the frozen source it qualifies'
    inputs = {k: getattr(args, k.replace('-', '_')).resolve() for k in
              ('candidate', 'room-tests', 'query-helper', 'runtime-archive')}
    for p in inputs.values():
        assert p.is_file()
    expected = Path(str(inputs['runtime-archive']) + '.sha256').read_text().split()[0]
    assert sha(inputs['runtime-archive']) == expected
    summary = {'status': 'failed', 'scope': 'M3.2L actual standard/selected-v1 GitLab+Lark+Scion multi-user SRT',
               'host_before': delivery.host_state(), 'inputs': {k: {'path': str(p), 'sha256': sha(p)} for k, p in inputs.items()},
               'image': json.loads(delivery.command('docker', 'image', 'inspect', args.image))[0]['Id'],
               'real_platforms': False, 'real_model': False, 'archive_installation': False, 'commands': []}
    name = 'teamx-m32l-' + str(time.time_ns())
    summary['container'] = name

    def save():
        (out / 'summary.json').write_text(json.dumps(summary, indent=2) + '\n')

    def run(label, argv, timeout=360):
        started = time.time()
        p = subprocess.run(list(map(str, argv)), capture_output=True, text=True, timeout=timeout)
        receipt = {'argv': list(map(str, argv)), 'exit': p.returncode, 'seconds': time.time()-started,
                   'stdout': p.stdout, 'stderr': p.stderr}
        (out / (label + '.json')).write_text(json.dumps(receipt, indent=2) + '\n')
        summary['commands'].append({'label': label, 'exit': p.returncode})
        save()
        assert p.returncode == 0, label + ': inspect retained receipt'
        return p.stdout

    created = False
    try:
        # No ports, external network or host business paths. The real kernel
        # supplies namespaces; ordinary UID/capability restrictions apply below.
        run('create', ['docker', 'run', '-d', '--name', name, '--privileged', '--cgroupns=private',
            '--network', 'none', '--memory', '2g', '--cpus', '1.5', '--pids-limit', '256',
            '--tmpfs', '/run', '--tmpfs', '/run/lock',
            '-v', str(source)+':/frozen:ro', '-v', str(out)+':/evidence:rw',
            *sum((['-v', str(p)+':/inputs/'+key+':ro'] for key, p in inputs.items()), []),
            args.image, '/sbin/init'])
        created = True
        # Runtime/state live on the container filesystem, avoiding the original
        # SRT mount-alias rejection. The archive is a dependency donor, never an
        # accepted current TeamX archive or an installation/upgrade input.
        setup = r'''
import json,os,pathlib,shutil,subprocess,tarfile
root=pathlib.Path('/opt/teamx-runtime');root.mkdir()
with tarfile.open('/inputs/runtime-archive') as tree:
    for m in tree:
        p=pathlib.PurePosixPath(m.name)
        assert not p.is_absolute() and '..' not in p.parts
subprocess.run(['tar','-xzf','/inputs/runtime-archive','--strip-components=1','-C',str(root)],check=True)
shutil.copyfile('/inputs/candidate',root/'bin/teamx');(root/'bin/teamx').chmod(0o755)
shutil.copytree('/frozen','/source',ignore=shutil.ignore_patterns('.git','.local'))
# Existing executable fixtures can be private in the development checkout.
# Only this disposable test view gains read/execute bits; preserve byte hashes.
mode_changes=[]
for p in pathlib.Path('/source').rglob('*'):
    if p.is_file() and p.stat().st_mode & 0o100:
        old=p.stat().st_mode & 0o777;new=old|0o055
        if old!=new:p.chmod(new);mode_changes.append({'path':str(p.relative_to('/source')),'before':old,'after':new})
pathlib.Path('/evidence/source-mode-view.json').write_text(json.dumps(mode_changes,indent=2))
subprocess.run(['mkdir','-p','/var/lib/teamx-probe','/evidence/ordinary'],check=True)
subprocess.run(['chown','-R','999:999','/var/lib/teamx-probe','/evidence/ordinary'],check=True)
pathlib.Path('/evidence').chmod(0o755)
'''
        run('prepare', ['docker', 'exec', name, 'python3', '-c', setup])
        uid = ['docker', 'exec', '-w', '/source/internal/room', name,
               'setpriv', '--reuid=999', '--regid=999', '--clear-groups', '--no-new-privs',
               '--bounding-set=-all', '--inh-caps=-all', '--ambient-caps=-all',
               'env', '-i', 'PATH=/usr/bin:/bin', 'HOME=/var/lib/teamx-probe',
               'TMPDIR=/var/lib/teamx-probe', 'TEAMX_M32L_CONTAINER=1',
               'TEAMX_QUERY_HELPER=/inputs/query-helper', 'TEAMX_HOSTED_CLI=/opt/teamx-runtime/bin/teamx',
               'TEAMX_HOSTED_RELEASE=/opt/teamx-runtime', 'TEAMX_HOSTED_OUTPUT=/evidence/ordinary/srt']
        run('candidate-version', uid + ['/opt/teamx-runtime/bin/teamx', '--version'])
        run('candidate-declarations', uid + ['/opt/teamx-runtime/bin/teamx', 'extensions', 'check'])
        run('hosted-srt', uid + ['/inputs/room-tests', '-test.run=^TestPlatformHostedLinuxSRT$', '-test.v', '-test.count=1', '-test.timeout=240s'])
        lifecycle = '^Test(PlatformHostedDesktopAuthorizationRefused|ScionSpacesCredentialIsolationLogoutAndRestart|ScionAccountQueryWithoutSelectionOrNotifications|PublicAccountQuery(ProcessSettlement|HTTPSettlement|AccountSwitchAndReopen|MemberRevocation)|PlatformContributions.*|PlatformCallRevocation.*|SpaceRuntimeShutdownTimeoutRetainsManagerComputerAndLocks|HostedGitLab.*|ServiceGitLab(CopiedSpaceGrantAndDisabledCompositionRejected|ApplicationManagementAndUnsupportedScopeRejected|RefreshKeepsOtherGrantAndRotationJoinsAPICall)|LarkNewSpacesConnectWithoutBorrowingNativeProfiles)$'
        run('lifecycle', uid + ['/inputs/room-tests', '-test.run='+lifecycle, '-test.v', '-test.count=1', '-test.timeout=240s'])
        report = json.loads((out / 'ordinary/srt/report.json').read_text())
        assert report['status'] == 'passed' and len(report['spaces']) == 2
        summary['status'] = 'passed'
    finally:
        if created:
            # Remove only this attempt's exact container, including on failure.
            run('stop', ['docker', 'stop', '-t', '30', name], timeout=45)
            run('remove', ['docker', 'rm', name], timeout=45)
        summary['host_after'] = delivery.host_state()
        summary['host_unchanged'] = summary['host_before'] == summary['host_after']
        if not summary['host_unchanged']:
            summary['status'] = 'failed'
        save()
        assert summary['host_unchanged'], 'existing host service changed'


if __name__ == '__main__':
    main()
