import { test } from 'node:test';
import assert from 'node:assert/strict';
import * as fs from 'node:fs';
import * as os from 'node:os';
import * as p from 'node:path';
import { fileURLToPath } from 'node:url';
import { spawnSync } from 'node:child_process';
import { hash, json, run, writeJSON } from './package-lib.mjs';
import { assertNative, inspectSnapshot, snapshotPlan, verifySnapshot } from './package-ci.mjs';
import { dependencyCacheIdentity } from './package-dependencies.mjs';
import { profileDependencies, releaseProfiles, productComposition, productSelection, readDeliveryPolicy, serviceTarget, packageName, checkManifestProfile } from './package-profiles.mjs';

const root = p.resolve(p.dirname(fileURLToPath(import.meta.url)), '..');
const commit = 'a'.repeat(40);
const target = `${process.platform}-${process.arch === 'x64' ? 'amd64' : process.arch}`;
const verifierFiles = {
  smoke_sha256: 'scripts/package-smoke.mjs', srt_check_sha256: 'scripts/package-srt.mjs',
  native_check_sha256: 'scripts/check-dsh-native.mjs',
  fixture_sha256: 'scripts/fixtures/acp.mjs'
};

function fixture(t, profile = 'core') {
  const temp = fs.mkdtempSync(p.join(os.tmpdir(), 'teamx-ci-test-'));
  t.after(() => fs.rmSync(temp, { recursive: true, force: true }));
  const directory = p.join(temp, 'artifact'), source = p.join(temp, 'source');
  fs.mkdirSync(directory);
  for (const file of ['build/recipe/platform-delivery.json', 'packaging/glab-launcher', 'packaging/git-launcher', 'scripts/package-dependencies.mjs', 'scripts/package-cache.mjs', 'scripts/package-delivery.mjs', 'scripts/package-lib.mjs', 'scripts/package-platform.mjs', 'scripts/package-profiles.mjs', 'scripts/package-srt.mjs', 'packaging/dependencies.lock.json', 'packaging/dsh/package-lock.json',
    'packaging/dsh/package.json', 'tools/gitlab/glab.lock.json', 'tools/scion/scn.lock.json', 'packaging/srt/package.json',
    'packaging/srt/package-lock.json', 'packaging/srt/runtime.lock.json', ...Object.values(verifierFiles)]) {
    fs.mkdirSync(p.dirname(p.join(source, file)), { recursive: true });
    fs.copyFileSync(p.join(root, file), p.join(source, file));
  }
  const name = `teamx-dev-${commit.slice(0, 12)}-${target}-${profile}`;
  const bundle = p.join(temp, name);
  fs.mkdirSync(bundle);
  const manifest = {
    version: `dev-${commit.slice(0, 12)}`, channel: 'dev', target, profile,
    dependencies: Object.fromEntries(profileDependencies(profile).map(name => [name, {}])),
    source: { commit, dirty: false, build_inputs: [], packaging_inputs: [
      { path: 'packaging/dsh/package.json', sha256: hash(fs.readFileSync(p.join(source, 'packaging/dsh/package.json'))) }
    ] },
    dependency_lock_sha256: hash(fs.readFileSync(p.join(source, 'packaging/dependencies.lock.json')))
  };
  const reportPath = p.join(directory, name + '-report.json');
  function archive() {
    writeJSON(p.join(bundle, 'manifest.json'), manifest);
    run('tar', ['-czf', p.join(directory, name + '.tar.gz'), '-C', temp, name]);
    const digest = hash(fs.readFileSync(p.join(directory, name + '.tar.gz')));
    fs.writeFileSync(p.join(directory, name + '.tar.gz.sha256'), `${digest}  ${name}.tar.gz\n`);
    writeJSON(reportPath, { status: 'passed', target, profile, archive_sha256: digest,
      ...Object.fromEntries(Object.entries(verifierFiles).map(([key, file]) => [key, hash(fs.readFileSync(p.join(source, file)))])) });
  }
  archive();
  return { directory, source, manifest, archive, reportPath,
    inspect: (expectedTarget = target, expectedProfile = profile, expectedCommit = commit) => inspectSnapshot(directory, expectedTarget, expectedProfile, expectedCommit, source) };
}

