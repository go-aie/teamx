// The only bridge from the independent Build module into distribution packaging.
import * as fs from 'node:fs';
import * as p from 'node:path';
import { hash, json, must, run } from './package-lib.mjs';
import { binaryTarget } from './package-platform.mjs';
import { deliveryPlan, extensionNames, validateComposition, readDeliveryPolicy, readProfileLock } from './package-profiles.mjs';
import { checkAcceptedDelivery } from './package-delivery.mjs';

export function buildTool(root, directory, env) {
  const executable = p.join(directory, 'teamx-build');
  run('go', ['build', '-mod=readonly', '-trimpath', '-o', executable, './cmd/teamx-build'],
    { cwd: p.join(root, 'build'), env, timeout: 120000 });
  return executable;
}

export function buildCandidate({ builder, root, recipe, output, env }) {
  return JSON.parse(run(builder, ['-recipe', recipe, '-source', root, '-output-dir', output],
    { env, timeout: 330000 }));
}

export function checkDeclarations(recipe, declarations, policy = readDeliveryPolicy()) {
  const names = extensionNames(recipe, policy);
  must(JSON.stringify(declarations.extensions.slice().sort()) === JSON.stringify(names), 'Build CLI composition mismatch');
  const apps = recipe.composition.application_plugins ?? Object.keys(policy.application_plugin_entries).sort();
  must(JSON.stringify(declarations.application_plugins) === JSON.stringify(apps), 'Build CLI application plugins mismatch');
}

export function acceptCandidate({ builder, root, recipe, binary, records, target, profile, channel, version, commit, dirty, sourceSnapshot, env }) {
  must(binaryTarget(binary) === target, 'Build binary target mismatch');
  const accepted = JSON.parse(run(builder, ['-recipe', recipe, '-source', root,
    '-verify-binary', binary, '-build-record', records], { env, timeout: 60000 }));

  checkResourceInputs(accepted);
  const link = accepted.link;
  must(link.target === target && link.profile === profile && link.channel === channel,
    'Build target/profile/channel mismatch');
  must(link.metadata.version === version && link.metadata.commit === commit && link.metadata.dirty === dirty,
    'Build metadata/source mismatch');
  must(Object.entries(sourceSnapshot).every(([key, value]) => accepted.recipe.source[key] === value),
    'Build source differs from packaging preflight');
  const temp = fs.mkdtempSync(p.join(p.dirname(builder), 'candidate-home-'));
  try {
    const candidateEnv = { HOME: temp, PATH: '/usr/bin:/bin', LANG: 'C.UTF-8' };
    must(run(binary, ['--version'], { env: candidateEnv, timeout: 15000 }) ===
      `teamx ${version} commit=${commit} dirty=${dirty}\n`, 'Build CLI metadata mismatch');
    const declarations = JSON.parse(run(binary, ['extensions', 'check'], { env: candidateEnv, timeout: 15000 }));
    checkDeclarations(accepted.recipe, declarations);
    must(fs.readdirSync(temp).length === 0, 'Static candidate check acquired resources');
  } finally { fs.rmSync(temp, { recursive: true, force: true }); }
  return { ...accepted, delivery: checkAcceptedDelivery(accepted) };
}

// All helper compilation and input discovery consume the checked selection;
// neither operation queries cmd/teamx or bundle-files.json's legacy build list.
export function compilePrograms({ accepted, root, bundle, env }) {
  checkResourceInputs(accepted);
  const packages = accepted.programs.map(program => program.package);
  const inputs = new Map(accepted.build_inputs.map(input => [input.path, input.sha256]));
  if (packages.length) {
    const raw = run('go', ['list', '-deps', '-json', ...packages], { cwd: root, env, timeout: 60000 });
    const dependencies = raw.trim().split(/\n}(?=\n\{)/).map((part, i, all) => JSON.parse(i < all.length - 1 ? part + '\n}' : part));
    for (const pkg of dependencies) {
      if (pkg.Module?.Path !== 'github.com/go-aie/teamx') continue;
      for (const file of [...(pkg.GoFiles || []), ...(pkg.EmbedFiles || [])]) {
        const path = p.relative(root, p.join(pkg.Dir, file));
        const sha256 = hash(fs.readFileSync(p.join(root, path)));
        must(!inputs.has(path) || inputs.get(path) === sha256, `Source changed before helper build: ${path}`);
        inputs.set(path, sha256);
      }
    }
  }
  const programs = [];
  for (const program of accepted.programs) {
    const args = ['build', '-mod=readonly', '-trimpath', '-o', p.join(bundle, program.destination), program.package];
    run('go', args, { cwd: root, env, timeout: 120000 });
    programs.push({ ...program, command: ['go', ...args], compiled_sha256: hash(fs.readFileSync(p.join(bundle, program.destination))) });
  }
  const resources = accepted.recipe.resources;
  return { programs, inputs: [...inputs].sort(([a], [b]) => a.localeCompare(b)).map(([path, sha256]) => {
    const original = resources?.original_inputs[path];
    return original && original !== sha256 ? { path, sha256: original, derived_sha256: sha256 } : { path, sha256 };
  }) };
}

