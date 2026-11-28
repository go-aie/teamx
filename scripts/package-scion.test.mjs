import { test } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import p from 'node:path';
import { assemblePlatformDependencies } from './package-platform.mjs';
import { downloadDependency } from './package-dependencies.mjs';
import { hash, run, writeJSON } from './package-lib.mjs';

function fixture(t) {
  const root = fs.mkdtempSync(p.join(os.tmpdir(), 'teamx-scn-package-'));
  t.after(() => fs.rmSync(root, { recursive: true, force: true }));
  return root;
}

test('Scion assembly selects each target, preserves upstream materials and refuses changed binaries or licenses', async t => {
  const root = fixture(t), license = 'upstream license';
  for (const target of ['linux-amd64', 'linux-arm64', 'darwin-amd64', 'darwin-arm64']) {
    const data = Buffer.alloc(64), arm = target.endsWith('arm64');
    if (target.startsWith('linux')) {
      data.set([0x7f, 0x45, 0x4c, 0x46, 2, 1]); data.writeUInt16LE(arm ? 183 : 62, 18);
    } else {
      data.writeUInt32LE(0xfeedfacf, 0); data.writeUInt32LE(arm ? 0x0100000c : 0x01000007, 4);
    }
    const source = p.join(root, target), upstream = p.join(source, 'scn-release');
    fs.mkdirSync(upstream, { recursive: true });
    fs.writeFileSync(p.join(upstream, 'scn'), data, { mode: 0o755 });
    fs.writeFileSync(p.join(upstream, 'LICENSE'), license);
    fs.writeFileSync(p.join(upstream, 'README.md'), 'upstream readme');
    const archive = p.join(root, target + '.tar.gz');
    run('tar', ['-czf', archive, '-C', source, 'scn-release']);
    const entry = { archive: p.basename(archive), sha256: hash(fs.readFileSync(archive)), binary_sha256: hash(data) };
    const contract = 'scn.lock.json';
    const lock = { profiles: { standard: { required_dependencies: ['scn'] }, core: { required_dependencies: [] } },
      dependencies: { scn: { contract, license: { sha256: hash(license) } } } };
    const options = { root, target, profile: 'standard', lock };
    const assemble = async (name, entryOverride = {}, licenseOverride = license) => {
      writeJSON(p.join(root, contract), { platforms: { [target.replace('-', '_')]: { ...entry, ...entryOverride } } });
      lock.dependencies.scn.license.sha256 = hash(licenseOverride);
      const bundle = p.join(root, name + '-' + target); fs.mkdirSync(p.join(bundle, 'bin'), { recursive: true });
      await assemblePlatformDependencies({ ...options, bundle, download: selected => {
        assert.deepEqual(selected, { ...entry, ...entryOverride }); return archive;
      } });
      return bundle;
    };
    const bundle = await assemble('valid');
    assert.equal(hash(fs.readFileSync(p.join(bundle, 'bin/scn'))), entry.binary_sha256);
    assert.equal(fs.statSync(p.join(bundle, 'bin/scn')).mode & 0o777, 0o755);
    assert.equal(fs.readFileSync(p.join(bundle, 'runtime/scn/README.md'), 'utf8'), 'upstream readme');
    await assert.rejects(assemble('binary', { binary_sha256: '0'.repeat(64) }), /binary checksum mismatch/);
    await assert.rejects(assemble('license', {}, 'other license'), /license checksum mismatch/);
    await assemblePlatformDependencies({ ...options, profile: 'core', bundle: p.join(root, 'core'), download: () => { throw Error('core fetched scn'); } });
  }
});

test('Scion downloads keep authentication out of argv and errors and retain offline cache integrity', t => {
  const root = fixture(t), cache = p.join(root, 'cache'), bin = p.join(root, 'bin');
  fs.mkdirSync(cache); fs.mkdirSync(bin);
  const record = p.join(root, 'argv.json');
  fs.writeFileSync(p.join(bin, 'curl'), `#!${process.execPath}
import fs from 'node:fs';
const args = process.argv.slice(2);
fs.writeFileSync(${JSON.stringify(record)}, JSON.stringify(args));
const input = fs.readFileSync(0, 'utf8');
if (!input.includes('Authorization: Bearer private_test_token')) process.exit(3);
if (args.includes('--location-trusted')) process.exit(4);
if (args.at(-1).endsWith('/2')) { process.stderr.write(input); process.exit(22); }
fs.writeFileSync(args[args.indexOf('--output') + 1], 'verified archive');
`, { mode: 0o755 });
  // A .mjs interpreter is not required for a Node shebang executable.
  fs.writeFileSync(p.join(bin, 'package.json'), '{"type":"module"}');
  const previous = process.env.PATH;
  process.env.PATH = bin + p.delimiter + previous;
  t.after(() => { process.env.PATH = previous; });
  const entry = { archive: 'scn-0.1.13.tar.gz', sha256: hash('verified archive'), url: 'https://github.com/OpenCSGs/scion/releases/download/v0.1.13/scn-0.1.13.tar.gz',
    github_asset_api: 'https://api.github.com/repos/OpenCSGs/scion/releases/assets/1' };
  const options = { cache, offline: false, scnToken: 'private_test_token' };
  assert.equal(fs.readFileSync(downloadDependency(entry, options), 'utf8'), 'verified archive');
  assert.ok(!fs.readFileSync(record, 'utf8').includes(options.scnToken));
  assert.equal(downloadDependency(entry, { cache, offline: true }), p.join(cache, entry.sha256 + '-' + entry.archive));
  fs.writeFileSync(p.join(cache, entry.sha256 + '-' + entry.archive), 'corrupted');
  assert.throws(() => downloadDependency(entry, options), /Corrupt cache/);
  fs.rmSync(p.join(cache, entry.sha256 + '-' + entry.archive));
  assert.throws(() => downloadDependency(entry, { cache, offline: true }), /Offline cache missing/);
  assert.throws(() => downloadDependency({ ...entry, github_asset_api: entry.github_asset_api.replace('/1', '/2') }, options), e => {
    assert.match(e.message, /Download failed/); assert.ok(!String(e).includes(options.scnToken)); return true;
  });
  assert.deepEqual(fs.readdirSync(cache), []);
  assert.throws(() => downloadDependency({ ...entry, github_asset_api: 'https://other.invalid/releases/assets/1' }, options), /Invalid scn release API URL/);
});
