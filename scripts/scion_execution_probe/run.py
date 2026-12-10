#!/usr/bin/env python3
"""Bounded R0 experiment. Run as an ordinary Linux UID in a NEW private directory.

Uses an existing read-only standard release. No platform credentials, real
repositories, service changes or product enablement. Only synthetic fixture I/O.
"""
import argparse
import hashlib
import json
import os
from datetime import datetime, timezone
from pathlib import Path
import platform
import shlex
import signal
import statistics
import subprocess
import sys
import time

HERE = Path(__file__).resolve().parent


def digest(path):
    return hashlib.sha256(Path(path).read_bytes()).hexdigest()


def process_table():
    result = {}
    if sys.platform != 'linux':
        return result
    for path in Path('/proc').glob('[0-9]*/stat'):
        try:
            fields = path.read_text().rsplit(')', 1)[1].split()
            result[int(path.parent.name)] = (int(fields[1]), fields[19], fields[0])
        except (OSError, ValueError, IndexError):
            pass
    return result


def run(argv, cwd, env, *, timeout=12, stdin=b'', cancel_after=None):
    """Observe start-time-matched descendants; never use a service-wide kill."""
    label = f'command-{time.monotonic_ns()}'
    outpath, errpath = cwd / (label + '.out'), cwd / (label + '.err')
    owned, observed = {}, set()
    start = time.monotonic()
    forced = False
    with outpath.open('wb') as out, errpath.open('wb') as err:
        proc = subprocess.Popen(argv, cwd=cwd, env=env, stdin=subprocess.PIPE,
                                stdout=out, stderr=err, start_new_session=True)
        current = process_table()
        if proc.pid in current:
            owned[proc.pid] = current[proc.pid][1]
        # All probe input is bounded; the unconsumed-stdin case keeps a pipe
        # open without writing into it, so the observer itself cannot block.
        if stdin:
            proc.stdin.write(stdin)
        if cancel_after is None:
            proc.stdin.close()
        cancelled = False
        while True:
            current = process_table()
            pending = True
            while pending:
                pending = False
                for pid, (parent, birth, _) in current.items():
                    if parent in owned and parent in current and current[parent][1] == owned[parent] and pid not in owned:
                        owned[pid] = birth
                        pending = True
            live = {pid for pid, birth in owned.items() if pid in current and current[pid][1] == birth and current[pid][2] != 'Z'}
            observed.update(owned)
            elapsed = time.monotonic() - start
            if cancel_after is not None and elapsed >= cancel_after and not cancelled:
                if proc.poll() is None:
                    proc.send_signal(signal.SIGTERM)
                cancelled = True
            if proc.poll() is not None and not live:
                break
            limit = timeout if not cancelled else min(timeout, cancel_after + 4)
            if elapsed > limit:
                forced = bool(live)
                # Freeze first, then kill only observed identities; R0 backstop,
                # never counted as successful supervisor cleanup.
                for sig in [signal.SIGSTOP, signal.SIGKILL]:
                    for pid in live:
                        now = process_table().get(pid)
                        if now and now[1] == owned[pid]:
                            try:
                                os.kill(pid, sig)
                            except ProcessLookupError:
                                pass
                break
            time.sleep(.01)
        proc.wait(timeout=4)
        if not proc.stdin.closed:
            proc.stdin.close()
    current = process_table()
    remaining = [pid for pid, birth in owned.items() if pid in current and current[pid][1] == birth and current[pid][2] != 'Z']
    stdout, stderr = outpath.read_bytes(), errpath.read_bytes()
    outpath.unlink()
    errpath.unlink()
    return {'exit_code': proc.returncode, 'elapsed_ms': round((time.monotonic() - start) * 1000, 3),
            'forced_cleanup': forced, 'remaining': len(remaining), 'observed_processes': len(observed),
            'stdout': stdout.decode(errors='replace'), 'stderr': stderr.decode(errors='replace')}


