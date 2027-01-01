import { composition as makeComposition } from './fixtures/composition.mjs';
import { test } from 'node:test';
import assert from 'node:assert/strict';
import * as fs from 'node:fs';
import * as os from 'node:os';
import * as p from 'node:path';
import { hash, writeJSON } from './package-lib.mjs';
import { readDeliveryPolicy, productComposition } from './package-profiles.mjs';
import { checkDeclarations, acceptCandidate, checkPackagedBuild, packageBuildRecord, checkResourceInputs, checkSourceInputs, compilePrograms } from './package-build.mjs';
import { binaryTarget } from './package-platform.mjs';

function fixture(t) {
  const bundle = fs.mkdtempSync(p.join(os.tmpdir(), 'teamx-build-package-'));
  t.after(() => fs.rmSync(bundle, { recursive: true, force: true }));
  const directory = 'share/teamx/build';
  fs.mkdirSync(p.join(bundle, directory, 'project'), { recursive: true });
  fs.mkdirSync(p.join(bundle, 'bin'));
  const compiled = hash('compiled binary');
  const composition = makeComposition();
  const recipe = { composition };
  const record = { binarySHA256: compiled, generatedSHA256: { 'main.go': hash('main') } };
  fs.writeFileSync(p.join(bundle, directory, 'project/main.go'), 'main');
  writeJSON(p.join(bundle, directory, 'recipe.json'), recipe);
  writeJSON(p.join(bundle, directory, 'record.json'), record);
  const metadata = { version: 'dev-example', commit: 'a'.repeat(40), dirty: true };
  const link = { schema_version: 1, composition, profile: 'standard', channel: 'dev', target: 'darwin-arm64', metadata,
    binary_sha256: compiled,
    recipe_sha256: hash(fs.readFileSync(p.join(bundle, directory, 'recipe.json'))),
    build_record_sha256: hash(fs.readFileSync(p.join(bundle, directory, 'record.json'))) };
  writeJSON(p.join(bundle, directory, 'manifest-link.json'), link);
  // Simulate signing modifying executable bytes while preserving the original
  // SDK record and compile digest. No signer or credentials are involved.
  for (const name of ['teamx', 'teamx-gitlab', 'teamx-scion']) fs.writeFileSync(p.join(bundle, 'bin', name), 'signed binary');
  const manifest = { version: metadata.version, source: { commit: metadata.commit, dirty: metadata.dirty },
    profile: link.profile, target: link.target, channel: link.channel, composition,
    build: packageBuildRecord({ link }, directory, bundle, ['gitlab', 'scion'].map(name => ({ destination: 'bin/teamx-' + name, compiled_sha256: compiled }))) };
  return { bundle, directory, manifest, check: () => checkPackagedBuild(bundle, manifest) };
}

test('legacy resource preflight cannot masquerade as selected resource evidence', t => {
  const temp = fs.mkdtempSync(p.join(os.tmpdir(), 'teamx-resource-preflight-'));
  t.after(() => fs.rmSync(temp, { recursive: true, force: true }));
  const builder = p.join(temp, 'builder.mjs');
  fs.writeFileSync(builder, '#!/usr/bin/env node\nconsole.log(JSON.stringify({recipe:{resources:{generator:"teamx.resources/v1"}}}));\n', { mode: 0o755 });
  assert.throws(() => acceptCandidate({ builder, root: temp, recipe: 'fixture.json', binary: process.execPath,
    records: temp, target: binaryTarget(process.execPath), env: process.env }), /Unsupported resource derivation/);
});

