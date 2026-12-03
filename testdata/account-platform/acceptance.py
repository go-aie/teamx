#!/usr/bin/env python3
"""P6c public author + static fourth-platform selection and native archive gate.

Export the controlled public source verbatim to an independent module. In a
frozen SDK fixture, statically assemble that same declaration with its owned
web files/helper. No runtime installer, accounts, model or service deployment.
"""
import argparse
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import shutil
import subprocess
import tarfile
import time
import urllib.error
import urllib.request

ROOT = Path(__file__).resolve().parents[2]
spec = importlib.util.spec_from_file_location('matrix', ROOT / 'build/matrix.py')
matrix = importlib.util.module_from_spec(spec)
spec.loader.exec_module(matrix)
gate = matrix.gate
PROVIDERS = ['controlled', 'gitlab', 'lark', 'scion']


def upgrade_boundary(source, out, summary, run, env):
    # Expand the existing test through an overlay; keep frozen source intact.
    original = source / 'internal/room/service_delivery_test.go'
    overlay_test = out / 'delivery-overlay_test.go'
    test_source = original.read_text().replace('names := []string{"gitlab", "lark", "scion"}', 'names := []string{"gitlab", "lark", "scion", "controlled"}', 1).replace('for mask := range 8 {', 'for mask := range 16 {', 1)
    test_source += r'''
func TestP6cRealArchiveReplacementBoundary(t *testing.T) {
 archive,other:=os.Getenv("TEAMX_DELIVERY_ARCHIVE"),os.Getenv("TEAMX_DELIVERY_OTHER_ARCHIVE")
 if archive=="" || other=="" {t.Fatal("two real archive inputs required")}
 sum:=func(path string)string {f,err:=os.Open(path);if err!=nil {t.Fatal(err)};defer f.Close();s,err:=serviceHash(f);if err!=nil {t.Fatal(err)};return s}
 root,err:=filepath.EvalSymlinks(t.TempDir());if err!=nil {t.Fatal(err)}
 release,err:=publishServiceArchive(root,archive,sum(archive));if err!=nil {t.Fatal(err)}
 if err=selectServiceRelease(root,release);err!=nil {t.Fatal(err)}
 if _,err=publishServiceArchive(root,archive,sum(archive));err!=nil {t.Fatal("same real composition refused",err)}
 before,err:=serviceInventory(root);if err!=nil {t.Fatal(err)}
 if _,err=publishServiceArchive(root,other,sum(other));err==nil || !strings.Contains(err.Error(),"cross-composition") {t.Fatal("real cross-composition accepted",err)}
 after,err:=serviceInventory(root);if err!=nil || !reflect.DeepEqual(before,after) {t.Fatal("cross-composition rejection mutated installation",err)}
}
'''
    overlay_test.write_text(test_source)
    overlay = out / 'delivery-overlay.json'
    gate.save(overlay, {'Replace': {str(original): str(overlay_test)}})
    fourth = next(a['path'] for a in summary['archives'] if a['composition']['platforms'] == ['controlled'])
    empty = next(a['path'] for a in summary['archives'] if a['composition']['platforms'] == [])
    run('fourth-upgrade-boundary', ['go', 'test', '-overlay', overlay, './internal/room', '-run', '^Test(ServiceDeliveryArchiveMatrixAndUpgradeBoundary|P6cRealArchiveReplacementBoundary)$', '-v', '-count=1', '-timeout', '600s'], source, timeout=900, extra=dict(env, TEAMX_DELIVERY_ARCHIVE=fourth, TEAMX_DELIVERY_OTHER_ARCHIVE=empty))


