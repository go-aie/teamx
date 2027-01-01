import * as fs from 'node:fs';
import * as p from 'node:path';
import { hash, json, writeJSON, run, must, files, extract } from './package-lib.mjs';
import { assemblePlatformDependencies } from './package-platform.mjs';
import { assembleSRT, includesSRT } from './package-srt.mjs';
import { preparedDependencies } from './package-cache.mjs';
import { deliveryPlan, deliveryPolicyPath, readDeliveryPolicy } from './package-profiles.mjs';
import { checkDependencySupply } from './package-delivery.mjs';

export function platformDependencyInputs(lock, plan) {
  return [
    ...(!plan || plan.bundled_dependencies.includes('glab') ? [lock.dependencies.glab.contract, 'packaging/glab-launcher'] : []),
    ...(!plan || plan.bundled_dependencies.includes('scn') ? [lock.dependencies.scn.contract] : []),
    ...(!plan || plan.bundled_dependencies.includes('git') ? ['packaging/git-launcher'] : []),
  ];
}

export function dependencyInputs(root, lock, plan, srt = true) {
  // Include assembly code as well as locks. Application-only commits reuse the
  // closure; any dependency/assembly change selects a different entry.
  return [
    'packaging/dependencies.lock.json', 'packaging/dsh/package.json', 'packaging/dsh/package-lock.json',
    ...(srt ? ['packaging/srt/package.json', 'packaging/srt/package-lock.json', 'packaging/srt/runtime.lock.json'] : []),
    ...platformDependencyInputs(lock, plan),
    deliveryPolicyPath, 'scripts/package-delivery.mjs',
    'scripts/package-dependencies.mjs', 'scripts/package-lib.mjs', 'scripts/package-cache.mjs',
    'scripts/package-platform.mjs', 'scripts/package-profiles.mjs', 'scripts/package-srt.mjs',
    'scripts/check-dsh-native.mjs'
  ].map(path => ({ path, sha256: hash(fs.readFileSync(p.join(root, path))) }));
}

export function dependencyCacheIdentity({ root, lock, target, profile, composition, policy = readDeliveryPolicy(root, lock), libc = process.report?.getReport().header.glibcVersionRuntime || null }) {
  const plan = deliveryPlan(profile, composition, lock, policy);
  const srt = includesSRT(target, profile, policy);
  // Host-only platform differences and helper binaries are outside this cache.
  // Explicit application variants have a separate cache identity from legacy builds.
  return { version: 2, target, libc, ...(composition?.schema_version === 2 ? { composition_id: composition.id } : {}),
    dependencies: [...plan.bundled_dependencies].sort(), srt, ...(srt ? { profile } : {}),
    inputs: dependencyInputs(root, lock, plan, srt) };
}

// A private upstream release may need a build-only token. Never put it in argv,
// errors, cache identity or the package. curl strips Authorization on cross-host
// redirects; do not use --location-trusted.
export function downloadDependency(entry, { cache, offline, scnToken = '' }) {
  const path = p.join(cache, entry.sha256 + '-' + entry.archive);
  if (fs.existsSync(path)) {
    must(
      hash(fs.readFileSync(path)) === entry.sha256,
      `Corrupt cache: ${entry.archive}`
    );
    return path;
  }
  must(!offline, `Offline cache missing: ${entry.archive}`);
  console.log(`Downloading pinned ${entry.archive}`);
  const tmp = path + `.${process.pid}.tmp`;
  const authenticated = entry.scion_asset_api && scnToken;
  if (authenticated) {
    must(/^https:\/\/scion\.opencsg\.com\/api\/v1\/repos\/OpenCSG\/scion-team\/scion\/-\/releases\/v\d+\.\d+\.\d+\/assets\/scn-v\d+\.\d+\.\d+-[A-Za-z0-9_-]+\.tar\.gz$/.test(entry.scion_asset_api) && entry.scion_asset_api === entry.url, 'Invalid scn release API URL');
    must(/^[A-Za-z0-9._~-]+$/.test(scnToken), 'Invalid scn release download token');
  }
  try {
    const args = [
      '--fail',
      '--location',
      '--silent',
      '--show-error',
      '--http1.1',
      '--proto',
      '=https',
      '--proto-redir',
      '=https',
      '--retry',
      '2',
      '--connect-timeout',
      '15',
      '--max-time',
      '300',
      '--output',
      tmp,
      ...(authenticated ? ['--config', '-', '--header', 'Accept: application/octet-stream'] : []),
      authenticated ? entry.scion_asset_api : entry.url
    ];
    try {
      run('curl', args, authenticated ? {
        input: `header = "Authorization: Bearer ${scnToken}"\n`,
        stdio: ['pipe', 'pipe', 'pipe']
      } : {});
    } catch {
      throw Error(`Download failed: ${entry.archive}. ${entry.scion_asset_api ? "For private Scion releases set TEAMX_SCN_DOWNLOAD_TOKEN, or " : "Please "}prefill ${path} with the verified archive.`);
    }
    must(
      hash(fs.readFileSync(tmp)) === entry.sha256,
      `Checksum mismatch: ${entry.archive}`
    );
    fs.renameSync(tmp, path);
    return path;
  } finally {
    fs.rmSync(tmp, { force: true });
  }
}