test('historical standard without a composition requires its platform CLIs, rejects bundled Git, and release scope cannot silently shrink', t => {
  const f = fixture(t, 'standard');
  assert.equal(f.inspect().manifest.profile, 'standard');
  for (const dependency of ['glab', 'lark-cli', 'scn']) {
    delete f.manifest.dependencies[dependency]; f.archive();
    assert.throws(f.inspect, /dependencies differ/);
    f.manifest.dependencies[dependency] = {};
  }
  f.manifest.dependencies.git = {}; f.archive();
  assert.throws(f.inspect, /dependencies differ/);
  const lock = json(p.join(f.source, 'packaging/dependencies.lock.json'));
  assert.deepEqual(releaseProfiles(lock), ['core', 'standard']);
  assert.ok(snapshotPlan(f.source).matrix.include.every(row => row.profile === 'standard'));
  lock.release.profiles = ['core'];
  assert.throws(() => releaseProfiles(lock), /Incomplete/);
});

test('quick application reports cannot replace full snapshot smoke evidence',t=>{
  const f=fixture(t),report=json(f.reportPath);report.smoke_level='quick';writeJSON(f.reportPath,report);
  assert.throws(()=>f.inspect(),/Build smoke report/);
});

test('snapshot accepts only its own optional build timing sidecar', t => {
  const f = fixture(t), expected = f.inspect();
  const timing = fs.readdirSync(f.directory).find(name => name.endsWith('.tar.gz')).replace(/\.tar\.gz$/, '-timing.json');
  writeJSON(p.join(f.directory, timing), { total_ms: 1, stages: [] });
  assert.deepEqual(f.inspect(), expected);
  fs.renameSync(p.join(f.directory, timing), p.join(f.directory, 'unrelated-timing.json'));
  assert.throws(f.inspect, /missing or unexpected files/);
});

test('inventory ignores historical acceptance and enforces actual full Git runtime limits', () => {
  for (const profile of ['core', 'standard', 'opencsg', 'full']) {
    const result = spawnSync(process.execPath, [p.join(root, 'scripts/check-packaging.mjs'),
      '--target', 'linux-amd64', '--profile', profile], { encoding: 'utf8' });
    assert.equal(result.status, profile === 'full' ? 1 : 0, result.stderr);
    assert.equal(result.stderr.includes('git_tls_runtime'), profile === 'full');
    assert.equal(result.stderr.includes('native_runtime_acceptance'), false);
  }
  const oldFlag = spawnSync(process.execPath, [p.join(root, 'scripts/check-packaging.mjs'), '--require-ready'], { encoding: 'utf8' });
  assert.equal(oldFlag.status, 1);
  assert.match(oldFlag.stderr, /Unknown argument/);
});

test('snapshot matrix includes every locked target and does not hide full blockers', (t) => {
  const f = fixture(t);
  const lock = json(p.join(f.source, 'packaging/dependencies.lock.json'));
  for (const profile of ['core', 'standard', 'opencsg', 'full']) {
    const plan = snapshotPlan(f.source, profile);
    assert.deepEqual(plan.matrix.include.map(row => row.target).sort(), Object.keys(lock.targets).sort());
    for (const row of plan.matrix.include) {
      assert.equal(row.runner, lock.targets[row.target].runner);
      assert.equal(row.profile, profile);
    }
    assert.equal(plan.node_version, lock.build_tools.node);
    assert.equal(plan.go_version, lock.build_tools.go.version);
  }
  assert.throws(() => snapshotPlan(f.source, 'release'), /Unknown snapshot profile/);
  lock.targets['linux-amd64'].delivery = 'excluded';
  writeJSON(p.join(f.source, 'packaging/dependencies.lock.json'), lock);
  assert.throws(() => snapshotPlan(f.source), /Required snapshot target missing/);
});

