#!/usr/bin/env python3
"""Check an installed binary's HTTP/embed/Skill inputs with the offline gate.

The native service independently checks setup_required and lifecycle. This
fixture gives the same installed binary a ready, isolated offline model context
so a login/loading page cannot be mistaken for the main application's HTML.
"""
import argparse
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import urllib.error
import urllib.request

ROOT = Path(__file__).resolve().parent.parent
spec = importlib.util.spec_from_file_location('matrix', ROOT / 'build/matrix.py')
matrix = importlib.util.module_from_spec(spec)
spec.loader.exec_module(matrix)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--release', required=True, type=Path)
    parser.add_argument('--output', required=True, type=Path)
    args = parser.parse_args()
    release, output = args.release.resolve(), args.output.resolve()
    output.mkdir(parents=True, exist_ok=True)
    manifest = json.loads((release / 'manifest.json').read_text())
    record = json.loads((release / 'share/teamx/build/record.json').read_text())
    selected = manifest['composition']['platforms']
    recipe = json.loads((release / 'share/teamx/build/recipe.json').read_text())
    assert recipe['composition'] == manifest['composition']
    assert manifest['composition']['resource_variant'] == 'selected/v1'
    inputs = next(i['files'] for i in record['inputs'] if i['module'] == 'github.com/go-aie/teamx')
    binary = release / 'bin/teamx'
    program = next(p for p in manifest['build']['programs'] if p['destination'] == 'bin/teamx')
    assert matrix.sha(binary) == program['packaged_sha256']
    assert record['binarySHA256'] == program['compiled_sha256'] == manifest['build']['binary_sha256']
    inventory = json.loads((ROOT / 'internal/web/resources.json').read_text())
    expected = {path.removeprefix('internal/web/'): digest for path, digest in inputs.items()
                if path.startswith('internal/web/assets/')}
    # Admin assets are only served in local-account deployments. Verify their
    # embedded bytes separately and require 404 from this personal fixture.
    binary_bytes = binary.read_bytes()
    admin = {'assets/admin.mjs', 'assets/admin.css'}
    for asset in admin:
        data = (ROOT / 'internal/web' / asset).read_bytes()
        assert hashlib.sha256(data).hexdigest() == expected[asset] and data in binary_bytes, asset
    provider = (ROOT / 'builtin/modelrouting/opencsg/provider.mjs').read_bytes()
    assert (provider in binary_bytes) == (recipe.get('model_routing') == 'opencsg-auto')
    env = {k: v for k, v in os.environ.items() if not k.startswith(('TEAMX_', 'DSH_', 'GITLAB_', 'SCION_', 'LARK_', 'FEISHU_'))}
    served, guidance = output / 'served-assets', output / 'guidance'
    assert not served.exists() and not guidance.exists(), 'use fresh resource evidence paths'
    served.mkdir()
    guidance.mkdir()

    def inspect(endpoint):
        for asset in inventory['assets']:
            route = '/' if asset == 'assets/index.html' else '/ui/' + asset.removeprefix('assets/')
            if asset.endswith('.html') and route != '/': continue
            request = urllib.request.Request(endpoint + route, headers={'Authorization': 'Bearer ' + matrix.gate.TOKEN})
            try:
                with urllib.request.urlopen(request, timeout=10) as response:
                    content = response.read()
                assert asset in expected and asset not in admin, asset
                assert hashlib.sha256(content).hexdigest() == expected[asset], asset
                if route == '/': assert b'id="workspace"' in content, 'not the application HTML'
                path = served / asset.removeprefix('assets/')
                path.parent.mkdir(parents=True, exist_ok=True)
                path.write_bytes(content)
            except urllib.error.HTTPError as error:
                assert (asset not in expected or asset in admin) and error.code == 404, (asset, error.code)
        return {'status': 'passed', 'assets': len(expected), 'bytes': 'match installed SDK inputs', 'omitted': '404'}

    result = matrix.gate.smoke(guidance, binary, env, selected, guidance=True, inspect_ui=inspect,
                               model_routing=recipe.get('model_routing'),
                               application_plugins=manifest['composition'].get('application_plugins'))
    matrix.gate.save(output / 'installed-resources.json', result)
    print(json.dumps({'status': 'passed', 'selected': selected}))


if __name__ == '__main__':
    main()