test('derived compiler inputs retain original and derived provenance for both resource variants', t => {
  const root=fs.mkdtempSync(p.join(os.tmpdir(),'teamx-derived-package-'));
  t.after(()=>fs.rmSync(root,{recursive:true,force:true}));
  const derived=p.join(root,'derived');fs.mkdirSync(derived);
  fs.writeFileSync(p.join(root,'embed.go'),'original');fs.writeFileSync(p.join(derived,'embed.go'),'selected');
  const original=hash('original'),selected=hash('selected');
  const accepted={recipe:{composition:{resource_variant:'selected/v1'},resources:{generator:'teamx.resources/v2',directory:derived,
    original_inputs:{'embed.go':original},derived_inputs:{'embed.go':selected}}},programs:[],build_inputs:[{path:'embed.go',sha256:selected}]};
  checkResourceInputs(accepted);
  const {inputs}=compilePrograms({accepted,root,bundle:root,env:process.env});
  assert.deepEqual(inputs,[{path:'embed.go',sha256:original,derived_sha256:selected}]);
  checkSourceInputs(accepted,root,inputs);
  for (const variant of ['legacy-full/v1', 'selected/v1']) {
    accepted.recipe.composition.resource_variant = variant;
    checkResourceInputs(accepted);
    accepted.build_inputs[0].sha256 = original;
    assert.throws(() => checkResourceInputs(accepted), /SDK inputs differ/);
    accepted.build_inputs[0].sha256 = selected;
  }
  fs.writeFileSync(p.join(derived,'embed.go'),'changed');assert.throws(()=>checkSourceInputs(accepted,root,inputs),/Derived source changed/);
  fs.writeFileSync(p.join(derived,'embed.go'),'selected');fs.writeFileSync(p.join(root,'embed.go'),'changed');
  assert.throws(()=>checkSourceInputs(accepted,root,inputs),/Source changed/);
  delete accepted.recipe.resources;assert.throws(()=>checkResourceInputs(accepted),/require derived/);
});

test('package links original Build digests to bytes after signing without rewriting SDK evidence', t => {
  const f = fixture(t);
  f.check();
  assert.notEqual(f.manifest.build.programs[0].compiled_sha256, f.manifest.build.programs[0].packaged_sha256);
  assert.equal(f.manifest.build.binary_sha256, hash('compiled binary'));
  checkPackagedBuild(f.bundle, { profile: 'standard' }); // existing manifests
});

test('package verifier rejects different identities, schemas, missing helpers and changed evidence', t => {
  for (const field of ['target', 'profile', 'channel', 'version']) {
    const f = fixture(t);
    f.manifest[field] = 'different';
    assert.throws(f.check, /identity/);
  }
  for (const field of ['commit', 'dirty']) {
    const f = fixture(t); f.manifest.source[field] = 'different';
    assert.throws(f.check, /identity/);
  }
  for (const change of ['schema', 'composition', 'helper', 'binary', 'generated', 'recipe', 'record', 'metadata']) {
    const f = fixture(t);
    if (change === 'schema') f.manifest.build.schema_version = 2;
    else if (change === 'composition') f.manifest.composition = { ...f.manifest.composition, default: false };
    else if (change === 'helper') f.manifest.build.programs.pop();
    else if (change === 'binary') fs.writeFileSync(p.join(f.bundle, 'bin/teamx'), 'changed');
    else if (change === 'metadata') f.manifest.build.metadata = {};
    else {
      const name = change === 'generated' ? 'project/main.go' : change + '.json';
      fs.appendFileSync(p.join(f.bundle, f.directory, name), ' ');
    }
    assert.throws(f.check, undefined, change);
  }
});

test('static application declarations must match trusted plugin IDs independently of short names', () => {
  const policy = readDeliveryPolicy();
  policy.product_defaults.core.application_plugins = ['teamx/auth/local'];
  const recipe = { composition: productComposition('core', policy) };
  const actual = { extensions: ['auth-local'], application_plugins: ['teamx/auth/local'] };
  checkDeclarations(recipe, actual);
  for (const apps of [undefined, [], ['teamx/auth/opencsg'], ['auth-local']])
    assert.throws(() => checkDeclarations(recipe, { ...actual, application_plugins: apps }), /application plugins/);
  assert.throws(() => checkDeclarations({ ...recipe, tools: [{ name: 'auth-local' }] }, actual), /Reserved/);
});
