import { composition as makeComposition } from './fixtures/composition.mjs';
import { test } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import p from 'node:path';
import { fileURLToPath } from 'node:url';
import { deliveryPlan, checkManifestProfile, readProfileLock, packageName, extensionNames, productSelection, productComposition, isProductDefault, readDeliveryPolicy, validateDeliveryPolicy } from './package-profiles.mjs';
import { checkAcceptedDelivery, checkDependencySupply, deliveryAssets, dependencyRecords } from './package-delivery.mjs';
import { assemblePlatformDependencies, checkBinaries } from './package-platform.mjs';
import { dependencyCacheIdentity } from './package-dependencies.mjs';
import { preparedDependencies } from './package-cache.mjs';
import { snapshotPlan } from './package-ci.mjs';
import { hash, json, run, writeJSON } from './package-lib.mjs';

const root = fileURLToPath(new URL('../', import.meta.url));
const lock = readProfileLock();
const names = ['gitlab', 'lark', 'scion', 'gmail'];
const cli = { gitlab: 'glab', lark: 'lark-cli', scion: 'scn' };
const combinations = Array.from({ length: 16 }, (_, mask) => makeComposition(names.filter((_, i) => mask & (1 << i))));

test('archive and lock names distinguish all custom compositions and preserve default channel names', () => {
  const outputs = combinations.map(c => packageName('v1.2.3', 'darwin-arm64', 'standard', c));
  assert.equal(new Set(outputs).size, 16);
  assert.ok(!outputs.includes(packageName('v1.2.3', 'darwin-arm64', 'standard')));
  for (const [index, c] of combinations.entries()) {
    assert.ok(outputs[index].endsWith('-' + c.id));
    assert.throws(() => packageName('v1.2.3', 'darwin-arm64', 'standard', {...c, id: 'wrong'}), /identity/);
  }
});
const temp = t => {
  const path = fs.mkdtempSync(p.join(os.tmpdir(), 'teamx-delivery-'));
  t.after(() => fs.rmSync(path, { recursive: true, force: true }));
  return path;
};
function elf() {
  const data = Buffer.alloc(64);
  data.set([0x7f, 0x45, 0x4c, 0x46, 2, 1]); data.writeUInt16LE(62, 18);
  return data;
}
function write(directory, path, data = 'fixture') {
  fs.mkdirSync(p.dirname(p.join(directory, path)), { recursive: true });
  fs.writeFileSync(p.join(directory, path), data, { mode: 0o755 });
}
function supply(directory, plan) {
  for (const name of plan.bundled_dependencies) {
    const runtime = name === 'lark-cli' ? 'lark' : name;
    write(directory, `runtime/${runtime}/payload`);
    if (name === 'glab') write(directory, 'bin/glab');
    if (name === 'lark-cli') write(directory, 'bin/lark-cli');
    if (name === 'scn') write(directory, 'bin/scn');
    if (name === 'dsh') write(directory, 'THIRD_PARTY_NOTICES/dsh-dependencies.json');
    if (name === 'git') {
      write(directory, 'bin/git'); write(directory, 'THIRD_PARTY_NOTICES/git-source/source');
      write(directory, 'THIRD_PARTY_NOTICES/git-materials.json');
    }
  }
}