test('snapshot cache fingerprint follows the supplied dependencies', (t) => {
  const f = fixture(t);
  for (const file of ['packaging/dsh/package-lock.json', 'packaging/srt/package-lock.json', 'packaging/srt/runtime.lock.json']) {
    const before = snapshotPlan(f.source).dependency_key;
    fs.appendFileSync(p.join(f.source, file), '\n');
    assert.notEqual(snapshotPlan(f.source).dependency_key, before);
  }
  const identity = profile => dependencyCacheIdentity({ root: f.source, lock: json(p.join(f.source, 'packaging/dependencies.lock.json')),
    target: 'linux-amd64', profile, composition: productComposition('standard') });
  assert.deepEqual(identity('standard').dependencies, identity('opencsg').dependencies);
  assert.notDeepEqual(identity('standard'), identity('opencsg'));
  const standard = snapshotPlan(f.source).dependency_key;
  const opencsg = snapshotPlan(f.source, 'opencsg').dependency_key;
  fs.appendFileSync(p.join(f.source, 'tools/scion/scn.lock.json'), '\n');
  assert.equal(snapshotPlan(f.source).dependency_key, standard);
  assert.notEqual(snapshotPlan(f.source, 'opencsg').dependency_key, opencsg);
});

test('transport inspection binds source, capability, archive and smoke without claiming release readiness', (t) => {
  const f = fixture(t), receipt = f.inspect();
  assert.equal(Object.hasOwn(receipt, 'release_ready'), false);
  assert.equal(receipt.manifest.source.commit, commit);
  assert.equal(receipt.kind, 'development_snapshot');
  assert.throws(() => f.inspect('linux-invalid'), /report does not match/);
  assert.throws(() => f.inspect(target, 'full'), /report does not match/);
  assert.throws(() => f.inspect(target, 'core', 'b'.repeat(40)), /source\/target\/profile\/channel mismatch/);
});

test('transport inspection rejects corrupt archive, missing report and extra assets', (t) => {
  const f = fixture(t);
  fs.writeFileSync(p.join(f.directory, 'unexpected.env'), 'private');
  assert.throws(() => f.inspect(), /unexpected files/);
  fs.unlinkSync(p.join(f.directory, 'unexpected.env'));
  fs.unlinkSync(f.reportPath);
  assert.throws(() => f.inspect(), /missing or unexpected/);
  f.archive();
  const archive = fs.readdirSync(f.directory).find(name => name.endsWith('.tar.gz'));
  fs.appendFileSync(p.join(f.directory, archive), 'corruption');
  assert.throws(() => f.inspect(), /checksum mismatch/);
});

test('a passing report for other bytes or another verifier is rejected', (t) => {
  const f = fixture(t), report = json(f.reportPath);
  writeJSON(f.reportPath, { ...report, archive_sha256: '0'.repeat(64) });
  assert.throws(() => f.inspect(), /report does not match/);
  writeJSON(f.reportPath, { ...report, fixture_sha256: '0'.repeat(64) });
  assert.throws(() => f.inspect(), /verifier differs/);
});

test('transport inspection rejects changed source/lock and release channel', (t) => {
  const f = fixture(t);
  fs.appendFileSync(p.join(f.source, 'packaging/dsh/package.json'), '\n');
  assert.throws(() => f.inspect(), /source input differs/);
  fs.copyFileSync(p.join(root, 'packaging/dsh/package.json'), p.join(f.source, 'packaging/dsh/package.json'));
  f.manifest.dependency_lock_sha256 = '0'.repeat(64);
  f.archive();
  assert.throws(() => f.inspect(), /dependency lock differs/);
  f.manifest.channel = 'release';
  f.archive();
  assert.throws(() => f.inspect(), /channel mismatch/);
});

test('native runner check accepts this host and rejects a different architecture', () => {
  assertNative(target);
  assert.throws(() => assertNative(`${process.platform}-${process.arch === 'arm64' ? 'amd64' : 'arm64'}`), /Native runner required/);
});

test('download verification rejects an altered receipt and never reuses a success report', (t) => {
  const f = fixture(t), receipt = f.inspect();
  const output = p.join(f.directory, '..', 'download-report.json');
  writeJSON(p.join(f.directory, 'snapshot.json'), { ...receipt, archive_sha256: '0'.repeat(64) });
  assert.throws(() => verifySnapshot(f.directory, target, 'core', commit, output), /receipt differs/);
  assert.equal(fs.existsSync(output), false);
  writeJSON(output, { status: 'passed' });
  assert.throws(() => verifySnapshot(f.directory, target, 'core', commit, output), /report already exists/);
});

