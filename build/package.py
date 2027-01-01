#!/usr/bin/env python3
"""P5a.3: exact candidate admission, rejection cases and a default dev archive.

Only isolated CLI checks and the existing archive smoke are run. No personal
configuration, real platform/model calls, signing, installation or deployment.
"""
import argparse
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import tarfile
import time


def sha(path):
    with path.open('rb') as file:
        return hashlib.file_digest(file, 'sha256').hexdigest()


def save(path, value):
    path.write_text(json.dumps(value, ensure_ascii=False, indent=2) + '\n')


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--output', required=True, type=Path)
    parser.add_argument('--offline', action='store_true')
    args = parser.parse_args()
    root = Path(__file__).resolve().parent.parent
    out = args.output.resolve()
    out.mkdir(parents=True, exist_ok=False)
    env = dict(os.environ, GOWORK='off', GOTOOLCHAIN='local',
               **({'GOPROXY': 'off', 'GOSUMDB': 'off'} if args.offline else {}))

    def run(name, argv, cwd=root, reject=None):
        print(name, flush=True)
        started = time.monotonic()
        result = subprocess.run(list(map(str, argv)), cwd=cwd, env=env,
                                capture_output=True, timeout=600)
        value = {'argv': list(map(str, argv)), 'exit': result.returncode,
                 'seconds': round(time.monotonic() - started, 3),
                 'stdout': result.stdout.decode(), 'stderr': result.stderr.decode()}
        save(out / (name + '.json'), value)
        if reject:
            assert result.returncode != 0 and reject in value['stdout'] + value['stderr'], value
        else:
            assert result.returncode == 0, value
        return value['stdout']

    builder = out / 'teamx-build'
    run('builder', ['go', 'build', '-mod=readonly', '-trimpath', '-o', builder, './cmd/teamx-build'], root / 'build')
    package = ['node', root / 'scripts/package.mjs', *(['--offline'] if args.offline else [])]
    # Exercise automatic default construction through the same admission path.
    run('automatic-default-admission', [*package, '--accept-only', '--accept-report', out / 'automatic.json'])
    custom_recipe = out / 'custom.json'
    save(custom_recipe, {'schema_version': 1, 'teamx_version': 'v0.0.0', 'platforms': ['scion']})
    built = json.loads(run('custom-build', [builder, '-recipe', custom_recipe, '-source', root,
                                          '-output-dir', out / 'custom']))
    binary, records = Path(built['BinaryPath']), Path(built['RecordPath'])

    def admission(name, recipe=custom_recipe, executable=binary, record=records, extra=(), reject=None):
        run(name, [*package, '--recipe', recipe, '--binary', executable, '--build-record', record,
                   '--accept-only', *extra], reject=reject)

    admission('custom-admission', extra=['--accept-report', out / 'custom-accepted.json'])
    accepted = json.loads((out / 'custom-accepted.json').read_text())
    assert accepted['programs'] == [{'package': './tools/scion', 'destination': 'bin/teamx-scion'}]
    assert accepted['link']['composition']['resource_variant'] == 'legacy-full/v1'
    admission('wrong-composition', recipe=root / 'build/recipes/default.json', reject='composition/recipe')
    admission('wrong-profile', extra=['--profile', 'core'], reject='target/profile/channel')
    damaged = out / 'damaged-binary'
    shutil.copy2(binary, damaged)
    with damaged.open('ab') as file:
        file.write(b'changed')
    admission('wrong-binary-digest', executable=damaged, reject='build digest mismatch')
    wrong_target = out / 'wrong-target'
    shutil.copy2(binary, wrong_target)
    with wrong_target.open('r+b') as file:
        header = file.read(64)
        if header[:4] == b'\xcf\xfa\xed\xfe':
            offset, width, current = 4, 4, int.from_bytes(header[4:8], 'little')
            value = 0x01000007 if current == 0x0100000c else 0x0100000c
        else:
            assert header[:4] == b'\x7fELF'
            offset, width, current = 18, 2, int.from_bytes(header[18:20], 'little')
            value = 62 if current == 183 else 183
        file.seek(offset)
        file.write(value.to_bytes(width, 'little'))
    admission('wrong-binary-target', executable=wrong_target, reject='Build binary target mismatch')
    for change, error in [('record', 'manifest link/digest'), ('source', 'source identity'),
                          ('metadata', 'target/toolchain/metadata'), ('generated', 'build digest'),
                          ('schema', 'unsupported build record schema')]:
        altered = out / ('changed-' + change)
        shutil.copytree(records, altered)
        if change == 'record':
            with (altered / 'record.json').open('a') as file:
                file.write(' ')
        elif change == 'generated':
            with (altered / 'project/main.go').open('a') as file:
                file.write('// changed\n')
        else:
            link = json.loads((altered / 'manifest-link.json').read_text())
            if change == 'schema':
                link['schema_version'] = 2
            else:
                recipe = json.loads((altered / 'recipe.json').read_text())
                if change == 'source':
                    recipe['source']['commit'] = 'b' * 40
                else:
                    recipe['metadata']['version'] = 'dev-forged'
                    link['metadata'] = recipe['metadata']
                save(altered / 'recipe.json', recipe)
                link['recipe_sha256'] = sha(altered / 'recipe.json')
            save(altered / 'manifest-link.json', link)
        admission('wrong-' + change, record=altered, reject=error)
    run('custom-archive-refused', [*package, '--recipe', custom_recipe, '--binary', binary,
                                 '--build-record', records, '--output-dir', out / 'forbidden'], reject='Custom archives require selected/v1 resources')
    assert not list((out / 'forbidden').glob('*.tar.gz'))

    # Build outside the packager, then prove it accepts those exact bytes.
    selection = json.loads(run('standard-selection', ['node', '--input-type=module', '-e',
        "import {productSelection} from './scripts/package-profiles.mjs'; console.log(JSON.stringify(productSelection('standard')))"]))
    product = out / 'standard.json'
    save(product, {'schema_version': 1, 'teamx_version': 'v0.0.0', 'profile': 'standard', **selection})
    default = json.loads(run('default-build', [builder, '-recipe', product,
                                             '-source', root, '-output-dir', out / 'default']))
    original = Path(default['RecordPath'])
    original_record_sha = sha(original / 'record.json')
    archive_dir = out / 'archive'
    run('default-standard-full-smoke', [*package, '--binary', default['BinaryPath'], '--build-record', original,
                                      '--smoke', 'full', '--output-dir', archive_dir])
    assert sha(original / 'record.json') == original_record_sha
    archive, = archive_dir.glob('*.tar.gz')
    files = {}
    # One streaming read also verifies the binary inside the actual archive.
    with tarfile.open(archive, mode='r|gz') as tree:
        for item in tree:
            name = item.name.split('/', 1)[-1]
            if name in ['manifest.json', 'share/teamx/build/record.json', 'share/teamx/build/recipe.json', 'share/teamx/build/manifest-link.json']:
                files[name] = tree.extractfile(item).read()
            elif name == 'bin/teamx':
                files['binary_sha256'] = hashlib.file_digest(tree.extractfile(item), 'sha256').hexdigest()
    manifest = json.loads(files['manifest.json'])
    report = json.loads(next(archive_dir.glob('*-report.json')).read_text())
    assert manifest['composition'] == json.loads((out / 'automatic.json').read_text())['link']['composition']
    assert manifest['build']['binary_sha256'] == default['BinarySHA256'] == report['compiled_binary_sha256']
    assert files['binary_sha256'] == report['packaged_binary_sha256'] == default['BinarySHA256']
    assert hashlib.sha256(files['share/teamx/build/record.json']).hexdigest() == original_record_sha
    assert report['archive_sha256'] == sha(archive)
    assert report['manifest_sha256'] == hashlib.sha256(files['manifest.json']).hexdigest()
    assert report['status'] == 'passed' and report['smoke_level'] == 'full'
    sdk = json.loads(files['share/teamx/build/record.json'])
    assert len([command for command in sdk['commands'] if command['stage'] == 'compile']) == 1
    assert not any(item['path'].startswith('cmd/teamx/') for item in manifest['source']['build_inputs'])
    assert {program['destination'] for program in manifest['build']['programs']} == {'bin/teamx', 'bin/teamx-gitlab'}
    save(out / 'summary.json', {'status': 'passed', 'archive': str(archive), 'archive_sha256': sha(archive),
                              'manifest_sha256': report['manifest_sha256'], 'metadata': manifest['build']['metadata'],
                              'build': manifest['build'], 'custom_admission': accepted['link'],
                              'scope': 'P5a.3 native default dev archive/full smoke; custom check-only; no signing or install'})


if __name__ == '__main__':
    main()