test('sixteen platform sets preserve CLI supply and full Git with optional REST Gmail', () => {
  const assets = json(p.join(root, 'packaging/bundle-files.json'));
  for (const composition of combinations) for (const profile of ['core', 'standard', 'opencsg', 'full']) {
    const plan = deliveryPlan(profile, composition);
    const selected = composition.platforms.map(name => cli[name]).filter(Boolean);
    const expected = lock.profiles[profile].required_dependencies.filter(name =>
      !Object.values(cli).includes(name) || selected.includes(name));
    assert.deepEqual(plan.bundled_dependencies, expected);
    assert.deepEqual(plan.host_dependencies, profile === 'core' ? selected : []);
    assert.deepEqual(plan.programs.map(program => program.destination), composition.platforms
      .filter(name => ['gitlab', 'scion'].includes(name)).map(name => `bin/teamx-${name}`));
    const projected = deliveryAssets(assets, plan);
    assert.deepEqual(projected.filter(a => a.dependency).map(a => a.dependency),
      assets.files.filter(a => a.dependency && expected.includes(a.dependency)).map(a => a.dependency));
    assert.equal(projected.some(a => a.source === '.teamx/teams/scion-parallel-development/team.json'), composition.platforms.includes('scion'));
    if (!composition.platforms.includes('scion')) {
      assert.ok(projected.every(a => !/scion|scn/i.test(a.destination)));
    }
    const manifest = { profile, composition, delivery: plan, dependencies: Object.fromEntries(expected.map(name => [name, {}])) };
    checkManifestProfile(manifest);
    for (const name of expected) {
      const changed = structuredClone(manifest); delete changed.dependencies[name];
      assert.throws(() => checkManifestProfile(changed), /dependencies differ/);
    }
    const changed = structuredClone(manifest); changed.dependencies.unselected = {};
    assert.throws(() => checkManifestProfile(changed), /dependencies differ/);
    const wrong = structuredClone(manifest); wrong.delivery.schema_version = 2;
    assert.throws(() => checkManifestProfile(wrong), /projection mismatch/);
    const accepted = { link: { profile, composition }, programs: plan.programs };
    assert.deepEqual(checkAcceptedDelivery(accepted), plan);
    assert.throws(() => checkAcceptedDelivery({ ...accepted, programs: [...plan.programs, { destination: 'bin/extra' }] }), /helper plan/);
  }
  assert.deepEqual(deliveryPlan('standard').bundled_dependencies, lock.profiles.standard.required_dependencies);
  for (const composition of [{ schema_version: 2, platforms: [] }, { schema_version: 1, platforms: ['scion', 'scion'] },
    { schema_version: 1, platforms: ['unknown'] }]) assert.throws(() => deliveryPlan('standard', composition));
});

test('real CLI assembly keeps upstream documentation/licenses and fetches only selected artifacts for sixteen sets', async t => {
  const directory = temp(t);
  const testLock = structuredClone(lock);
  const artifacts = {};
  for (const name of ['glab', 'lark-cli', 'scn']) {
    const source = p.join(directory, 'source-' + name);
    const prefix = name === 'scn' ? 'release/' : '';
    const binary = name === 'glab' ? 'bin/glab' : name === 'scn' ? 'scn' : 'lark-cli';
    write(source, prefix + binary, elf());
    write(source, prefix + 'README.md', name + ' docs'); write(source, prefix + 'LICENSE', name + ' license');
    const archive = p.join(directory, name + '.tar.gz');
    run('tar', ['-czf', archive, '-C', source, name === 'scn' ? 'release' : '.']);
    artifacts[name] = { archive, sha256: hash(fs.readFileSync(archive)), binary_sha256: hash(elf()) };
  }
  testLock.dependencies['lark-cli'].platforms['linux-amd64'] = artifacts['lark-cli'];
  testLock.dependencies.scn.license.sha256 = hash('scn license');
  fs.mkdirSync(p.dirname(p.join(directory, testLock.dependencies.scn.contract)), { recursive: true });
  writeJSON(p.join(directory, testLock.dependencies.scn.contract), { platforms: { linux_amd64: artifacts.scn } });
  write(directory, 'packaging/glab-launcher', 'fixture launcher');
  const glabLock = { platforms: { linux_amd64: artifacts.glab } };
  fs.mkdirSync(p.dirname(p.join(directory, testLock.dependencies.glab.contract)), { recursive: true });
  writeJSON(p.join(directory, testLock.dependencies.glab.contract), glabLock);
  for (const composition of combinations) for (const profile of ['core', 'standard']) {
    const plan = deliveryPlan(profile, composition, testLock);
    const bundle = p.join(directory, `${profile}-${composition.platforms.join('-') || 'none'}`);
    fs.mkdirSync(p.join(bundle, 'bin'), { recursive: true });
    const fetched = [];
    await assemblePlatformDependencies({ root: directory, bundle, target: 'linux-amd64', profile, composition,
      lock: testLock, glabLock, download: entry => { fetched.push(entry.archive); return entry.archive; } });
    const selected = plan.bundled_dependencies.filter(name => Object.values(cli).includes(name));
    assert.deepEqual(fetched.sort(), selected.map(name => artifacts[name].archive).sort());
    for (const name of selected) {
      const runtime = name === 'lark-cli' ? 'lark' : name;
      assert.equal(fs.readFileSync(p.join(bundle, `runtime/${runtime}/README.md`), 'utf8'), name + ' docs');
      assert.equal(fs.readFileSync(p.join(bundle, `runtime/${runtime}/LICENSE`), 'utf8'), name + ' license');
    }
    // Complete the fixed base and helpers for the actual target checker.
    write(bundle, 'runtime/node/bin/node', elf()); write(bundle, 'runtime/dsh/main');
    write(bundle, 'THIRD_PARTY_NOTICES/dsh-dependencies.json'); write(bundle, 'bin/teamx', elf());
    for (const program of plan.programs) write(bundle, program.destination, elf());
    checkBinaries(bundle, 'linux-amd64', profile, composition);
    checkDependencySupply(bundle, plan);
    const records = dependencyRecords({ root: directory, bundle, target: 'linux-amd64', plan, lock: testLock });
    assert.deepEqual(Object.keys(records), plan.bundled_dependencies);
    assert.ok(Object.values(records).every(entry => /^[a-f0-9]{64}$/.test(entry.runtime_sha256)));
    const before = records.node.runtime_sha256;
    write(bundle, 'runtime/node/changed', 'changed input');
    assert.notEqual(dependencyRecords({ root: directory, bundle, target: 'linux-amd64', plan, lock: testLock }).node.runtime_sha256, before);
    fs.rmSync(p.join(bundle, 'runtime/node'), { recursive: true });
    assert.throws(() => checkDependencySupply(bundle, plan), /supply mismatch/);
  }
});