test('snapshot CLI rechecks the receipt after isolated smoke before writing success', t => {
  const f = fixture(t);
  for (const file of ['package-ci.mjs', 'package-build.mjs'])
    fs.copyFileSync(p.join(root, 'scripts', file), p.join(f.source, 'scripts', file));
  fs.writeFileSync(p.join(f.source, verifierFiles.smoke_sha256), `
    import fs from 'node:fs';
    import p from 'node:path';
    const [, , archive, , output] = process.argv;
    fs.copyFileSync(archive.slice(0, -7) + '-report.json', output);
    if (process.env.CHANGE_RECEIPT === '1')
      fs.appendFileSync(p.join(p.dirname(archive), 'snapshot.json'), ' ');
  `);
  f.archive();
  const receipt = f.inspect(), output = p.join(f.source, 'download.json');
  writeJSON(p.join(f.directory, 'snapshot.json'), receipt);
  const verify = change => spawnSync(process.execPath, [p.join(f.source, 'scripts/package-ci.mjs'),
    'verify', f.directory, target, 'core', commit, output],
    { encoding: 'utf8', env: { ...process.env, CHANGE_RECEIPT: change } });
  const changed = verify('1');
  assert.notEqual(changed.status, 0);
  assert.match(changed.stderr, /changed during smoke: snapshot.json/);
  assert.equal(fs.existsSync(output), false);
  const clean = verify('0');
  assert.equal(clean.status, 0, clean.stderr);
  assert.deepEqual(json(output), { ...receipt, status: 'passed', download_smoke: json(f.reportPath) });
});

test('snapshot product uses its own defaults, supply and service targets without joining releases', t => {
  const f = fixture(t);
  const lock = json(p.join(f.source, 'packaging/dependencies.lock.json'));
  const path = p.join(f.source, 'build/recipe/platform-delivery.json'), raw = json(path);
  const selection = { platforms: ['gitlab', 'scion'], resource_variant: 'selected/v1' };
  raw.product_defaults.custom = { ...selection, supply: 'standard', service_targets: [] };
  writeJSON(path, raw);
  const policy = readDeliveryPolicy(f.source), c = productComposition('custom', policy);
  assert.deepEqual(productSelection('custom', policy), selection);
  assert.equal(packageName('v1', target, 'custom', c, policy), 'teamx-v1-' + target + '-custom');
  assert.equal(serviceTarget('custom', 'linux-amd64', policy), false);
  assert.ok(!releaseProfiles(lock, policy).includes('custom'));
  const identity = () => dependencyCacheIdentity({ root: f.source, lock, target: 'linux-amd64', profile: 'custom', composition: c });
  assert.deepEqual(identity().dependencies, ['dsh', 'glab', 'node', 'scn']);
  assert.equal(identity().srt, false);
  assert.ok(snapshotPlan(f.source, 'custom').matrix.include.every(row => row.profile === 'custom'));
  assert.throws(() => snapshotPlan(f.source, 'custom', {...c, id: 'wrong'}), /identity/);
  raw.product_defaults.custom.service_targets.push('linux-amd64');
  raw.product_defaults.custom.supply = 'core';
  writeJSON(path, raw);
  assert.equal(identity().srt, true);
  assert.deepEqual(identity().dependencies, ['dsh', 'node']);
  assert.throws(() => checkManifestProfile({profile:'custom', dependencies:{node:{},dsh:{}}}, lock, readDeliveryPolicy(f.source)), /composition/);

  // A snapshot can also bind an existing product name to a different supply.
  raw.product_defaults.core.supply = 'standard';
  writeJSON(path, raw);
  assert.throws(f.inspect, /dependencies differ/);
  f.manifest.dependencies = Object.fromEntries(lock.profiles.standard.required_dependencies.map(name => [name, {}]));
  f.archive();
  assert.equal(f.inspect().manifest.profile, 'core');
});