export async function preparePackageDependencies({ root, bundle, cache, target, profile, composition, lock, buildHome, offline, timing }) {
  const dep = lock.dependencies;
  const plan = deliveryPlan(profile, composition, lock);
  const download = entry => downloadDependency(entry, { cache, offline, scnToken: process.env.TEAMX_SCN_DOWNLOAD_TOKEN });
  const dependencyBundle = bundle;
  return preparedDependencies({
    cache, destination: dependencyBundle, timing,
    identity: dependencyCacheIdentity({ root, lock, target, profile, composition }),
    validate: directory => timing.step('native dependency check', () => {
      checkDependencySupply(directory, plan);
      const node = p.join(directory, 'runtime/node/bin/node');
      run(node, [p.join(root, 'scripts/check-dsh-native.mjs'), p.join(directory, dep.dsh.layout.destination)], {
        cwd: buildHome, env: { ...process.env, HOME: buildHome, PATH: `${p.dirname(node)}:/usr/bin:/bin` }
      });
      if (plan.bundled_dependencies.includes('scn')) {
        must(run(p.join(directory, 'bin/scn'), ['--version'], { cwd: buildHome, env: { HOME: buildHome, PATH: '' } }).trim() === dep.scn.expected_version,
          'Bundled scn version mismatch');
      }
    }),
    build: async () => {
      for (const name of ['bin', 'THIRD_PARTY_NOTICES']) fs.mkdirSync(p.join(dependencyBundle, name), { recursive: true });
      const nodeEntry = dep.node.platforms[target];
      extract(
        await download(nodeEntry),
        p.join(dependencyBundle, nodeEntry.layout.destination),
        nodeEntry.layout.strip_components
      );
      const node = p.join(dependencyBundle, 'runtime/node/bin/node'),
        npm = p.join(dependencyBundle, 'runtime/node/lib/node_modules/npm/bin/npm-cli.js');
      must(
        run(node, ['--version']).trim() === dep.node.expected_version,
        'Node version mismatch'
      );
      must(
        run(node, [npm, '--version']).trim() === lock.build_tools.npm,
        'npm version mismatch'
      );
      const dsh = p.join(dependencyBundle, dep.dsh.layout.destination);
      fs.mkdirSync(dsh, { recursive: true });
      for (const file of ['package.json', 'package-lock.json'])
        fs.copyFileSync(p.join(root, 'packaging/dsh', file), p.join(dsh, file));
      const npmEnv = {
        ...process.env,
        HOME: buildHome,
        PATH: `${p.dirname(node)}:/usr/bin:/bin`,
        NPM_CONFIG_USERCONFIG: p.join(buildHome, 'npmrc'),
        NPM_CONFIG_GLOBALCONFIG: p.join(buildHome, 'global-npmrc'),
        NPM_CONFIG_CACHE: p.join(
          cache,
          `npm-${target}-${dep.dsh.deployment_lock.sha256}`
        ),
        NPM_CONFIG_UPDATE_NOTIFIER: 'false'
      };
      // Native binaries ship in integrity-locked optional packages/prebuilds. Do not
      // allow lifecycle scripts to fetch mutable, unverified GitHub assets.
      console.log(
        'Deploying pinned DSH production closure (lifecycle scripts disabled)'
      );
      timing.step('install DSH dependencies', () => run(
        node,
        [
          npm,
          'ci',
          '--omit=dev',
          '--ignore-scripts',
          '--no-audit',
          '--no-fund',
          ...(offline ? ['--offline'] : [])
        ],
        { cwd: dsh, env: npmEnv, stdio: 'inherit' }
      ));
      must(
        hash(fs.readFileSync(p.join(dsh, 'package-lock.json'))) ===
          dep.dsh.deployment_lock.sha256,
        'npm changed deployment lock'
      );
      // node-pty normally installs these permissions in a lifecycle script.
      for (const file of files(dsh).filter((f) =>
        /node-pty\/prebuilds\/.*\/spawn-helper$/.test(f)
      ))
        fs.chmodSync(p.join(dsh, file), 0o755);
      await assemblePlatformDependencies({
        root, bundle: dependencyBundle, target: target, profile: profile, composition, lock,
        glabLock: plan.bundled_dependencies.includes('glab') ? json(p.join(root, dep.glab.contract)) : undefined, download
      });
      const srt = assembleSRT({ root, bundle: dependencyBundle, target: target, profile: profile, cache, buildHome, offline: offline });
      const notices = [];
      for (const file of files(p.join(dsh, 'node_modules')).filter((f) =>
        /(?:^|\/)(?:licen[cs]e|copying|notice|copyright)(?:[^/]*?)$/i.test(f)
      )) {
        const src = p.join(dsh, 'node_modules', file);
        if (fs.lstatSync(src).isFile())
          notices.push({
            path: `runtime/dsh/node_modules/${file}`,
            sha256: hash(fs.readFileSync(src))
          });
      }
      const installed = [];
      for (const file of files(p.join(dsh, 'node_modules')).filter((f) =>
        /(?:^|\/)package.json$/.test(f)
      )) {
        const pkg = json(p.join(dsh, 'node_modules', file));
        if (pkg.name && pkg.version)
          installed.push({
            name: pkg.name,
            version: pkg.version,
            license: pkg.license || 'see package notices',
            path: `runtime/dsh/node_modules/${file}`
          });
      }
      writeJSON(p.join(dependencyBundle, 'THIRD_PARTY_NOTICES/dsh-dependencies.json'), {
        packages: installed,
        notices
      });
      return { srt };
    }
  });
}
