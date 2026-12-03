#!/usr/bin/env python3
"""G4: native Gmail development delivery, no OS service or Google access.

Audit 16 actual static selections, default/legacy identity, compiler inputs and
resource bytes. Package representative standard/core/full archives using the
original offline packager; verify real same-composition upgrade and refusal.
Only explicitly allowed source files enter the disposable checkout.
"""
import argparse
import hashlib
import http.server
import importlib.util
import json
import os
from pathlib import Path
import shutil
import subprocess
import tarfile
import threading

ROOT = Path(__file__).resolve().parent.parent
spec = importlib.util.spec_from_file_location('matrix', ROOT / 'build/matrix.py')
matrix = importlib.util.module_from_spec(spec)
spec.loader.exec_module(matrix)
gate = matrix.gate
PROVIDERS = ('gitlab', 'lark', 'scion', 'gmail')
# Extend only this invocation of the existing gate; original three-platform
# acceptance and its stable ordering remain unchanged.
gate.PROVIDERS = PROVIDERS
gate.CHANNELS = dict(gate.CHANNELS, gmail=('messages',))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--output', type=Path, required=True, help='new private evidence directory')
    parser.add_argument('--cache', type=Path, default=ROOT / '.packaging/cache')
    args = parser.parse_args()
    out = args.output.resolve()
    out.mkdir(parents=True, mode=0o700, exist_ok=False)
    env = {k: v for k, v in os.environ.items() if not k.startswith(
        ('TEAMX_', 'DSH_', 'GITLAB_', 'SCION_', 'LARK_', 'FEISHU_', 'GOOGLE_', 'GMAIL_'))}
    env.update(GOWORK='off', GOTOOLCHAIN='local', CGO_ENABLED='0')
    env.setdefault('GOMAXPROCS', '4')
    summary = {'status': 'incomplete', 'candidates': [], 'archives': [],
               'limits': ['native unsigned development archives only; no OS service installation or publication',
                          'G1b read tools and G2 notification implementation; natural new-mail increment remains unverified',
                          'no real Google accounts, models, credentials or mailbox data']}

    def run(name, argv, cwd=ROOT, extra=None, timeout=1200, expected=0):
        print(name, flush=True)
        result = gate.command(list(map(str, argv)), cwd, extra or env, timeout)
        gate.save(out / (name + '.json'), result)
        assert result['exit'] == expected, f"{name}: inspect {out / (name + '.json')}"
        return result['stdout']

    def freeze(destination):
        run('clone-' + destination.name, ['git', 'clone', '--shared', '--no-checkout', ROOT, destination])
        run('checkout-' + destination.name, ['git', 'checkout', '--detach', 'HEAD'], destination)
        tracked = subprocess.check_output(['git', 'ls-files', '-z'], cwd=ROOT).decode().split('\0')
        new = subprocess.check_output(['git', 'ls-files', '--others', '--exclude-standard', '-z'], cwd=ROOT).decode().split('\0')
        source_roots = {'builtin', 'internal', 'platform', 'build', 'scripts', 'docs'}
        extensions = {'.go', '.mjs', '.py', '.tmpl', '.md', '.css', '.json'}
        files = {p for p in tracked if p} | {p for p in new if p and
            Path(p).parts[0] in source_roots and Path(p).suffix in extensions}
        manifest = {}
        for relative in sorted(files):
            source, target = ROOT / relative, destination / relative
            if not source.exists():
                if target.exists(): target.unlink()
                continue
            assert source.is_file() and not source.is_symlink(), relative
            target.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy2(source, target)
            manifest[relative] = matrix.sha(target)
        gate.save(out / ('source-' + destination.name + '.json'), manifest)
        assert not (destination / 'gwscli-secret').exists()

    class Tripwire(http.server.BaseHTTPRequestHandler):
        calls = []

        def do_CONNECT(self):
            self.calls.append(self.path)
            self.send_error(502)

        do_GET = do_CONNECT
        do_POST = do_CONNECT

        def log_message(self, *_):
            pass

    tripwire = http.server.ThreadingHTTPServer(('127.0.0.1', 0), Tripwire)
    threading.Thread(target=tripwire.serve_forever, daemon=True).start()
    runtime_env = dict(env, HTTPS_PROXY=f'http://127.0.0.1:{tripwire.server_port}',
                       HTTP_PROXY=f'http://127.0.0.1:{tripwire.server_port}', NO_PROXY='127.0.0.1,localhost')

    try:
        source = out / 'source'
        freeze(source)
        summary['head'] = run('head', ['git', 'rev-parse', 'HEAD'], source).strip()
        summary['go_version'] = run('go-version', ['go', 'version']).strip()
        summary['verifier_inputs'] = {p: matrix.sha(ROOT / p) for p in (
            'build/gmail_delivery.py', 'build/matrix.py', 'testdata/platform-matrix/acceptance.py',
            'internal/room/platform_gmail_delivery_e2e_test.go')}
        policy = json.loads((source / 'build/recipe/platform-delivery.json').read_text())
        assert policy['schema_version'] == 2 and policy['default_platforms'] == list(PROVIDERS[:3])
        inventory = json.loads((source / 'internal/web/resources.json').read_text())
        builder = out / 'teamx-build'
        run('builder', ['go', 'build', '-mod=readonly', '-o', builder, './cmd/teamx-build'], source / 'build')
        # Compare identities with the actual pre-Gmail source policy, not a
        # recomputed expectation that could mask an accidental ID change.
        old_policy = run('old-policy', ['git', 'show', 'HEAD:build/recipe/platform-delivery.json'], source)
        old_builder_source = out / 'old-build'
        shutil.copytree(source / 'build', old_builder_source)
        (old_builder_source / 'recipe/platform-delivery.json').write_text(old_policy)
        old_command = old_builder_source / 'cmd/identities/main.go'
        old_command.parent.mkdir()
        old_command.write_text('''package main
import (
 "encoding/json"
 "os"
 "github.com/go-aie/teamx/build/recipe"
)
func main() {
 names := []string{"gitlab", "lark", "scion"}
 all := map[string]recipe.Composition{}
 for mask := range 8 {
  selected := []string{}
  for i, name := range names { if mask & (1 << i) != 0 { selected = append(selected, name) } }
  for _, variant := range []string{"selected/v1", "legacy-full/v1"} {
   n, err := recipe.Normalize(recipe.Recipe{SchemaVersion:1, TeamXVersion:"v0.0.0", Platforms:&selected, ResourceVariant:variant})
   if err != nil { panic(err) }
   key, _ := json.Marshal(selected)
   all[string(key)+variant] = n.Composition
  }
 }
 if err := json.NewEncoder(os.Stdout).Encode(all); err != nil { panic(err) }
}
''')
        old_identities = json.loads(run('old-identities', ['go', 'run', './cmd/identities'], old_builder_source))

        def build(name, selected, profile='standard', legacy=False, omit=False, src=source):
            cell = out / name
            cell.mkdir()
            recipe = cell / 'input.json'
            value = {'schema_version': 1, 'teamx_version': 'v0.0.0', 'profile': profile}
            if not omit: value['platforms'] = selected
            if not legacy: value['resource_variant'] = 'selected/v1'
            gate.save(recipe, value)
            result = json.loads(run(name + '-build', [builder, '-recipe', recipe, '-source', src,
                                                      '-output-dir', cell / 'candidate']))
            binary, records = Path(result['BinaryPath']), Path(result['RecordPath'])
            row = dict(name=name, **matrix.evidence(records, binary, result, selected))
            normalized = json.loads((records / 'recipe.json').read_text())
            resources = normalized.get('resources')
            sdk = json.loads((records / 'record.json').read_text())
            main_input = next(i['files'] for i in sdk['inputs'] if i['module'] == 'github.com/go-aie/teamx')
            actual = {p.removeprefix('internal/web/') for p in main_input if p.startswith('internal/web/assets/')}
            expected = set(inventory['assets'])
            resource_platforms = set(selected) | (set(PROVIDERS[:3]) if legacy else set())
            for provider, paths in inventory['platforms'].items():
                if provider not in resource_platforms: expected.difference_update(paths)
            assert actual == expected, actual ^ expected
            if resources:
                for path, digest in resources['original_inputs'].items():
                    assert matrix.sha(src / path) == digest, path
                for path, digest in resources['derived_inputs'].items():
                    if path in main_input: assert digest == main_input[path], path
            data = binary.read_bytes()
            for provider, paths in inventory['platforms'].items():
                for path in paths:
                    assert ((src / 'internal/web' / path).read_bytes() in data) == (provider in resource_platforms), path
            assert (b'Gmail search, message and thread text; read only' in data) == ('gmail' in selected)
            assert b'gwscli-secret/' not in data
            if 'gmail' not in selected:
                key = json.dumps(selected, separators=(',', ':')) + row['composition']['resource_variant']
                assert row['composition'] == old_identities[key], 'old composition identity changed'
            run(name + '-verify', [builder, '-recipe', recipe, '-source', src,
                                  '-verify-binary', binary, '-build-record', records])
            legacy_derivation = legacy and resources is not None
            run(name + '-accept', ['node', src / 'scripts/package.mjs', '--offline', '--accept-only',
                                  '--profile', profile, '--recipe', recipe, '--binary', binary,
                                  '--build-record', records, '--accept-report', cell / 'accepted.json'], src,
                expected=1 if legacy_derivation else 0)
            if legacy_derivation:
                refusal = json.loads((out / (name + '-accept.json')).read_text())
                assert 'Unsupported resource derivation for packaging' in refusal['stderr']
                row['packager_acceptance'] = 'refused: optional legacy derivation; use selected/v1'
            row.update(status='passed', embedded_assets=len(actual), resources=resources,
                       binary=str(binary), records=str(records), recipe=str(recipe), source=str(src))
            summary['candidates'].append(row)
            gate.save(out / 'summary.json', summary)
            return row

        candidates = {}
        for mask in [7, 8, 15, 0] + [m for m in range(16) if m not in (7, 8, 15, 0)]:
            selected = sorted(p for i, p in enumerate(PROVIDERS) if mask & 1 << i)
            name = '-'.join(selected) or 'none'
            row = build(name, selected)
            candidates[mask] = row
            if mask in (7, 8, 15, 0):
                cell = out / name
                row['smoke'] = gate.smoke(cell, Path(row['binary']), runtime_env, selected, guidance=True)
                assert not Tripwire.calls, Tripwire.calls
            gate.save(out / 'summary.json', summary)

        # Omitted/default source embed and old resource variant remain separate
        # checks: Gmail is never silently appended to historical full resources.
        for selected in (list(PROVIDERS[:3]), ['gmail'], []):
            build('legacy-' + ('-'.join(selected) or 'none'), sorted(selected), legacy=True,
                  omit=selected == list(PROVIDERS[:3]))

        def package(row):
            name, src = row['name'], Path(row['source'])
            profile = json.loads(Path(row['recipe']).read_text())['profile']
            directory = out / (name + '-archive')
            run(name + '-package', ['node', src / 'scripts/package.mjs', '--offline', '--smoke', 'full',
                '--profile', profile, '--recipe', row['recipe'], '--binary', row['binary'],
                '--build-record', row['records'], '--cache-dir', args.cache.resolve(), '--output-dir', directory], src)
            archive, = directory.glob('*.tar.gz')
            stem = archive.name.removesuffix('.tar.gz')
            with tarfile.open(archive) as tar:
                manifest = json.load(tar.extractfile(stem + '/manifest.json'))
                assert manifest['composition'] == row['composition']
                assert manifest['build']['binary_sha256'] == row['binary_sha256']
                assert not any('/gwscli-secret/' in p or '/.local/' in p for p in tar.getnames())
                assert hashlib.sha256(tar.extractfile(stem + '/bin/teamx').read()).hexdigest() == row['binary_sha256']
            report = json.loads((directory / (stem + '-report.json')).read_text())
            assert report['status'] == 'passed' and report['smoke_level'] == 'full'
            result = {'archive': str(archive), 'sha256': matrix.sha(archive), 'profile': profile,
                      'target': manifest['target'], 'composition': manifest['composition'], 'status': 'passed'}
            if profile == 'core':
                rejected = gate.command([row['binary'], 'service', 'install', '--archive', str(archive),
                    '--sha256', result['sha256'], '--server-root', str(directory / 'rejected-service'),
                    '--home', str(directory / 'rejected-home')], directory, dict(runtime_env, HOME=str(directory / 'account')), 120)
                gate.save(directory / 'service-refusal.json', rejected)
                assert rejected['exit'] != 0 and 'standard archive' in rejected['stderr'], rejected
                assert not (directory / 'rejected-home').exists()
                assert not (directory / 'rejected-service/current').exists()
            summary['archives'].append(result)
            gate.save(out / 'summary.json', summary)
            return result

        archives = {mask: package(candidates[mask]) for mask in (7, 8, 15, 0)}
        package(build('gmail-core', ['gmail'], profile='core'))
        package(build('gmail-full', ['gmail'], profile='full'))
        next_source = out / 'next-source'
        freeze(next_source)
        run('next-version', ['git', '-c', 'user.name=TeamX acceptance', '-c', 'user.email=acceptance@example.invalid',
             '-c', 'commit.gpgsign=false', 'commit', '--allow-empty', '-m', 'Isolated Gmail G4 upgrade version'], next_source)
        next_archive = package(build('gmail-next', ['gmail'], src=next_source))
        run('real-archive-upgrade', ['go', 'test', '-tags=e2e', './internal/room', '-run', '^TestGmailDeliveryRealArchives$',
             '-count=1', '-v', '-timeout=12m'], source, dict(env,
             TEAMX_GMAIL_DELIVERY_ARCHIVE=archives[8]['archive'], TEAMX_GMAIL_DELIVERY_NEXT=next_archive['archive'],
             TEAMX_GMAIL_DELIVERY_OTHER=archives[0]['archive']))
        summary.update(status='passed', same_composition_upgrade='passed; real second archive and reacceptance',
                       cross_composition_refusal='passed; installation tree unchanged', no_account_network=Tripwire.calls)
        assert all(matrix.sha(ROOT / p) == digest for p, digest in summary['verifier_inputs'].items())
    except Exception as error:
        summary.update(status='failed', error=repr(error))
        raise
    finally:
        tripwire.shutdown()
        tripwire.server_close()
        gate.save(out / 'summary.json', summary)
    print(out / 'summary.json', flush=True)


if __name__ == '__main__':
    main()