// Verify reports SDK compiler inputs. Their bytes can differ from the original
// checkout only through the recorded, independently verified derivation.
export function checkResourceInputs(accepted) {
  const resources = accepted.recipe.resources;
  const variant = accepted.recipe.composition?.resource_variant;
  if (!resources) { must(variant !== 'selected/v1', 'Selected resources require derived input evidence'); return; }
  must(['selected/v1', 'legacy-full/v1'].includes(variant) && resources.generator === 'teamx.resources/v2',
    'Unsupported resource derivation for packaging');
  must(accepted.build_inputs?.length > 0 && accepted.build_inputs.every(input =>
    resources.derived_inputs[input.path] === input.sha256), 'SDK inputs differ from derived resource evidence');
}

// Helpers compile from upstream source. Main-program compiler inputs remain
// separately attributed to the derived view; rule/original drift is checked by
// the builder on every acceptance, including after archive smoke.
export function checkSourceInputs(accepted, root, inputs) {
  for (const input of inputs) {
    must(hash(fs.readFileSync(p.join(root, input.path))) === input.sha256,
      `Source changed during build: ${input.path}`);
    if (input.derived_sha256) {
      const resources = accepted.recipe.resources;
      must(resources?.original_inputs[input.path] === input.sha256 &&
        resources.derived_inputs[input.path] === input.derived_sha256 &&
        hash(fs.readFileSync(p.join(resources.directory, input.path))) === input.derived_sha256,
        `Derived source changed during build: ${input.path}`);
    }
  }
}

export function preserveBuild(records, bundle) {
  const directory = 'share/teamx/build';
  const record = json(p.join(records, 'record.json'));
  for (const file of ['record.json', 'recipe.json', 'manifest-link.json', ...Object.keys(record.generatedSHA256).map(name => 'project/' + name)]) {
    must(!p.isAbsolute(file) && !file.split('/').includes('..'), 'Unsafe Build evidence path');
    const destination = p.join(bundle, directory, file);
    fs.mkdirSync(p.dirname(destination), { recursive: true });
    fs.copyFileSync(p.join(records, file), destination);
    fs.chmodSync(destination, 0o644);
  }
  return directory;
}

export function packageBuildRecord(accepted, directory, bundle, programs) {
  return {
    ...accepted.link, record_directory: directory,
    // P5b owns changing this contract and its installation consumers.
    packaging_contract: 'delivery/v1',
    programs: [{ destination: 'bin/teamx', compiled_sha256: accepted.link.binary_sha256 }, ...programs]
      .map(program => ({ ...program, packaged_sha256: hash(fs.readFileSync(p.join(bundle, program.destination))) }))
  };
}