def verify_native_archive(source, out, archive, profile, run, env, name):
    # The existing managed-service consumer accepts standard only. Check core
    # refusal positively without weakening that production contract.
    original = source / 'internal/room/service_delivery_test.go'
    text = original.read_text()
    needle = 'id, err := verifyServiceRelease(release)'
    assert text.count(needle) == 1
    text = text.replace(needle, needle + r'''
 if os.Getenv("TEAMX_DELIVERY_EXPECT_CORE_REFUSAL")=="1" {
  if err==nil || !strings.Contains(err.Error(),"service requires a standard archive") {t.Fatal("core service installation boundary lost",err)}
  t.Log("native core archive correctly refused by the managed service consumer")
  return
 }
''')
    test = out / 'native-archive-overlay_test.go'
    test.write_text(text)
    overlay = out / 'native-archive-overlay.json'
    gate.save(overlay, {'Replace': {str(original): str(test)}})
    run(name + '-archive-runtime', ['go', 'test', '-overlay', overlay, './internal/room', '-run', '^TestServiceDeliveryRealArchive$', '-v', '-count=1', '-timeout', '180s'], source, extra=dict(env, TEAMX_DELIVERY_ARCHIVE=str(archive), TEAMX_DELIVERY_EXPECT_CORE_REFUSAL='1' if profile == 'core' else '0'))