test('prepared cache shares identical REST Gmail supply without mixing CLI closures or SRT', async t => {
  const directory = temp(t), cache = p.join(directory, 'cache');
  const identity = (profile, composition, target = 'darwin-arm64') => dependencyCacheIdentity({ root, lock, target, profile, composition, libc: null });
  const keys = combinations.map(composition => hash(JSON.stringify(identity('standard', composition))));
  assert.equal(new Set(keys).size, 8);
  assert.equal(new Set(combinations.map(composition => hash(JSON.stringify(identity('core', composition))))).size, 1);
  assert.deepEqual(identity('core', combinations[7]), identity('standard', combinations[0]));
  assert.notDeepEqual(identity('core', combinations[0], 'linux-amd64'), identity('standard', combinations[0], 'linux-amd64'));
  assert.notEqual(snapshotPlan(root, 'standard', combinations[0]).dependency_key, snapshotPlan(root, 'standard', combinations[7]).dependency_key);
  assert.ok(!identity('core', combinations[0]).inputs.some(input => /glab.lock|scn.lock/.test(input.path)));
  assert.ok(identity('standard', combinations[7]).inputs.some(input => /scn.lock/.test(input.path)));
  let builds = 0;
  const prepare = async (composition, label) => {
    const plan = deliveryPlan('standard', composition);
    return preparedDependencies({ cache, identity: identity('standard', composition), destination: p.join(directory, label),
      build: dest => { builds++; supply(dest, plan); return { fixture: true }; },
      validate: dest => checkDependencySupply(dest, plan) });
  };
  await prepare(combinations[0], 'empty'); await prepare(combinations[4], 'scion');
  await prepare(combinations[4], 'scion-reuse'); assert.equal(builds, 2);
  const emptyKey = hash(JSON.stringify(identity('standard', combinations[0])));
  const scionKey = hash(JSON.stringify(identity('standard', combinations[4])));
  fs.rmSync(p.join(cache, 'prepared-dependencies', scionKey), { recursive: true });
  fs.cpSync(p.join(cache, 'prepared-dependencies', emptyKey), p.join(cache, 'prepared-dependencies', scionKey), { recursive: true });
  await assert.rejects(prepare(combinations[4], 'cross-cache'), /cache mismatch/);
  assert.equal(builds, 2);
  // A different application selection can have identical CLI contents.
  const original = productComposition('standard'), policy = readDeliveryPolicy();
  policy.product_defaults.standard.application_plugins = ['teamx/auth/local'];
  const local = productComposition('standard', policy);
  const entry = c => p.join(cache, 'prepared-dependencies', hash(JSON.stringify(identity('standard', c))));
  await prepare(original, 'original');
  fs.cpSync(entry(original), entry(local), { recursive: true });
  await assert.rejects(prepare(local, 'application-cross-cache'), /cache mismatch/);
  assert.equal(builds, 3);
  const wrong = p.join(directory, 'wrong-supply'); supply(wrong, deliveryPlan('standard', combinations[7]));
  assert.throws(() => checkDependencySupply(wrong, deliveryPlan('standard', combinations[0])), /supply mismatch/);
  // Actual input changes, including assembly code, invalidate both local and CI keys.
  const source = p.join(directory, 'source');
  for (const { path } of identity('standard', combinations[7], 'linux-amd64').inputs) {
    fs.mkdirSync(p.dirname(p.join(source, path)), { recursive: true }); fs.copyFileSync(p.join(root, path), p.join(source, path));
  }
  const baseline = snapshotPlan(source).dependency_key;
  fs.appendFileSync(p.join(source, 'scripts/package-delivery.mjs'), '\n');
  assert.notEqual(snapshotPlan(source).dependency_key, baseline);
});