def summary(samples):
    return {'samples_ms': samples, 'first_ms': samples[0], 'continuous_median_ms': statistics.median(samples[1:]),
            'continuous_min_ms': min(samples[1:]), 'continuous_max_ms': max(samples[1:]),
            'continuous_stdev_ms': round(statistics.pstdev(samples[1:]), 3)}


def experiment(args):
    release, work = args.release.resolve(strict=True), args.work.absolute()
    if work.exists() or work.resolve() != work:
        raise ValueError('work must be a new physical absolute directory')
    work.mkdir(mode=0o700)
    report = {'schema': 2, 'date': datetime.now(timezone.utc).isoformat(), 'scope': 'independent_scn_srt_prototype', 'status': 'incomplete',
              'production_changes': False, 'real_platform': False, 'checks': {}, 'cases': {}}
    check, cases = report['checks'], report['cases']
    fixture = None
    try:
        if sys.platform != 'linux' or platform.machine() != 'x86_64' or os.geteuid() == 0:
            raise ValueError('requires ordinary UID on Linux amd64')
        status = Path('/proc/self/status').read_text().splitlines()
        report['host'] = {'architecture': platform.machine(), 'kernel': platform.release(),
                          'uid': os.getuid(), 'security': [line for line in status if line.startswith(('CapInh:', 'CapPrm:', 'CapEff:', 'CapBnd:', 'CapAmb:', 'NoNewPrivs:'))]}
        security = dict(line.split(':', 1) for line in report['host']['security'])
        if any(int(security[k].strip(), 16) for k in ['CapInh', 'CapPrm', 'CapEff', 'CapBnd', 'CapAmb']) or security['NoNewPrivs'].strip() != '1':
            raise ValueError('requires empty capabilities and no-new-privileges')
        locks = args.source.resolve(strict=True)
        scn_lock = json.loads((locks / 'tools/scion/scn.lock.json').read_text())
        node_lock = json.loads((locks / 'packaging/dependencies.lock.json').read_text())['dependencies']['node']
        srt_lock = json.loads((locks / 'packaging/srt/runtime.lock.json').read_text())
        report['locks'] = {name: digest(locks / name) for name in [
            'tools/scion/scn.lock.json', 'packaging/dependencies.lock.json',
            'packaging/srt/runtime.lock.json', 'packaging/srt/package-lock.json']}
        if digest(locks / srt_lock['npm_lock']) != srt_lock['npm_lock_sha256']:
            raise ValueError('invalid source SRT lock')
        node = release / 'runtime/node/bin/node'
        scn = (release / 'bin/scn').resolve(strict=True)
        wrapper = release / 'bin/teamx-scion'
        runtime = release / 'runtime/srt'
        if json.loads((runtime / 'node_modules/@anthropic-ai/sandbox-runtime/package.json').read_text())['version'] != srt_lock['version']:
            raise ValueError('wrong SRT version')
        # Refuse mutable program trees; no path-only validation cache.
        for binary in [node, scn, wrapper, runtime, HERE, args.baseline.resolve(strict=True), locks]:
            for path in [binary, *binary.parents]:
                if path.stat().st_uid == os.getuid() or os.access(path, os.W_OK):
                    raise ValueError('runtime and ancestors must be protected')
        if digest(scn) != scn_lock['platforms']['linux_amd64']['binary_sha256']:
            raise ValueError('scn differs from tools/scion/scn.lock.json')
        if digest(runtime / 'package-lock.json') != srt_lock['npm_lock_sha256']:
            raise ValueError('SRT npm lock differs from this checkout')
        manifest = json.loads((release / 'manifest.json').read_text())
        if (manifest['target'], manifest['profile'], manifest['dependencies']['node']['version']) != ('linux-amd64', 'standard', node_lock['version']):
            raise ValueError('wrong release combination')
        inventory = json.loads((release / 'checksums.txt').read_text())
        expected = {item['path']: item for item in inventory}
        for name in ['runtime/node/bin/node', 'bin/scn', 'bin/teamx-scion']:
            if digest(release / name) != expected[name]['sha256']:
                raise ValueError('program differs from protected archive inventory')
        for item in inventory:
            if item['path'].startswith('runtime/srt/') and item['kind'] == 'file':
                if digest(release / item['path']) != item['sha256']:
                    raise ValueError('SRT file differs from protected archive inventory')
        helpers = [srt_lock, *srt_lock.get('additional_hosts', [])]
        if not any(all(digest(Path(t['path']).resolve()) == t['binary_sha256'] for t in h['host_tools']) for h in helpers):
            raise ValueError('unlocked SRT host helpers')
        report['artifacts'] = {name: digest(path) for name, path in {
            'node': node, 'scn': scn, 'wrapper': wrapper, 'srt_lock': runtime / 'package-lock.json',
            'baseline': args.baseline, 'supervisor': HERE / 'supervisor.mjs', 'fixture': HERE / 'fixture.mjs',
            'probe': Path(__file__), 'manifest': release / 'manifest.json',
            'bwrap': Path('/usr/bin/bwrap'), 'socat': Path('/usr/bin/socat').resolve(), 'rg': Path('/usr/bin/rg'),
        }.items()}
        base = {'PATH': f'{node.parent}:/usr/bin:/bin', 'HOME': str(work), 'TMPDIR': str(work), 'LANG': 'C.UTF-8', 'LC_ALL': 'C.UTF-8'}
        report['versions'] = {name: subprocess.check_output(cmd, env=base, text=True).strip() for name, cmd in {
            'node': [node, '--version'], 'scn': [scn, '--version'], 'bwrap': ['/usr/bin/bwrap', '--version'],
            'socat': ['/usr/bin/socat', '-V'], 'rg': ['/usr/bin/rg', '--version'],
        }.items()}
        if report['versions']['node'] != node_lock['expected_version'] or report['versions']['scn'] != 'scn ' + scn_lock['version']:
            raise ValueError('wrong Node or scn version')
        report['versions']['srt'] = srt_lock['version']
        fdir = work / 'fixture'
        fdir.mkdir(mode=0o700)
        for name in ['cert', 'wrong-ca']:
            subprocess.run(['openssl', 'req', '-x509', '-newkey', 'rsa:2048', '-nodes', '-days', '1',
                            '-subj', '/CN=localhost', '-addext', 'subjectAltName=DNS:localhost,DNS:r0-scion.execution.invalid,DNS:r0-hub.execution.invalid,IP:127.0.0.1',
                            '-addext', 'basicConstraints=critical,CA:FALSE',
                            '-keyout', str(fdir / ('key.pem' if name == 'cert' else 'wrong-key.pem')), '-out', str(fdir / (name + '.pem'))],
                           check=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        fixture = subprocess.Popen([node, HERE / 'fixture.mjs', fdir], env=base, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        deadline = time.monotonic() + 5
        while not (fdir / 'endpoints.json').exists():
            if fixture.poll() is not None or time.monotonic() > deadline:
                raise RuntimeError('fixture failed')
            time.sleep(.02)
        endpoints = json.loads((fdir / 'endpoints.json').read_text())

        def fixture_counts():
            return (json.loads((fdir / 'proxy-count.json').read_text()),
                    json.loads((fdir / 'requests.json').read_text()))

        def observed(invoke):
            before, requests = fixture_counts()
            result = invoke()
            after, later = fixture_counts()
            result['connects'] = after['connects'] - before['connects']
            result['connect_targets'] = after['targets'][len(before['targets']):]
            result['requests'] = later[len(requests):]
            return result

        def identity(result):
            return result['exit_code'] == 0 and 'r0-fixture-user' in result['stdout'] and any(
                r['method'] == 'WhoAmI' and r['authenticated'] for r in result['requests'])

        own, other, bridge = work / 'own', work / 'other', work / 'bridge'
        for path in [own, other, bridge]:
            path.mkdir(mode=0o700)
        (other / 'secret').write_text('R0_OTHER_CALL_SYNTHETIC')
        cert = own / 'ca.pem'
        cert.write_bytes((fdir / 'cert.pem').read_bytes())
        (own / 'wrong-ca.pem').write_bytes((fdir / 'wrong-ca.pem').read_bytes())
        credentials = own / 'credentials.json'
        credentials.write_text(json.dumps({origin: 'r0-synthetic-token' for key, origin in endpoints.items() if key != 'proxy'}))
        credentials.chmod(0o600)
        env = {**base, 'HOME': str(own), 'XDG_CONFIG_HOME': str(own), 'XDG_CACHE_HOME': str(own), 'TMPDIR': str(own),
               'SCION_CONFIG_FILE': str(own / 'config.json'), 'SCION_CREDENTIALS': 'file',
               'SCION_CREDENTIALS_FILE': str(credentials), 'SCION_NO_DAEMON': '1',
               'SCION_ENDPOINT': endpoints['http'], 'SCION_HUB': endpoints['http']}
        for name, origin, extra in [
            ('native_http', endpoints['http'], {}),
            ('native_tls_untrusted', endpoints['https'], {}),
            ('native_tls_trusted', endpoints['https'], {'SCION_TLS_CA_FILE': str(cert)}),
            ('native_proxy', endpoints['https'], {'SCION_TLS_CA_FILE': str(cert), 'HTTP_PROXY': endpoints['proxy'], 'HTTPS_PROXY': endpoints['proxy']}),
            ('native_proxy_dns', endpoints['routed_https'], {'SCION_TLS_CA_FILE': str(cert), 'HTTP_PROXY': endpoints['proxy'], 'HTTPS_PROXY': endpoints['proxy']}),
            ('native_proxy_lower', endpoints['routed_https'], {'SCION_TLS_CA_FILE': str(cert), 'http_proxy': endpoints['proxy'], 'https_proxy': endpoints['proxy']}),
        ]:
            cases[name] = observed(lambda: run([scn, '--json', 'whoami', origin], own, {**env, **extra}))
        check['native_http_identity'] = 'r0-fixture-user' in cases['native_http']['stdout'] and cases['native_http']['exit_code'] == 0
        check['tls_verifies_ca'] = cases['native_tls_untrusted']['exit_code'] != 0 and cases['native_tls_trusted']['exit_code'] == 0
        check['native_proxy_dns'] = identity(cases['native_proxy_dns']) and cases['native_proxy_dns']['connects'] > 0
        check['native_proxy_lower'] = identity(cases['native_proxy_lower']) and cases['native_proxy_lower']['connects'] > 0
        cases['native_proxy_control'] = observed(lambda: run(['/usr/bin/curl', '--silent', '--show-error', '--http2', '--max-time', '3',
                                            '--noproxy', '', '--proxy', endpoints['proxy'], '--cacert', str(cert), endpoints['routed_https']], own, base))
        check['native_proxy_control'] = cases['native_proxy_control']['exit_code'] == 0 and cases['native_proxy_control']['connects'] == 1
        for name, target in [('clone_absent', own / 'new'), ('clone_empty', own / 'empty'), ('clone_nonempty', own / 'nonempty')]:
            if name != 'clone_absent':
                target.mkdir()
            if name == 'clone_nonempty':
                (target / 'preserved').write_text('keep')
            cases[name] = run([scn, '--json', 'clone', 'fixture/repo', target], own, env)
            cases[name]['metadata_exists'] = (target / '.scion/state.json').exists()
        check['clone_precreated_empty'] = cases['clone_empty']['exit_code'] == 0 and cases['clone_empty']['metadata_exists']
        check['clone_nonempty_rejected'] = cases['clone_nonempty']['exit_code'] != 0 and (own / 'nonempty/preserved').read_text() == 'keep'
        # Trace the real native invocations below the real wrapper; synthetic
        # args only, classifications rather than tokens or arbitrary argv.
        trace = own / 'trace'
        shim = own / 'scn'
        shim.write_text('#!/bin/sh\ncase "$*" in\n *--version*) k=version;;\n *whoami*) k=whoami;;\n *) k=business;;\nesac\nprintf "%s\\n" "$k" >> ' + shlex.quote(str(trace)) + '\nexec ' + shlex.quote(str(scn)) + ' "$@"\n')
        shim.chmod(0o700)
        baseline_root = own / 'baseline'
        baseline_root.mkdir(mode=0o700)
        payload = json.dumps({'Root': str(baseline_root), 'Native': str(shim), 'Wrapper': str(wrapper), 'Origin': endpoints['http'], 'Samples': 6}).encode()
        measured = run([args.baseline], work, base, stdin=payload, timeout=45)
        rows = [json.loads(line) for line in measured['stdout'].splitlines()]
        report['existing_path'] = {'rows': rows, 'native_invocations': {name: trace.read_text().splitlines().count(name) for name in ['version', 'whoami', 'business']}}
        for mode in ['wrapper', 'native', 'direct']:
            report['existing_path'][mode] = summary([row['elapsed_ms'] for row in rows if row['mode'] == mode])
        check['existing_prepare_process'] = len(rows) == 18 and all(row['exit_code'] == 0 for row in rows)
        report['directory_scan'] = {'scope': 'equivalent Go WalkDir + file Info operations; not complete policy validation', 'cases': {}}
        scan = work / 'scan'
        scan.mkdir()
        for count in [0, 1000, 10000]:
            for index in range(len(list(scan.iterdir())), count):
                (scan / str(index)).touch()
            measured = run([args.baseline], work, base,
                           stdin=json.dumps({'ScanDir': str(scan), 'Samples': 6}).encode(), timeout=15)
            rows = [json.loads(line) for line in measured['stdout'].splitlines()]
            report['directory_scan']['cases'][str(count)] = summary([row['elapsed_ms'] for row in rows])
        # Conservative policy, preserving full SRT namespaces and strict network.
        policy = {'network': {'allowedDomains': [value.split('://')[1] for key, value in endpoints.items() if key != 'proxy'],
                             'deniedDomains': [], 'strictAllowlist': True, 'requireHostMatch': True,
                             'allowAllUnixSockets': False, 'allowLocalBinding': False},
                  'filesystem': {'denyRead': ['/'], 'allowRead': ['/usr', '/bin', '/sbin', '/lib', '/lib64', '/dev', '/proc', '/etc/ssl/certs', '/etc/alternatives', '/etc/ld.so.cache', '/etc/hosts', '/etc/resolv.conf', '/etc/protocols', '/etc/services', '/etc/nsswitch.conf', str(release), str(own), str(bridge), str(args.baseline.resolve())],
                                 'allowWrite': [str(own)], 'denyWrite': [str(bridge)]},
                  'bwrapPath': '/usr/bin/bwrap', 'socatPath': '/usr/bin/socat', 'ripgrep': {'command': '/usr/bin/rg'},
                  'enableWeakerNestedSandbox': False, 'enableWeakerNetworkIsolation': False, 'allowNestedUserNamespaces': False}
        # Match production routedEndpoint policy: both the alias and its exact
        # resolved loopback:port are needed by the strict address guard.
        policy['network']['allowedDomains'].extend('127.0.0.1:' + endpoints[key].rsplit(':', 1)[1] for key in ['https', 'hub_https'])
        report['policy_sha256'] = hashlib.sha256(json.dumps(policy, sort_keys=True).encode()).hexdigest()
        counter = 0

        def sandbox(binary, argv, extra=None, *, invalid_runtime=False, broken_proxy=False, **kwargs):
            nonlocal counter
            counter += 1
            config, receipt = work / f'config-{counter}.json', work / f'receipt-{counter}.json'
            environment = {**env, 'NO_PROXY': '', 'no_proxy': '', **(extra or {})}
            config.write_text(json.dumps({'runtime': str(work / 'missing-runtime' if invalid_runtime else runtime), 'policy': policy, 'binary': str(binary), 'args': list(map(str, argv)), 'cwd': str(own), 'environment': [f'{k}={v}' for k, v in environment.items()], 'nodeVersion': node_lock['version'], 'brokenProxy': broken_proxy}))
            result = observed(lambda: run(['/bin/bash', '-c', 'exec "$@" 3<"$PROBE_CONFIG" 4>"$PROBE_RECEIPT"', 'probe', node, HERE / 'supervisor.mjs'], own,
                         {**base, 'TMPDIR': str(bridge), 'SCION_PROXY': 'off', 'SCION_TOKEN': 'r0-host-only',
                          'MODEL_API_KEY': 'r0-host-only', 'PROBE_CONFIG': str(config), 'PROBE_RECEIPT': str(receipt)}, **kwargs))
            result['receipt'] = json.loads(receipt.read_text()) if receipt.exists() and receipt.stat().st_size else None
            result['fixture_connects'] = result['connects']
            result['connects'] = result['receipt']['connects'] if result['receipt'] else 0
            result['connect_targets'] = result['receipt']['connect_targets'] if result['receipt'] else []
            config.unlink()
            if receipt.exists():
                receipt.unlink()
            return result

        for code in [0, 1, 5, 127]:
            cases[f'exit_{code}'] = sandbox('/bin/sh', ['-c', f'printf out; printf err >&2; exit {code}'])
            result = cases[f'exit_{code}']
            check[f'exit_{code}'] = result['exit_code'] == code and result['stdout'] == 'out' and result['stderr'] == 'err' and result['receipt'] and result['receipt']['cleanup'] and not result['forced_cleanup']
        cases['runtime_failure'] = sandbox('/bin/true', [], invalid_runtime=True)
        check['runtime_failure_distinct'] = cases['runtime_failure']['exit_code'] == 125 and cases['runtime_failure']['receipt']['failure'] == 'initialize' and cases['runtime_failure']['stdout'] == ''
        cases['stdin'] = sandbox('/bin/cat', [], stdin=b'r0-input\x00bytes\n')
        check['stdin_bytes'] = cases['stdin']['stdout'] == 'r0-input\x00bytes\n'
        cases['isolation'] = sandbox('/bin/sh', ['-c', 'test -z "${SCION_PROXY-}${SCION_TOKEN-}${MODEL_API_KEY-}" && test -r "$SCION_CREDENTIALS_FILE" && test ! -r "$1" && test ! -e /proc/"$2"/environ && test ! -e /proc/"$2"/fd/3 && test ! -e /proc/self/fd/3 && test ! -e /proc/self/fd/4', 'probe', str(other / 'secret'), str(os.getpid())])
        check['private_files_proc_and_control_fds'] = cases['isolation']['exit_code'] == 0
        cases['signal'] = sandbox('/bin/sh', ['-c', 'kill -TERM $$'])
        cases['parent_exit_with_descendant'] = sandbox('/bin/sh', ['-c', 'sleep 60 & exit 0'], timeout=5)
        check['parent_exit_descendants_settled'] = not cases['parent_exit_with_descendant']['forced_cleanup'] and cases['parent_exit_with_descendant']['remaining'] == 0
        cases['cancel'] = sandbox('/bin/sh', ['-c', 'sleep 60 & wait'], cancel_after=1.5)
        check['cancel_descendants'] = not cases['cancel']['forced_cleanup'] and cases['cancel']['remaining'] == 0 and cases['cancel']['exit_code'] != 0 and cases['cancel']['receipt'] and cases['cancel']['receipt']['cleanup']
        # Proxy-only names cannot resolve directly on the host or inside SRT.
        tls = {'SCION_TLS_CA_FILE': str(cert), 'SCION_ENDPOINT': endpoints['routed_https'],
               'SCION_HUB': endpoints['hub_https']}
        for scheme in ['routed_http', 'routed_https']:
            result = sandbox(scn, ['--json', 'whoami', endpoints[scheme]], tls, timeout=8)
            cases[f'srt_scn_{scheme}'] = result
            check[f'srt_scn_{scheme}'] = identity(result) and result['connects'] > 0
        hub_args = ['--json', '--repo', 'fixture/repo', 'review', 'ls']
        cases['srt_hub'] = sandbox(scn, hub_args, tls, timeout=8)
        check['srt_hub'] = cases['srt_hub']['exit_code'] == 0 and any(
            r['endpoint'] == 'hub_tls' and r['method'] == 'ListReviews' and r['authenticated']
            for r in cases['srt_hub']['requests']) and endpoints['hub_https'].split('://')[1] in cases['srt_hub']['connect_targets']
        cases['srt_tls_untrusted'] = sandbox(scn, ['--json', 'whoami', endpoints['routed_https']])
        check['srt_tls_untrusted'] = cases['srt_tls_untrusted']['exit_code'] != 0 and cases['srt_tls_untrusted']['connects'] > 0 and not cases['srt_tls_untrusted']['requests']
        cases['srt_wrong_ca'] = sandbox(scn, ['--json', 'whoami', endpoints['routed_https']], {'SCION_TLS_CA_FILE': str(own / 'wrong-ca.pem')})
        check['srt_wrong_ca'] = cases['srt_wrong_ca']['exit_code'] != 0 and cases['srt_wrong_ca']['connects'] > 0 and not cases['srt_wrong_ca']['requests']
        for name, extra in [('loopback', {}), ('localhost', {}), ('no_proxy', {'NO_PROXY': 'r0-scion.execution.invalid'}),
                            ('no_proxy_lower', {'no_proxy': 'r0-scion.execution.invalid'})]:
            origin = endpoints['http'] if name == 'loopback' else endpoints['https'] if name == 'localhost' else endpoints['routed_https']
            result = sandbox(scn, ['--json', 'whoami', origin], {**tls, **extra}, timeout=8)
            cases[f'srt_{name}_denied'] = result
            check[f'srt_{name}_denied'] = result['exit_code'] == 4 and result['connects'] == 0 and not result['requests']
        cases['srt_bad_proxy'] = sandbox(scn, ['--json', 'whoami', endpoints['routed_https']], tls, broken_proxy=True, timeout=8)
        check['srt_bad_proxy'] = cases['srt_bad_proxy']['exit_code'] == 4 and not cases['srt_bad_proxy']['requests']
        cases['srt_proxy_control'] = sandbox('/usr/bin/curl', ['--silent', '--show-error', '--http2', '--max-time', '3', '--cacert', str(cert), endpoints['routed_https']], timeout=8)
        check['srt_proxy_control'] = cases['srt_proxy_control']['exit_code'] == 0 and len(cases['srt_proxy_control']['requests']) == 1
        cases['srt_endpoint_denied'] = sandbox(scn, ['--json', 'whoami', endpoints['routed_https'].replace('r0-scion.', 'denied.')], tls, timeout=8)
        check['unapproved_endpoint_denied'] = cases['srt_endpoint_denied']['exit_code'] == 4 and cases['srt_endpoint_denied']['connects'] > 0 and not cases['srt_endpoint_denied']['requests']
        target = own / 'srt-empty'
        target.mkdir(mode=0o700)
        cases['srt_clone_empty'] = sandbox(scn, ['--json', 'clone', 'fixture/repo', target], tls, timeout=8)
        metadata = target / '.scion/state.json'
        cases['srt_clone_empty']['state'] = json.loads(metadata.read_text()) if metadata.exists() else None
        check['srt_clone_precreated_empty'] = cases['srt_clone_empty']['exit_code'] == 0 and metadata.exists()

        # The real current Prepare/Process code, enclosed as a whole in SRT.
        # This is a baseline, not the per-invocation backend planned for R1a.
        payload_srt = json.dumps({'Root': str(baseline_root), 'Native': str(shim), 'Wrapper': str(wrapper),
                                  'Origin': endpoints['routed_http'], 'Samples': 6}).encode()
        measured = sandbox(args.baseline, [], stdin=payload_srt, timeout=45)
        rows = [json.loads(line) for line in measured['stdout'].splitlines()]
        report['existing_path_srt'] = {'rows': rows, 'enclosure': measured}
        for mode in ['wrapper', 'native', 'direct']:
            samples = [row['elapsed_ms'] for row in rows if row['mode'] == mode]
            if len(samples) == 6:
                report['existing_path_srt'][mode] = summary(samples)
        check['srt_existing_prepare_process'] = len(rows) == 18 and all(row['exit_code'] == 0 for row in rows)

        # Bound each real wrapper invocation separately, preserving its self-check.
        # Include startup and settlement in version+whoami and business totals.
        sequences = []
        for sample in range(6):
            calls = [sandbox(wrapper, argv, {'TEAMX_SCN_BIN': str(shim), 'SCION_ENDPOINT': endpoints['routed_http'],
                                            'SCION_HUB': endpoints['routed_http']}, timeout=8)
                     for argv in [['--version'], ['--json', 'whoami', endpoints['routed_http']], ['--json', 'repo', 'ls']]]
            sequences.append({'sample': sample, 'calls': calls, 'verify_ms': sum(r['elapsed_ms'] for r in calls[:2]),
                              'total_ms': sum(r['elapsed_ms'] for r in calls)})
        report['srt_wrapper_sequence'] = {'rows': sequences,
            'verification': summary([r['verify_ms'] for r in sequences]),
            'total': summary([r['total_ms'] for r in sequences])}
        check['srt_wrapper_sequence'] = all(all(c['exit_code'] == 0 for c in r['calls']) and identity(r['calls'][1]) for r in sequences)
        budget = {'limit_ms': 8000, 'wrapper_verify_max_ms': max(r['verify_ms'] for r in sequences),
                  'core_tls_ms': cases['srt_scn_routed_https']['elapsed_ms'], 'hub_tls_ms': cases['srt_hub']['elapsed_ms']}
        budget['passed'] = check['srt_wrapper_sequence'] and check['srt_scn_routed_https'] and check['srt_hub'] and max(budget[k] for k in ['wrapper_verify_max_ms', 'core_tls_ms', 'hub_tls_ms']) < 8000
        report['eight_second_budget'] = budget
        startup = [sandbox('/bin/true', []) for _ in range(6)]
        report['srt_startup'] = summary([row['elapsed_ms'] for row in startup])
        report['srt_startup']['receipts'] = [row['receipt'] for row in startup]
        report['requests'] = json.loads((fdir / 'requests.json').read_text())
        # Any forced cleanup is a blocking failure, including diagnostics.
        check['all_cases_settled'] = all(not r['forced_cleanup'] and r['remaining'] == 0 for r in cases.values()) and all(
            not c['forced_cleanup'] and c['remaining'] == 0 for r in sequences for c in r['calls']) and all(
            not r['forced_cleanup'] and r['remaining'] == 0 for r in [measured, *startup])
        # A supervisor startup failure cannot count as a successful deny test.
        completed = [r for name, r in cases.items() if 'receipt' in r and name != 'runtime_failure']
        completed.extend([measured, *startup, *(c for r in sequences for c in r['calls'])])
        check['all_srt_commands_completed'] = all(r['receipt'] and r['receipt']['stage'] == 'done' and r['receipt']['cleanup'] for r in completed)
        report['status'] = 'compatible' if all(check.values()) else 'incompatible'
    finally:
        if fixture is not None:
            fixture.terminate()
            fixture.wait(timeout=4)
        # Only synthetic credentials exist; keep receipts, remove private keys.
        for path in [work / 'fixture/key.pem', work / 'fixture/wrong-key.pem', work / 'own/credentials.json', work / 'own/baseline/scion-profiles/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa/credentials.json']:
            path.unlink(missing_ok=True)
        (work / 'report.json').write_text(json.dumps(report, indent=2) + '\n')
    print(json.dumps({'status': report['status'], 'checks': report['checks']}))
    return 0 if report['status'] == 'compatible' else 1


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--release', required=True, type=Path)
    parser.add_argument('--work', required=True, type=Path)
    parser.add_argument('--baseline', required=True, type=Path)
    parser.add_argument('--source', type=Path, default=HERE.parent.parent, help='protected checkout containing current dependency locks')
    sys.exit(experiment(parser.parse_args()))