def legacy_artifacts(source, out, summary, run, env):
    owner = gate.owner_of
    gate.owner_of = lambda p: 'controlled' if p.startswith('github.com/go-aie/teamx/builtin/platforms/controlled') else owner(p)
    builder = out / 'teamx-build'
    inventory = json.loads((source / 'internal/web/resources.json').read_text())
    defaults = json.loads((source / 'build/recipe/platform-delivery.json').read_text())['default_platforms']
    summary['legacy_cases'] = []
    for name, selected in [('legacy-default', None), ('legacy-fourth', ['controlled']), ('legacy-empty', [])]:
        cell = out / name
        cell.mkdir()
        value = {'schema_version': 1, 'teamx_version': 'v0.0.0', 'profile': 'core'}
        if selected is not None:
            value['platforms'] = selected
        recipe = cell / 'input.json'
        gate.save(recipe, value)
        result = json.loads(run(name + '-build', [builder, '-recipe', recipe, '-source', source, '-output-dir', cell / 'candidate']))
        selected = defaults if selected is None else selected
        row = matrix.evidence(Path(result['RecordPath']), Path(result['BinaryPath']), result, selected)
        accepted = json.loads(run(name + '-verify', [builder, '-recipe', recipe, '-source', source, '-verify-binary', result['BinaryPath'], '-build-record', result['RecordPath']]))
        assert row['composition']['resource_variant'] == 'legacy-full/v1'
        data = Path(result['BinaryPath']).read_bytes()
        for provider, names in inventory['platforms'].items():
            for asset in names:
                # Legacy full retains original three resource owners. Later
                # optional resource bytes follow only explicit selection.
                assert ((source / 'internal/web' / asset).read_bytes() in data) == (provider in defaults or provider in selected), asset
        if 'controlled' in selected:
            assert accepted['recipe']['resources']['generator'] == 'teamx.resources/v2'
        else:
            assert not accepted['recipe'].get('resources')
        row['name'] = name
        summary['legacy_cases'].append(row)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--output', required=True, type=Path)
    parser.add_argument('--archives', action='store_true')
    parser.add_argument('--resume', action='store_true', help='reuse a retained frozen source and successful candidates')
    args = parser.parse_args()
    out = args.output.resolve()
    out.mkdir(parents=True, exist_ok=args.resume)
    env = {k: v for k, v in os.environ.items() if not k.startswith(('TEAMX_', 'DSH_', 'GITLAB_', 'SCION_', 'LARK_', 'FEISHU_'))}
    env.update(GOWORK='off', GOTOOLCHAIN='local', GOFLAGS=' ', CGO_ENABLED='0')
    prior_rows={}
    if args.resume and (out / 'summary.json').exists():
        prior_rows={r['name']:r for r in json.loads((out / 'summary.json').read_text()).get('cells',[])}
    summary = {'status': 'incomplete', 'cells': [], 'archives': [], 'limits': ['controlled native endpoint', 'native macOS/Linux development archives only', 'no installation, deployment, real model or platform']}

    def save(name, value):
        path=out / name
        if path.exists():
            path.rename(path.with_name(path.stem + '-attempt-' + str(time.time_ns()) + path.suffix))
        gate.save(path, value)

    def run(name, argv, cwd=ROOT, timeout=600, extra=None):
        result = gate.command(list(map(str, argv)), cwd, extra or env, timeout)
        save(name + '.json', result)
        assert result['exit'] == 0, f'{name}: inspect {out / (name + ".json")}'
        return result['stdout']

    source = out / 'sdk-source'
    if not args.resume:
        run('clone', ['git', 'clone', '--shared', '--no-checkout', ROOT, source])
        run('checkout', ['git', 'checkout', '--detach', 'HEAD'], source)
        tracked = subprocess.check_output(['git', 'ls-files', '-z'], cwd=ROOT).decode().split('\0')
        new = subprocess.check_output(['git', 'ls-files', '--others', '--exclude-standard', '-z'], cwd=ROOT).decode().split('\0')
        files = [p for p in tracked if p] + [p for p in new if p and (Path(p).suffix in ('.go', '.mjs', '.py', '.tmpl', '.json', '.md', '.css') or Path(p).name in ('go.mod', 'go.sum'))]
        for relative in files:
            src, dest = ROOT / relative, source / relative
            if not src.exists():
                dest.unlink(missing_ok=True)
                continue
            assert src.is_file() and not src.is_symlink(), relative
            dest.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy2(src, dest)
        sample = source / 'testdata/account-platform'
        author = out / 'author'
        author.mkdir()
        hashes = {}
        for src in sample.glob('*.go'):
            assert b'github.com/go-aie/teamx/internal/' not in src.read_bytes(), src
            shutil.copy2(src, author / src.name)
            hashes[src.name] = matrix.sha(src)
        (author / 'cmd/teamx').mkdir(parents=True)
        main_src = (sample / 'cmd/teamx/main.go').read_text().replace('github.com/go-aie/teamx/testdata/account-platform', 'example.com/teamx-account-platform')
        (author / 'cmd/teamx/main.go').write_text(main_src)
        (author / 'go.mod').write_text('module example.com/teamx-account-platform\n\ngo 1.27\n\nrequire github.com/go-aie/teamx v0.0.0\n\nreplace github.com/go-aie/teamx => ' + str(source) + '\n')
        save('author-source-sha256.json', hashes)
        run('author-tidy', ['go', 'mod', 'tidy'], author)
        run('author-test', ['go', 'test', './...'], author)
        run('author-build', ['go', 'build', '-mod=readonly', '-o', out / 'author-teamx', './cmd/teamx'], author)
        run('author-check', [out / 'author-teamx', 'extensions', 'check'])
        run('author-dependencies', ['go', 'list', '-deps', '-json', './cmd/teamx'], author)
        # Test-only static assembly: no copy of a shared handler or state machine.
        # Backend source bytes are identical to the independently built author.
        factory = source / 'builtin/platforms/controlled'
        factory.mkdir()
        for name in hashes:
            if not name.endswith('_test.go'):
                shutil.copy2(author / name, factory / name)
        policy_path = source / 'build/recipe/platform-delivery.json'
        policy = json.loads(policy_path.read_text())
        defaults = policy['default_platforms']
        assert defaults == ['gitlab', 'lark', 'scion']
        policy['platforms']['controlled'] = {'dependency': 'controlled-native', 'programs': [{'package': './testdata/account-platform/native', 'destination': 'bin/controlled-helper'}]}
        gate.save(policy_path, policy)
        manifest_path = source / 'internal/web/resources.json'
        inventory = json.loads(manifest_path.read_text())
        owned = ['assets/features/notification-controlled.mjs', 'assets/styles/controlled.css']
        inventory['assets'] = sorted(inventory['assets'] + owned)
        inventory['platforms']['controlled'] = owned
        gate.save(manifest_path, inventory)
        shutil.copy2(sample / 'web/notification-controlled.mjs', source / 'internal/web' / owned[0])
        shutil.copy2(sample / 'web/controlled.css', source / 'internal/web' / owned[1])
        template = source / 'internal/web/platform-contributions.mjs.tmpl'
        text = template.read_text()
        text = '{{if index .Selected "controlled"}}import {controlledMessages} from "./features/notification-controlled.mjs";\n{{end}}' + text
        text = text.replace('const messageContributions = [', 'const messageContributions = [{{if index .Selected "controlled"}}controlledMessages, {{end}}')
        template.write_text(text)
        run('fixture-policy', ['node', 'scripts/generate-delivery-policy.mjs'], source)
        builder = out / 'teamx-build'
        run('builder', ['go', 'build', '-mod=readonly', '-o', builder, './cmd/teamx-build'], source / 'build')
        run('fixture-embed', [builder, '-source', source, '-write-default-web-embed'])
        # Freeze the static assembly before SDK source identity is recorded.
        save('fixture-inputs.json', {p: matrix.sha(source / p) for p in sorted(set(files + ['build/recipe/platform-delivery.json', 'internal/delivery/policy.json', 'internal/web/resources.json', 'internal/web/embed.go', 'internal/web/assets/platform-contributions.mjs', 'internal/web/platform-contributions.mjs.tmpl', 'internal/web/assets/style.css'] + ['builtin/platforms/controlled/' + n for n in hashes if not n.endswith('_test.go')] + ['internal/web/' + n for n in owned])) if (source / p).is_file()})
    else:
        author=out / 'author'
        hashes=json.loads((out / 'author-source-sha256.json').read_text())
        policy=json.loads((source / 'build/recipe/platform-delivery.json').read_text())
        defaults=policy['default_platforms']
        inventory=json.loads((source / 'internal/web/resources.json').read_text())
        builder=out / 'teamx-build'
    # The SDK owns explicit source mappings; external source modules themselves
    # carry no local replacements. Direct author builds above use only a fixture
    # mapping, which is removed before handing the module to Gordis.
    run('author-drop-replace',['go','mod','edit','-dropreplace=github.com/go-aie/teamx'],author)
    # SDK consumes the external package through the existing tools factory slot.
    external_cell = out / 'external-author-sdk'
    external_cell.mkdir(exist_ok=args.resume)
    external_recipe = external_cell / 'input.json'
    gate.save(external_recipe, {'schema_version': 1, 'teamx_version': 'v0.0.0', 'platforms': [], 'resource_variant': 'selected/v1', 'tools': [{'package': 'example.com/teamx-account-platform', 'module': 'example.com/teamx-account-platform', 'version': 'v0.0.0', 'name': 'controlled', 'source_directory': str(author)}]})
    previous=out / 'external-sdk-build.json'
    if args.resume and previous.exists() and json.loads(previous.read_text())['exit']==0:
        external=json.loads(json.loads(previous.read_text())['stdout'])
    else:
        external = json.loads(run('external-sdk-build', [builder, '-recipe', external_recipe, '-source', source, '-output-dir', external_cell / 'candidate']))
    run('external-sdk-verify', [builder, '-recipe', external_recipe, '-source', source, '-verify-binary', external['BinaryPath'], '-build-record', external['RecordPath']])
    packages=list(gate.objects((Path(external['RecordPath']) / 'dependencies.json').read_text()))
    assert not gate.dependencies(packages, []), 'external author imported an unselected native provider'
    assert any(p['ImportPath']=='example.com/teamx-account-platform' for p in packages)
    summary['external_author'] = external
    # Fourth provider in both native graph and web ownership; original graph
    # allowlists remain in force for the previous three implementations.
    original_owner = gate.owner_of
    gate.owner_of = lambda p: 'controlled' if p.startswith('github.com/go-aie/teamx/builtin/platforms/controlled') else original_owner(p)
    gate.CHANNELS['controlled'] = ('updates',)
    cases = [(['gitlab', 'lark', 'scion'], 'default', True)]
    cases += [([p for i, p in enumerate(PROVIDERS) if mask & (1 << i)], 'mask-' + str(mask), False) for mask in range(16)]
    for selected, name, omitted in cases:
        print('checking ' + name + ': ' + ','.join(selected), flush=True)
        cell = out / name
        cell.mkdir(exist_ok=args.resume)
        recipe = cell / 'input.json'
        value = {'schema_version': 1, 'teamx_version': 'v0.0.0', 'resource_variant': 'selected/v1', 'profile': 'core'}
        if not omitted:
            value['platforms'] = selected
        gate.save(recipe, value)
        previous=out / (name + '-build.json')
        if args.resume and previous.exists() and json.loads(previous.read_text())['exit']==0:
            result=json.loads(json.loads(previous.read_text())['stdout'])
        else:
            result = json.loads(run(name + '-build', [builder, '-recipe', recipe, '-source', source, '-output-dir', cell / 'candidate']))
        binary, records = Path(result['BinaryPath']), Path(result['RecordPath'])
        row = matrix.evidence(records, binary, result, selected)
        accepted = json.loads(run(name + '-verify', [builder, '-recipe', recipe, '-source', source, '-verify-binary', binary, '-build-record', records]))
        assert accepted['recipe']['composition']['default'] == (selected == defaults)
        assert ('controlled-native' in json.loads(run(name + '-delivery', ['node', '--input-type=module', '-e', 'import {deliveryPlan} from "./scripts/package-profiles.mjs"; console.log(JSON.stringify(deliveryPlan("core",' + json.dumps(row['composition']) + ')))'], source))['host_dependencies']) == ('controlled' in selected)
        resources = accepted['recipe']['resources']
        derived = Path(resources['directory'])
        expected = set(inventory['assets'])
        data = binary.read_bytes()
        for provider, names in inventory['platforms'].items():
            for asset in names:
                assert ((source / 'internal/web' / asset).read_bytes() in data) == (provider in selected), asset
            if provider not in selected:
                expected.difference_update(names)
        actual = {n.removeprefix('internal/web/') for n in resources['derived_inputs'] if n.startswith('internal/web/assets/')}
        assert actual == expected
        assert all(resources['derived_inputs'][p] == h for p, h in resources['original_inputs'].items() if p.endswith('.go') and p != 'internal/web/embed.go')
        # Real boot HTTP smoke on the four representative selections. It
        # exports resources fetched from the binary, never a source-only page.
        if name in prior_rows and 'smoke' in prior_rows[name]:
            row['smoke']=prior_rows[name]['smoke']
        elif omitted or selected in ([], ['controlled'], PROVIDERS):
            def ui(endpoint):
                served = cell / 'served-assets'
                served.mkdir(exist_ok=args.resume)
                for asset in inventory['assets']:
                    if asset.endswith('.html'):
                        continue
                    request = urllib.request.Request(endpoint + '/ui/' + asset.removeprefix('assets/'), headers={'Authorization': 'Bearer ' + gate.TOKEN})
                    try:
                        with urllib.request.urlopen(request, timeout=15) as response:
                            body, status = response.read(), response.status
                    except urllib.error.HTTPError as error:
                        body, status = error.read(), error.code
                    assert status == (200 if asset in expected else 404), (asset, status)
                    if asset in expected:
                        path = served / asset.removeprefix('assets/')
                        path.parent.mkdir(parents=True, exist_ok=True)
                        path.write_bytes(body)
                shutil.copy2(derived / 'internal/web/assets/index.html', served / 'index.html')
                run(name + '-browser', ['node', ROOT / 'internal/web/tests/selected_resources_browser.mjs', served, json.dumps(selected), cell / 'browser', json.dumps([{'provider':'controlled','label':'Controlled account','allowed':True,'tasks':['connect','tools'],'profile_settings':{'label':'Account profile','template':{'version':1,'executable':'/controlled/controlled','profile':'','brand':'controlled','cli_version':'1'}}}])], ROOT)
                return {'served': len(expected), 'excluded': len(inventory['assets']) - len(expected)}
            if args.resume and (cell / 'home').exists():
                # Never reuse durable state as a fresh-root smoke. Preserve the
                # earlier tree, then run against a new isolated root.
                smoke_cell=cell / ('smoke-' + str(time.time_ns()))
                smoke_cell.mkdir()
            else:
                smoke_cell=cell
            row['smoke'] = gate.smoke(smoke_cell, binary, env, selected, inspect_ui=ui)
        row['name'] = name
        summary['cells'].append(row)
        save('summary.json', summary)
    # Default, same-composition version and omitted legacy manifest behavior are
    # also covered by the original runtime/packaging tests on this fixture.
    run('fixture-delivery-tests', ['go', 'test', './internal/delivery', './internal/room', '-run', '^Test(OptionalKnownPlatform|ResourceVariant|ServiceDelivery|BundleDoctor)', '-count=1', '-timeout', '180s'], source)
    run('fixture-package-tests', ['node', '--test', 'scripts/package-delivery.test.mjs'], source)
    if args.archives:
        for name in ['default', 'mask-1', 'mask-15', 'mask-0']:
            cell = out / name
            target = cell / 'archives'
            profile='standard' if name in ['mask-1','mask-0'] else 'core'
            archive_recipe=cell / 'archive-input.json'
            value=json.loads((cell / 'input.json').read_text());value['profile']=profile
            gate.save(archive_recipe,value)
            if not list(target.glob('*.tar.gz')):
                run(name + '-archive', ['node', source / 'scripts/package.mjs', '--offline', '--smoke', 'quick', '--profile', profile, '--recipe', archive_recipe, '--cache-dir', ROOT / '.packaging/cache', '--output-dir', target], source, timeout=1200)
            archive, = target.glob('*.tar.gz')
            with tarfile.open(archive, 'r:gz') as tar:
                stem = archive.name.removesuffix('.tar.gz')
                manifest = json.load(tar.extractfile(stem + '/manifest.json'))
                members = {m.name for m in tar.getmembers()}
                assert manifest['profile']==profile
                selected = manifest['composition']['platforms']
                assert (stem + '/bin/controlled-helper' in members) == ('controlled' in selected)
                assert manifest['composition'] == next(r['composition'] for r in summary['cells'] if r['name'] == name)
                assert hashlib.sha256(tar.extractfile(stem + '/bin/teamx').read()).hexdigest() == manifest['build']['binary_sha256']
            verify_native_archive(source,out,archive,profile,run,env,name)
            summary['archives'].append({'path': str(archive), 'sha256': matrix.sha(archive), 'profile':profile, 'composition': manifest['composition']})
            save('summary.json', summary)
    if args.archives:
        upgrade_boundary(source, out, summary, run, env)
    if (out / 'legacy-summary.json').exists():
        summary['legacy_cases']=json.loads((out / 'legacy-summary.json').read_text())['legacy_cases']
        for row in summary['legacy_cases']:
            name=row['name'];previous=json.loads((out / (name+'-build.json')).read_text());result=json.loads(previous['stdout'])
            run(name+'-verify',[builder,'-recipe',out / name / 'input.json','-source',source,'-verify-binary',result['BinaryPath'],'-build-record',result['RecordPath']])
    else:
        legacy_artifacts(source, out, summary, run, env)
    summary['status'] = 'passed'
    save('summary.json', summary)
    print(json.dumps({'status': 'passed', 'cells': len(summary['cells']), 'archives': len(summary['archives'])}))


if __name__ == '__main__':
    main()