test('Gmail declares no host CLI or bundled platform program', () => {
  const c=makeComposition(['gmail']);
  for (const profile of ['core','standard','opencsg','full']) {
    const plan=deliveryPlan(profile,c);
    assert.deepEqual(plan.host_dependencies,[]);
    assert.deepEqual(plan.programs,[]);
    assert.equal(plan.bundled_dependencies.some(name=>['glab','lark-cli','scn',''].includes(name)),false);
  }
});

test('implicit products keep old defaults separate and names bind the whole composition', () => {
  const legacy = makeComposition();
  const auto = 'github.com/go-aie/teamx/builtin/modelrouting/opencsg';
  for (const [profile, platforms, routing] of [
    ['core', [], false], ['standard', ['gitlab', 'lark'], false],
    ['opencsg', legacy.platforms, true], ['full', names, true]
  ]) {
    const product = productComposition(profile);
    const selection = productSelection(profile);
    assert.deepEqual(product, makeComposition(platforms, routing ? [auto] : [], 'selected/v1'));
    assert.equal(product.default, false);
    assert.equal(isProductDefault(profile, product), true);
    assert.equal(packageName('v1.2.3', 'darwin-arm64', profile, product), `teamx-v1.2.3-darwin-arm64-${profile}`);
    assert.ok(packageName('v1.2.3', 'darwin-arm64', profile, legacy).endsWith('-' + legacy.id));
    assert.deepEqual(deliveryPlan(profile).platforms, legacy.platforms);
    const plan = deliveryPlan(profile, product);
    assert.deepEqual(plan.host_dependencies, []);
    assert.deepEqual(plan.bundled_dependencies, ['node','dsh',...platforms.map(name => cli[name]).filter(Boolean), ...(profile === 'full' ? ['git'] : [])]);
    const recipe = { ...selection, composition: product };
    assert.deepEqual(extensionNames(recipe), [...platforms, ...(routing ? ['opencsg-auto'] : [])].sort());
    const changed = makeComposition(platforms, routing ? [] : [auto], 'selected/v1');
    assert.ok(packageName('v1.2.3', 'darwin-arm64', profile, changed).endsWith('-' + changed.id));
    assert.throws(() => extensionNames({ ...recipe, composition: changed }), /model routing/);
    const oldPolicy = readDeliveryPolicy(); oldPolicy.schema_version = 2; delete oldPolicy.product_defaults;
    assert.deepEqual(productComposition(profile, validateDeliveryPolicy(oldPolicy)), legacy);
  }
  const unknown = makeComposition([], ['github.com/go-aie/teamx/builtin/modelrouting/unknown'], 'selected/v1');
  assert.throws(() => isProductDefault('core', unknown), /Unknown model routing/);
  const routed = { composition: productComposition('opencsg'), model_routing: 'opencsg-auto' };
  assert.throws(() => extensionNames({ ...routed, tools: [{name: 'opencsg-auto'}] }), /Duplicate extension/);
  const custom = makeComposition([]);
  assert.equal(isProductDefault('core', custom), false);
  assert.ok(packageName('v1.2.3','darwin-arm64','core',custom).endsWith('-'+custom.id));
  const withExtension = productComposition('core');
  withExtension.entries.push('example.com/author/extension');
  withExtension.id=hash(JSON.stringify({schema_version:1,entries:withExtension.entries,fixed_base:withExtension.fixed_base,resource_variant:withExtension.resource_variant}));
  assert.equal(isProductDefault('core',withExtension),false);
  assert.ok(packageName('v1.2.3','darwin-arm64','core',withExtension).endsWith('-'+withExtension.id));
});

