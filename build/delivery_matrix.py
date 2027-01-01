#!/usr/bin/env python3
"""P5b.4: native archives and isolated installation acceptance.

Builds all eight standard selections plus full/empty core through the original
packager, then uses the existing opt-in macOS launchd test. Linux uses
--archives-only followed by linux_delivery_matrix.py. No real accounts or
models are used. Other release targets and full retain their release gates.
"""
import argparse
from concurrent.futures import ThreadPoolExecutor
import importlib.util
import json
import os
from pathlib import Path
import shutil
import subprocess
import tarfile
import threading
import time

ROOT = Path(__file__).resolve().parent.parent
spec = importlib.util.spec_from_file_location('matrix', ROOT / 'build/matrix.py')
matrix = importlib.util.module_from_spec(spec)
spec.loader.exec_module(matrix)
gate = matrix.gate


def check_product_selection(source, manifest, recipe, embedded, entry, binary, paths, routed):
    composition = manifest['composition']
    assert composition == recipe['composition'] == manifest['build']['composition']
    assert recipe.get('model_routing', '') == ('opencsg-auto' if routed else '')
    plugin = 'builtin/modelrouting/opencsg'
    package = 'github.com/go-aie/teamx/' + plugin
    assert (package in composition['entries']) == routed
    assert (package.encode() in entry) == routed
    assert any(path.startswith(plugin + '/') for path in embedded) == routed
    provider = plugin + '/provider.mjs'
    assert (provider in embedded) == routed
    assert ((source / provider).read_bytes() in binary) == routed
    for marker in (b'CSG-Router-Auto-Profile', b'CSG-Router-Turn-Id', b'CSG-Router-Session-Id'):
        assert (marker in binary) == routed, marker
    scion = 'scion' in composition['platforms']
    assert ('bin/teamx-scion' in paths) == scion
    assert ('scion-parallel-development' in manifest['teams']) == scion
    if not scion:
        assert 'scn' not in manifest['delivery']['host_dependencies']
        assert 'scn' not in manifest['dependencies']
        assert not any(p.startswith(('bin/scn', 'runtime/scn/', 'THIRD_PARTY_NOTICES/scn-')) or
                       (p.startswith('share/teamx/teams/') and 'scion' in p.lower()) for p in paths)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--output', required=True, type=Path)
    parser.add_argument('--cache', type=Path, default=ROOT / '.packaging/cache')
    parser.add_argument('--applications', action='store_true', help='Compare standard and local-only standard, then upgrade local and restore')
    parser.add_argument('--products', action='store_true', help='Implicit products, old explicit core and a custom selected archive')
    parser.add_argument('--resume', action='store_true', help='recheck retained archives in an existing evidence directory')
    parser.add_argument('--jobs', type=int, choices=(1, 2), default=1, help='independent archive builds and isolated installations')
    parser.add_argument('--archives-only', action='store_true', help='native archive gate only; Linux systemd installation uses linux_delivery_matrix.py')
    parser.add_argument('--collaboration', action='store_true', help='Bounded collaboration delivery: empty core, Scion standard, Scion core host-dependency contract; archives only.')
    args = parser.parse_args()
    assert not args.applications or not (args.products or args.collaboration)
    if args.collaboration:
        assert args.archives_only and not args.products, '--collaboration requires --archives-only and excludes --products'
    out = args.output.resolve()
    out.mkdir(parents=True, exist_ok=args.resume, mode=0o700)
    if args.resume and (out / 'summary.json').exists():
        shutil.copy2(out / 'summary.json', out / 'summary-before-resume.json')
    env = {k: v for k, v in os.environ.items() if not k.startswith(('TEAMX_', 'DSH_', 'GITLAB_', 'SCION_', 'LARK_', 'FEISHU_'))}
    env.update(GOWORK='off', GOTOOLCHAIN='local', CGO_ENABLED='0')
    summary_lock = threading.Lock()
    summary = {'status': 'incomplete', 'archives': [], 'installations': [],
               'verifier_inputs': {p: matrix.sha(ROOT / p) for p in (
                   'build/delivery_matrix.py', 'testdata/platform-matrix/acceptance.py', 'internal/room/service_native_integration_test.go',
                   'internal/web/tests/selected_resources_browser.mjs')},
               'limits': ['Native host only; archive-only runs do not qualify service installation.',
                          'Explicit local dirty source snapshot; unsigned development archives, no publication.',
                          'No real models/provider accounts, deployment or daily data migration.']}

    def run(name, argv, cwd=ROOT, extra=None, timeout=1200):
        print(name, flush=True)
        result = gate.command(list(map(str, argv)), cwd, extra or env, timeout)
        gate.save(out / (name + '.json'), result)
        assert result['exit'] == 0, f"{name}: inspect {out / (name + '.json')}"
        return result['stdout']

    def freeze(destination):
        # Only tracked files and explicitly listed source extensions. No ignored
        # caches, credentials, runtime homes or private deployment files.
        run('clone-' + destination.name, ['git', 'clone', '--shared', '--no-checkout', ROOT, destination])
        run('checkout-' + destination.name, ['git', 'checkout', '--detach', 'HEAD'], destination)
        tracked = subprocess.check_output(['git', 'ls-files', '-z'], cwd=ROOT).decode().split('\0')
        new = subprocess.check_output(['git', 'ls-files', '--others', '--exclude-standard', '-z'], cwd=ROOT).decode().split('\0')
        files = [p for p in tracked if p] + [p for p in new if p and (
            Path(p).suffix in ('.go', '.mjs', '.py', '.tmpl') or p == 'build/recipe/supply.json')]
        manifest = {}
        new_team_files = []
        for relative in files:
            source, target = ROOT / relative, destination / relative
            if not source.exists():
                if target.exists(): target.unlink()
                continue
            assert source.is_file() and not source.is_symlink(), relative
            if relative.startswith('.teamx/teams/') and relative in tracked and not target.exists():
                new_team_files.append(relative)
            target.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy2(source, target)
            manifest[relative] = matrix.sha(target)
        # The packager verifies the team inventory against git ls-files.
        if new_team_files:
            run('team-files-' + destination.name, ['git', 'add', '--intent-to-add', '--', *new_team_files], destination)
        gate.save(out / ('source-' + destination.name + '.json'), manifest)

    def package(source, name, selected, profile, variant="selected/v1", implicit=False, applications=None):
        cell = out / name
        cell.mkdir(exist_ok=args.resume)
        recipe = cell / 'input.json'
        # A resumed run may meet an earlier explicitly started packager. Its
        # original output lock remains the authority; never start a competitor.
        deadline = time.monotonic() + 1200
        while args.resume and list(cell.glob('.*.build-lock')):
            assert time.monotonic() < deadline, f'inspect active output lock in {cell}'
            time.sleep(1)
        if not implicit:
            value = {'schema_version': 1, 'teamx_version': 'v0.0.0', 'profile': profile}
            if name != 'legacy-core': value.update(platforms=selected, resource_variant=variant)
            if applications is not None: value["application_plugins"] = applications
            gate.save(recipe, value)
        if not args.resume or not list(cell.glob('*.tar.gz')):
            run(name + '-package', ['node', source / 'scripts/package.mjs', '--offline', '--smoke', 'full',
                                   '--profile', profile, *([] if implicit else ['--recipe', recipe]), '--cache-dir', args.cache.resolve(),
                                   '--output-dir', cell], source)
        archives = list(cell.glob('*.tar.gz'))
        assert len(archives) == 1
        archive = archives[0]
        stem = archive.name.removesuffix('.tar.gz')
        with tarfile.open(archive, 'r:gz') as tar:
            def read(path): return tar.extractfile(stem + '/' + path).read()
            tar_names = set(tar.getnames())
            manifest = json.loads(read('manifest.json'))
            record = json.loads(read('share/teamx/build/record.json'))
            build_recipe = json.loads(read('share/teamx/build/recipe.json'))
            composition = manifest['composition']
            assert composition['platforms'] == selected
            assert composition.get('application_plugins') == applications
            assert composition['schema_version'] == (1 if applications is None else 2)
            assert manifest['build']['packaging_contract'] == 'delivery/v1'
            assert composition['resource_variant'] == variant
            expected_name = run(name + '-name', ['node', '--input-type=module', '-e',
                "import {packageName} from './scripts/package-profiles.mjs'; console.log(packageName(...JSON.parse(process.argv[1])))",
                json.dumps([manifest['version'], manifest['target'], profile, composition])], source).strip()
            assert stem == expected_name
            binary = read('bin/teamx')
            assert matrix.hashlib.sha256(binary).hexdigest() == manifest['build']['binary_sha256']
            for provider, paths in inventory['platforms'].items():
                for path in paths:
                    assert ((source / 'internal/web' / path).read_bytes() in binary) == (provider in selected), path
            for provider in gate.PROVIDERS:
                for path in (source / 'internal/app/builtinplatforms' / provider / 'guidance').glob('*.md'):
                    assert (path.read_bytes() in binary) == (provider in selected), str(path)
            embedded = next(i['files'] for i in record['inputs'] if i['module'] == 'github.com/go-aie/teamx')
            matrix.check_application_packages({str(Path(path).parent) for path in embedded if path.endswith('.go')}, applications)
            check_product_selection(source, manifest, build_recipe, embedded, read('share/teamx/build/project/main.go'),
                                    binary, {path.removeprefix(stem + '/') for path in tar_names},
                                    implicit and profile in ('opencsg', 'full'))
            expected = set(inventory['assets'])
            for provider, paths in inventory['platforms'].items():
                if provider not in selected: expected.difference_update(paths)
            actual = {p.removeprefix('internal/web/') for p in embedded if p.startswith('internal/web/assets/')}
            assert actual == expected
            # The SDK's actual compiler inputs also identify every compiled
            # native package. Do not invent a dependencies.json in the archive:
            # packaging deliberately preserves only its established records.
            for item in record['inputs']:
                assert not item['module'].startswith('github.com/RussellLuo/gordis')
                for path in item['files']:
                    if not path.endswith('.go'): continue
                    package = item['module'] + '/' + str(Path(path).parent)
                    owner = gate.owner_of(package)
                    assert owner is None or owner in selected, package
        if profile == 'core':
            if 'scion' in selected:
                assert 'scn' in manifest['delivery']['host_dependencies']
                assert 'scn' not in manifest['delivery']['bundled_dependencies']
                assert 'scn' not in manifest['dependencies']
                assert stem + '/bin/scn' not in tar_names
            if not selected:
                symbol_cell = cell / 'archive-symbols'
                symbol_cell.mkdir(exist_ok=args.resume)
                cli_symbols = symbol_cell / 'teamx'
                cli_symbols.write_bytes(binary)
                cli_symbols.chmod(0o700)
                compiled = {}
                for item in record['inputs']:
                    for path in item['files']:
                        if not path.endswith('.go'): continue
                        package = item['module'] + '/' + str(Path(path).parent)
                        compiled.setdefault(package, {'ImportPath': package, 'GoFiles': []})['GoFiles'].append(Path(path).name)
                packages = list(compiled.values())
                gate.m1_query_probe(symbol_cell, cli_symbols, env, packages, selected)
                gate.m2a_scion_probe(symbol_cell, cli_symbols, env, packages, selected)
                gate.m2c_lark_probe(symbol_cell, cli_symbols, env, packages, selected)
                gate.m2d_gmail_probe(symbol_cell, cli_symbols, env, packages, selected)
                gate.m2b_migrated_families_probe(symbol_cell, selected, packages)
                cli_symbols.unlink()
        if profile == 'custom':
            assert set(manifest['dependencies']) == {'node', 'dsh', 'glab', 'scn'}
            assert not manifest['delivery']['host_dependencies']
            assert {p['destination'] for p in manifest['delivery']['programs']} == {'bin/teamx-gitlab', 'bin/teamx-scion'}
            assert 'server_deployment' not in manifest and 'execution_runtimes' not in manifest
            assert all(stem + '/bin/' + name in tar_names for name in ('teamx-gitlab', 'teamx-scion', 'glab', 'scn'))
            assert not any(path.startswith((stem + '/bin/lark-cli', stem + '/runtime/lark/')) for path in tar_names)
        if profile in ('core', 'custom'):
            cli = cell / (profile + '-cli')
            cli.write_bytes(binary)
            cli.chmod(0o700)
            if profile == 'custom' or not selected:
                runtime_receipt = cell / 'archive-runtime.json'
                if runtime_receipt.exists():
                    assert json.loads(runtime_receipt.read_text())['binary_sha256'] == matrix.sha(cli)
                else:
                    assert not (cell / 'archive-runtime').exists(), 'preserve incomplete runtime probe before retry'
                    (cell / 'archive-runtime').mkdir()
                    runtime = gate.smoke(cell / 'archive-runtime', cli, env, selected, guidance=True)
                    gate.save(runtime_receipt, {'status': 'passed', 'binary_sha256': matrix.sha(cli), 'runtime': runtime})
            rejected_home, rejected_root = cell / 'rejected-home', cell / 'rejected-service'
            rejected = gate.command([str(cli), 'service', 'install', '--archive', str(archive),
                                     '--sha256', matrix.sha(archive), '--server-root', str(rejected_root),
                                     '--home', str(rejected_home)], cell,
                                    dict(env, HOME=str(cell / 'account')), 180)
            gate.save(cell / (profile + '-service-refusal.json'), rejected)
            assert rejected['exit'] != 0 and 'standard archive' in rejected['stderr'], rejected
            assert not rejected_home.exists() and not (rejected_root / 'current').exists()
            assert not (rejected_root / 'service.json').exists()
            cli.unlink()
            shutil.rmtree(rejected_root)
        report = json.loads((cell / (stem + '-report.json')).read_text())
        assert report['status'] == 'passed' and report['smoke_level'] == 'full'
        assert report['archive_sha256'] == matrix.sha(archive)
        if args.products or args.applications:
            transport = cell / 'transport'
            transport.mkdir(exist_ok=args.resume)
            for suffix in ('.tar.gz', '.tar.gz.sha256', '-report.json', '-timing.json'):
                original, copied = cell / (stem + suffix), transport / (stem + suffix)
                if not copied.exists(): os.link(original, copied)
            receipt = run(name + '-snapshot', ['node', '--input-type=module', '-e',
                "import {inspectSnapshot} from './scripts/package-ci.mjs'; console.log(JSON.stringify(inspectSnapshot(...JSON.parse(process.argv[1]))))",
                json.dumps([str(transport), manifest['target'], profile, manifest['source']['commit']])], source)
            gate.save(cell / 'snapshot.json', json.loads(receipt))
        row = {'name': name, 'archive': str(archive), 'sha256': matrix.sha(archive),
               'manifest_sha256': report['manifest_sha256'], 'composition': composition,
               'profile': profile, 'target': manifest['target'], 'delivery': manifest['delivery'],
               'embedded_assets': len(expected), 'full_smoke': 'passed', 'status': 'passed'}
        with summary_lock:
            summary['archives'].append(row)
            gate.save(out / 'summary.json', summary)
        # Resource views and build projects are temporary packager paths already
        # removed by packaging. The archive retains original SDK records.
        return row

    try:
        assert args.archives_only or os.uname().sysname == 'Darwin', 'Use --archives-only on Linux, then the isolated systemd gate'
        source = out / 'source'
        if not source.exists(): freeze(source)
        summary['source_head'] = run('head', ['git', 'rev-parse', 'HEAD'], source).strip()
        inventory = json.loads((source / 'internal/web/resources.json').read_text())
        def standard_package(mask):
            selected = [p for i, p in enumerate(gate.PROVIDERS) if mask & 1 << i]
            return package(source, '-'.join(selected) or 'none', selected, 'standard')
        if args.collaboration:
            for name, selected, profile in [('none-core', [], 'core'), ('scion', ['scion'], 'standard'), ('scion-core', ['scion'], 'core')]:
                package(source, name, selected, profile)
            summary.update(status='passed', scope='bounded collaboration archives; no installation')
            return
        if args.applications:
            local = ['teamx/auth/local']
            standard = [package(source, 'local', ['gitlab', 'lark'], 'standard', applications=local),
                        package(source, 'product-standard', ['gitlab', 'lark'], 'standard', implicit=True)]
            assert standard[0]['composition']['id'] != standard[1]['composition']['id']
            assert standard[0]['delivery'] == standard[1]['delivery']
        elif args.products:
            # Keep the extra product completely outside the production catalog.
            custom = out / 'custom-source'
            if not custom.exists():
                freeze(custom)
                path = custom / 'build/recipe/platform-delivery.json'
                policy = json.loads(path.read_text())
                assert 'custom' not in policy['product_defaults']
                policy['product_defaults']['custom'] = dict(platforms=['gitlab', 'scion'],
                    resource_variant='selected/v1', supply='standard', service_targets=[])
                gate.save(path, policy)
                run('custom-projection', ['node', 'scripts/generate-delivery-policy.mjs'], custom)
            package(custom, 'product-custom', ['gitlab', 'scion'], 'custom', implicit=True)
            products = [('product-standard', ['gitlab', 'lark'], 'standard', 'selected/v1', True),
                        ('custom-gmail', ['gmail'], 'standard', 'selected/v1', False),
                        ('product-opencsg', ['gitlab', 'lark', 'scion'], 'opencsg', 'selected/v1', True),
                        ('product-core', [], 'core', 'selected/v1', True),
                        ('legacy-core', ['gitlab', 'lark', 'scion'], 'core', 'legacy-full/v1', False)]
            if os.uname().sysname == 'Darwin':
                products.append(('product-full', ['gitlab', 'gmail', 'lark', 'scion'], 'full', 'selected/v1', True))
            else:
                summary['full'] = 'not packaged: existing Linux git_tls_runtime blocker retained'
            with ThreadPoolExecutor(max_workers=args.jobs) as workers:
                rows = list(workers.map(lambda cell: package(source, *cell), products))
            standard = rows[:2]
        else:
            with ThreadPoolExecutor(max_workers=args.jobs) as workers:
                standard = list(workers.map(standard_package, (7, 0, 1, 2, 4, 3, 5, 6)))
            for selected in (list(gate.PROVIDERS), []):
                package(source, ('-'.join(selected) or 'none') + '-core', selected, 'core')
        # A new Git identity in a disposable checkout produces an actual second
        # dev version without editing binary bytes or rewriting Build records.
        next_source = out / 'next-source'
        if not next_source.exists():
            freeze(next_source)
            run('next-version', ['git', '-c', 'user.name=TeamX acceptance', '-c', 'user.email=acceptance@example.invalid',
                                 '-c', 'commit.gpgsign=false', 'commit', '--allow-empty', '-m', 'Isolated P5b.4 upgrade version'], next_source)
        if args.applications:
            next_row = package(next_source, 'local-next', ['gitlab', 'lark'], 'standard', applications=local)
        elif args.products:
            next_row = package(next_source, 'standard-next', ['gitlab', 'lark'], 'standard', implicit=True)
        else:
            next_row = package(next_source, 'none-next', [], 'standard')
        if args.archives_only:
            summary.update(status='passed', scope='archives only; no service installation')
            return
        def install(row):
            name = row['name']
            installed = out / ('installed-' + name)
            upgrade = row['composition'] == next_row['composition']
            if args.products or args.applications:
                other = standard[1] if upgrade else standard[0]
            else:
                other = standard[1] if row['composition']['platforms'] else standard[0]
            runtime_env = dict(env, TEAMX_TEST_SERVICE_ARCHIVE=row['archive'],
                               TEAMX_TEST_SERVICE_OUTPUT=str(installed), TEAMX_TEST_SERVICE_OTHER_ARCHIVE=other['archive'])
            if upgrade:
                runtime_env['TEAMX_TEST_SERVICE_NEXT_ARCHIVE'] = next_row['archive']
            elif not row['composition']['default']:
                runtime_env['TEAMX_TEST_SERVICE_SMOKE_ONLY'] = '1'
            if not args.resume or not (installed / 'report.json').exists():
                assert not installed.exists(), 'inspect incomplete native installation before retrying'
                run(name + '-native-install', ['go', 'test', '-tags', 'integration', './internal/room',
                                               '-run', '^TestServiceNativeLaunchAgentArchive$', '-count=1', '-v', '-timeout=30m'],
                    ROOT, runtime_env, timeout=2100)
            report = json.loads((installed / 'report.json').read_text())
            assert report['composition'] == row['composition'] and report['archive_sha256'] == row['sha256']
            # Use the existing verified browser toolchain, but load only HTTP
            # bytes fetched from the installed archive by the native test.
            if row['composition']['resource_variant'] == 'selected/v1':
                run(name + '-installed-browser', ['node', ROOT / 'internal/web/tests/selected_resources_browser.mjs',
                                              installed / 'served-assets', json.dumps(row['composition']['platforms']),
                                              installed / 'browser'])
            guidance = installed / 'guidance'
            if 'installed_guidance' not in report:
                assert not guidance.exists(), 'inspect incomplete guidance acceptance before retrying'
                guidance.mkdir()
                report['installed_guidance'] = gate.smoke(guidance, Path(report['installed_binary']), env,
                                                          row['composition']['platforms'], guidance=True,
                                                          application_plugins=row['composition'].get('application_plugins'))
                gate.save(installed / 'report.json', report)
            with summary_lock:
                summary['installations'].append(report)
                gate.save(out / 'summary.json', summary)
            # Bounded disk use: stopped test programs/backups are recoverable
            # from retained exact archives; keep reports/assets/screenshots.
            for directory in ('server', 'backup', 'upgrade-backup'):
                if (installed / directory).exists(): shutil.rmtree(installed / directory)
        with ThreadPoolExecutor(max_workers=args.jobs) as workers:
            list(workers.map(install, standard))
        summary['status'] = 'passed'
    except Exception as error:
        summary.update(status='failed', error=repr(error))
        raise
    finally:
        gate.save(out / 'summary.json', summary)
    print(out / 'summary.json', flush=True)


if __name__ == '__main__':
    main()