// Validate the immutable link inside an extracted package without original
// absolute source paths. Legacy manifests have no Build record and keep their
// existing interpretation. Archive production remains gated until resource acceptance.
export function checkPackagedBuild(bundle, manifest, lock = readProfileLock(), policy = readDeliveryPolicy(undefined, lock)) {
  if (!manifest.build && !manifest.composition) return;
  const build = manifest.build;
  must(build?.schema_version === 1 && [1, 2].includes(manifest.composition?.schema_version), 'Unknown packaged Build schema');
  validateComposition(manifest.composition, policy);
  must(build.packaging_contract === 'delivery/v1' || build.packaging_contract === 'legacy-full/v1' && manifest.composition.default === true, 'Unknown packaging contract');
  must(build.record_directory === 'share/teamx/build', 'Unexpected Build record directory');
  const directory = p.join(bundle, build.record_directory);
  const link = json(p.join(directory, 'manifest-link.json'));
  must(Object.entries(link).every(([key, value]) => JSON.stringify(build[key]) === JSON.stringify(value)), 'Packaged Build link mismatch');
  must(JSON.stringify(link.composition) === JSON.stringify(manifest.composition) &&
    JSON.stringify(link.composition) === JSON.stringify(build.composition), 'Packaged composition mismatch');
  must(link.schema_version === 1 && link.target === manifest.target && link.profile === manifest.profile && link.channel === manifest.channel &&
    link.metadata.version === manifest.version && link.metadata.commit === manifest.source.commit && link.metadata.dirty === manifest.source.dirty,
    'Packaged Build identity mismatch');
  for (const [file, field] of [['record.json', 'build_record_sha256'], ['recipe.json', 'recipe_sha256']])
    must(hash(fs.readFileSync(p.join(directory, file))) === link[field] && build[field] === link[field], `Packaged Build digest mismatch: ${file}`);
  must(build.binary_sha256 === link.binary_sha256 && json(p.join(directory, 'record.json')).binarySHA256 === link.binary_sha256,
    'Packaged compile digest mismatch');
  const sdk = json(p.join(directory, 'record.json'));
  const recipe = json(p.join(directory, 'recipe.json'));
  must(JSON.stringify(recipe.composition) === JSON.stringify(manifest.composition), 'Packaged recipe composition mismatch');
  extensionNames(recipe, policy);
  if (recipe.composition.schema_version === 2) {
    must(recipe.generator_version === 'teamx.main/v2' && sdk.generatedSHA256['main.go'], 'Missing application entry evidence');
    const files = sdk.inputs.filter(input => input.module === 'github.com/go-aie/teamx').flatMap(input => Object.keys(input.files));
    const dirs = new Set(files.filter(path => path.endsWith('.go')).map(path => p.posix.dirname(path)));
    const apps = recipe.composition.application_plugins;
    must(dirs.has('boot/selected') && !dirs.has('boot') &&
      dirs.has('internal/authn/opencsg') === apps.includes('teamx/auth/opencsg') &&
      dirs.has('internal/authn/opencsg/gateway') === apps.includes('teamx/model-gateway/opencsg') &&
      Object.keys(policy.application_plugin_entries).every(id =>
        dirs.has('builtin/application/' + id.slice('teamx/'.length)) === apps.includes(id)),
    'Packaged application compiler inputs mismatch');
  }
  if (manifest.composition.resource_variant === 'selected/v1' || recipe.resources) {
    const resources = recipe.resources;
    must(resources?.generator === 'teamx.resources/v2', 'Missing selected resource evidence');
    const inputs = sdk.inputs?.filter(input => input.module === 'github.com/go-aie/teamx');
    must(inputs?.length === 1 && Object.entries(inputs[0].files).every(([name, sum]) =>
      resources.derived_inputs[name] === sum && manifest.source.build_inputs.some(input => input.path === name &&
        input.sha256 === resources.original_inputs[name] && (input.derived_sha256 || input.sha256) === sum)),
      'Packaged source/derived inputs mismatch');
  }
  for (const [name, sum] of Object.entries(sdk.generatedSHA256)) {
    must(!p.isAbsolute(name) && !name.split('/').includes('..'), 'Unsafe generated Build path');
    must(hash(fs.readFileSync(p.join(directory, 'project', name))) === sum, `Packaged generated digest mismatch: ${name}`);
  }
  must(JSON.stringify(build.programs.map(program => program.destination).sort()) === JSON.stringify(['bin/teamx', ...deliveryPlan(manifest.profile, manifest.composition, lock, policy).programs.map(program => program.destination)].sort()),
    'Packaged Build programs mismatch');
  for (const program of build.programs)
    must(hash(fs.readFileSync(p.join(bundle, program.destination))) === program.packaged_sha256,
      `Packaged binary digest mismatch: ${program.destination}`);
  must(build.programs.find(program => program.destination === 'bin/teamx').compiled_sha256 === link.binary_sha256,
    'Packaged TeamX compile digest mismatch');
}