test('product description rejects malformed additions without changing old policy schemas', () => {
  for (const value of [null, [], {}, {core: {platforms:[],resource_variant:'selected/v1'}}]) {
    assert.throws(() => validateDeliveryPolicy({...readDeliveryPolicy(),product_defaults:value}), /product/);
  }
  for (const change of [{platforms:null},{platforms:['unknown']},{platforms:['lark','gitlab']},{platforms:['lark','lark']},{resource_variant:'unknown'},{model_routing:'unknown'},{model_routing:null},{extra:true},
    {supply:'unknown'},{supply:'constructor'},{service_targets:['linux-amd64','linux-amd64']},
    {service_targets:null},{service_targets:['windows-amd64']}]) {
    const policy=readDeliveryPolicy(); Object.assign(policy.product_defaults.core,change);
    assert.throws(()=>validateDeliveryPolicy(policy),/product/);
  }
  for (const name of ['../other', 'A', 'space name', '-invalid', '']) {
    const policy = readDeliveryPolicy();
    policy.product_defaults[name] = policy.product_defaults.core;
    assert.throws(() => validateDeliveryPolicy(policy), /product/);
  }
  const legacy=readDeliveryPolicy();delete legacy.product_defaults;
  assert.throws(() => validateDeliveryPolicy(legacy), /product/);
  legacy.schema_version = 2;
  validateDeliveryPolicy(legacy);
});

test('application variants bind the product, prepared cache and archive to the complete selection', () => {
  const policy = readDeliveryPolicy();
  const original = productComposition('standard');
  const product = policy.product_defaults.standard;
  const ids = Object.keys(policy.application_plugin_entries);
  const variants = [];
  for (const [apps, id] of [
    [[], 'a29554559e5d7f5f961ff7eab14e2efcdbce2f4743c82776d0895227cdd85694'],
    [['teamx/auth/local'], '2af0746dd7b3651dc446407df30660ac1916d76f2d2c32dda2d5bf267e652bb7'],
    [[...ids].reverse(), '7d1c7b416c792d7915a6345c528da7cf1992d0c532085e05c8a5cac9e63a948a']
  ]) {
    product.application_plugins = apps;
    const selected = validateDeliveryPolicy(policy);
    const c = productComposition('standard', selected);
    assert.equal(c.schema_version, 2);
    assert.equal(c.id, id);
    assert.deepEqual(c.application_plugins, [...apps].sort());
    assert.deepEqual(deliveryPlan('standard', c), deliveryPlan('standard', original));
    assert.equal(isProductDefault('standard', c, selected), true);
    assert.ok(packageName('v1.0.0', 'linux-amd64', 'standard', c).endsWith('-' + id));
    assert.throws(() => isProductDefault('standard', { ...c, schema_version: 1 }));
    assert.throws(() => isProductDefault('standard', { ...c, application_plugins: null }));
    variants.push(c);
  }
  const keys = [original, ...variants].map(c => snapshotPlan(root, 'standard', c).dependency_key);
  assert.equal(new Set(keys).size, keys.length);
  const forged = { ...variants[1], application_plugins: [] };
  assert.throws(() => isProductDefault('standard', forged), /plugin entry/);
  for (const apps of [null, ['teamx/auth/missing'], [ids[0], ids[0]], ['teamx/model-gateway/opencsg']]) {
    product.application_plugins = apps;
    assert.throws(() => validateDeliveryPolicy(policy), /application|gateway/);
  }
});
