import { checkGeneratedDeliveryPolicy } from './generate-delivery-policy.mjs';
import { checkSRTLock } from './package-srt.mjs';
// Offline P0 inventory validation. This does not construct or accept a bundle.
import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { execFileSync } from 'node:child_process';
import { readFileSync, realpathSync, lstatSync } from 'node:fs';
import { dirname, isAbsolute, relative, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { deliveryPlan, hasDependency, profileNames, readDeliveryPolicy, releaseProfiles } from './package-profiles.mjs';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');
checkSRTLock(root);
checkGeneratedDeliveryPolicy();
const read = (path) => readFileSync(resolve(root, path));
const json = (path) => JSON.parse(read(path));
const digest = (path) => createHash('sha256').update(read(path)).digest('hex');
const check = (condition, message) => assert(condition, message);
const same = (actual, expected, message) => assert.deepEqual(actual, expected, message);
const sha = (value) => check(/^[a-f0-9]{64}$/.test(value), `Invalid SHA-256: ${value}`);
const localFile = (path) => {
  check(typeof path === 'string' && path.length > 0 && !isAbsolute(path), `Not a relative file: ${path}`);
  check(!path.split('/').some((part) => part === '..' || part === ''), `Unsafe path: ${path}`);
  const absolute = resolve(root, path);
  check(lstatSync(absolute).isFile(), `Not a regular file: ${path}`);
  check(!relative(root, realpathSync(absolute)).startsWith('..'), `File escapes repository: ${path}`);
};
const https = (value) => {
  const url = new URL(value);
  check(url.protocol === 'https:' && !url.username && !url.password && !url.search, `Unsafe dependency URL: ${value}`);
  check(!/\/(latest|main|master)(\/|$)/.test(url.pathname), `Floating dependency URL: ${value}`);
};

try {
  let target;
  let profile = 'standard';
  const args = process.argv.slice(2);
  while (args.length) {
    const arg = args.shift();
    if (arg === '--target') target = args.shift();
    else if (arg === '--profile') profile = args.shift();
    else throw new Error(`Unknown argument: ${arg}`);
    if ((arg === '--target' && !target) || (arg === '--profile' && !profile)) throw new Error(`Missing value: ${arg}`);
  }
  const lock = json('packaging/dependencies.lock.json');
  const assets = json('packaging/bundle-files.json');
  same(Object.keys(lock.profiles), profileNames, 'Unknown/missing profile');
  // Supply includes historical and explicit recipes. Only selected platforms ship.
  const bundled = ['node', 'dsh', 'glab', 'lark-cli', 'scn'];
  for (const [name, required] of Object.entries({ core: ['node', 'dsh'], standard: bundled, opencsg: bundled, full: [...bundled, 'git'] })) {
    same(lock.profiles[name].required_dependencies, required, `Profile dependency drift: ${name}`);
    same(lock.profiles[name].requires_host_git_for_workspace, !required.includes('git'), `Profile Git requirement drift: ${name}`);
    same(lock.profiles[name].native_platform_clis, required.filter(d => ['glab', 'lark-cli', 'scn'].includes(d)), `Profile CLI drift: ${name}`);
    same(lock.profiles[name].scion, required.includes('scn') ? 'included' : 'deferred', `Profile Scion drift: ${name}`);
  }
  releaseProfiles(lock);
  const glab = json('tools/gitlab/glab.lock.json');
  const scn = json('tools/scion/scn.lock.json');
  same(lock.schema_version, 1);
  same(assets.schema_version, 1);
  check(Object.hasOwn(lock.profiles, profile), `Unknown profile: ${profile}`);
  const targets = Object.keys(lock.targets);
  same([...targets].sort(), ['darwin-amd64', 'darwin-arm64', 'linux-amd64', 'linux-arm64']);
  if (target) check(Object.hasOwn(lock.targets, target), `Unknown target: ${target}`);
  for (const required of ['darwin-arm64', 'linux-amd64']) {
    check(lock.targets[required].required_by_plan && lock.targets[required].delivery === 'included', `Required target removed: ${required}`);
  }

  const dependencies = lock.dependencies;
  same(dependencies.glab.version, glab.version, 'glab lock version drift');
  same(dependencies.glab.commit, glab.source_commit, 'glab source commit drift');
  check(glab.source_commit.startsWith(glab.commit), 'glab short commit drift');
  check(read('tools/gitlab/main.go').toString().includes(`const glabVersion = "${glab.version}"`), 'glab runtime contract drift');
  check(read('internal/platform/larkauth/contract.go').toString().includes(`const CLIVersion = "${dependencies['lark-cli'].version}"`), 'lark CLI runtime contract drift');
  same(dependencies.scn.version, scn.version, 'scn wrapper contract drift');
  same(dependencies.scn.status, 'included');
  same(dependencies.scn.included_profiles, ['standard', 'opencsg', 'full']);
  same(dependencies.scn.expected_version, `scn ${scn.version}`);
  check(read('internal/platform/scionauth/contract.go').toString().includes(`const CLIVersion = "${scn.version}"`), 'scn runtime contract drift');
  same(dependencies.dsh.version, '0.4.0-rc.2');
  same(dependencies.dsh.tag, `dsh-v${dependencies.dsh.version}`);
  same(dependencies.dsh.prerelease, true);
  check(dependencies.node.version.split('.').map(Number)[0] >= 24, 'Node does not satisfy DSH minimum');
  const [major, minor, patch] = dependencies.node.version.split('.').map(Number);
  check(major === 24 && (minor > 22 || minor === 22 && patch >= 3) ||
    major > 26 || major === 26 && (minor > 13 || minor === 13 && patch >= 1),
    'DSH requires Node ^24.22.3 || >=26.13.1');
  same(dependencies.dsh.minimum_node, '^24.22.3 || >=26.13.1');
  same(lock.build_tools.node, dependencies.node.version);
  same(read('go.mod').toString().match(/^go (\S+)$/m)?.[1], lock.build_tools.go.version.split('.').slice(0, 2).join('.'), 'Go module contract drift');

  for (const [name, dependency] of Object.entries(dependencies)) {
    check(/^\d+\.\d+\.\d+(?:-[\w.]+)?$/.test(dependency.version), `Unpinned version: ${name}`);
    if (dependency.status === 'deferred') continue;
    if (dependency.commit) check(/^[a-f0-9]{40}$/.test(dependency.commit), `Incomplete commit: ${name}`);
    localFile(dependency.license.file);
    sha(dependency.license.sha256);
    same(digest(dependency.license.file), dependency.license.sha256, `License digest drift: ${name}`);
    https(dependency.license.source);
    for (const blocker of dependency.blockers) check(Object.hasOwn(lock.blockers, blocker), `Unknown blocker: ${blocker}`);
    if (name === 'dsh') continue;
    for (const t of targets) {
      const entry = name === 'glab' ? glab.platforms[t.replace('-', '_')] : name === 'scn' ? scn.platforms[t.replace('-', '_')] : dependency.platforms[t];
      check(entry, `Missing ${name} artifact for ${t}`);
      sha(entry.sha256);
      https(entry.url);
      check(entry.url.endsWith('/' + entry.archive), `Archive URL mismatch: ${name}/${t}`);
      check(entry.archive.includes(dependency.version), `Archive version mismatch: ${name}/${t}`);
      if (name === 'scn') {
        sha(entry.binary_sha256);
        check(!Object.hasOwn(entry, 'scion_asset_api'), `Public scn release must not request private authentication: ${t}`);
        same(entry.url, `https://opencsg-public-resource.oss-cn-beijing.aliyuncs.com/scion/versions/${scn.tag}/${entry.archive}`, `Invalid public scn release URL: ${t}`);
      }
    }
  }

  const dsh = dependencies.dsh;
  const gitSources = dependencies.git.redistribution.sources;
  check(Array.isArray(gitSources) && gitSources.length === 2, 'Git source/build inputs missing');
  same(gitSources.map(s => s.destination), ['dugite', 'dugite/git']);
  for (const [i, entry] of gitSources.entries()) {
    https(entry.url);
    sha(entry.sha256);
    const commit = i === 0 ? dependencies.git.commit : dependencies.git.source_git_commit;
    check(entry.url.endsWith('/' + commit) && entry.archive.includes(commit), 'Git source commit drift');
  }
  for (const notice of dependencies.git.redistribution.component_notices) {
    localFile(notice.file);
    sha(notice.sha256);
    same(digest(notice.file), notice.sha256, `Git component notice drift: ${notice.component}`);
    https(notice.source);
    check(assets.files.some(f => f.source === notice.file), `Git component notice missing from allowlist: ${notice.component}`);
  }
  https(dsh.artifact.url);
  sha(dsh.artifact.sha256);
  sha(dsh.upstream_lock.sha256);
  const deployment = dsh.deployment_lock;
  for (const [path, expected] of [[deployment.file, deployment.sha256], [deployment.package_json, deployment.package_json_sha256]]) {
    localFile(path);
    same(digest(path), expected, `DSH deployment input digest drift: ${path}`);
  }
  const npmLock = json(deployment.file);
  same(npmLock.lockfileVersion, 3);
  same(json(deployment.package_json).dependencies, { '@deepseek-ai/dsh': dsh.version });
  same(npmLock.packages[''].dependencies, { '@deepseek-ai/dsh': dsh.version });
  same(npmLock.packages['node_modules/@deepseek-ai/dsh'].integrity, dsh.artifact.integrity);
  same(Object.keys(npmLock.packages).length - 1, deployment.package_count);
  for (const [path, pkg] of Object.entries(npmLock.packages)) {
    if (!path) continue;
    check(!pkg.link && /^https:\/\/registry\.npmjs\.org\//.test(pkg.resolved), `Non-registry npm dependency: ${path}`);
    check(/^sha512-[A-Za-z0-9+/]+=*$/.test(pkg.integrity), `Missing strong npm integrity: ${path}`);
    check(/^\d+\.\d+\.\d+(?:[-+][\w.+-]+)?$/.test(pkg.version), `Unpinned npm version: ${path}`);
  }
  for (const t of targets) {
    const native = dsh.platforms[t];
    same(npmLock.packages['node_modules/' + native.native_system_package]?.version, native.native_system_version, `Missing native system package: ${t}`);
    for (const prefix of ['@img/sharp-', '@img/sharp-libvips-', '@vscode/ripgrep-', '@koromix/koffi-']) {
      check(npmLock.packages['node_modules/' + prefix + t.replace('amd64', 'x64')], `Missing native package: ${prefix}${t}`);
    }
    check(lock.targets[t].runner && lock.targets[t].qualification_baseline, `Missing native environment: ${t}`);
    for (const blocker of lock.targets[t].blockers) check(Object.hasOwn(lock.blockers, blocker), `Unknown target blocker: ${blocker}`);
  }

  const { platforms } = readDeliveryPolicy();
  const destinations = new Set();
  const sources = new Set();
  for (const file of assets.files) {
    localFile(file.source);
    check(file.platform === undefined || Object.hasOwn(platforms, file.platform), `Unknown asset platform: ${file.source}`);
    check(file.dependency === undefined || Object.hasOwn(dependencies, file.dependency), `Unknown asset dependency: ${file.source}`);
    check(!isAbsolute(file.destination) && !file.destination.split('/').some((part) => part === '..' || part === ''), `Unsafe destination: ${file.destination}`);
    check(!destinations.has(file.destination), `Duplicate destination: ${file.destination}`);
    check(!sources.has(file.source), `Duplicate source: ${file.source}`);
    check(!/^(?:\.teamx\/(?:config\.toml|data(?:\/|$))|\.env(?:\.|$)|bin\/|\.local\/|dist\/|\.git\/)/.test(file.source), `Private/uncontrolled asset: ${file.source}`);
    check(!file.destination.startsWith('.teamx/'), `Runtime home must not be shipped: ${file.destination}`);
    destinations.add(file.destination);
    sources.add(file.source);
  }
  const tracked = execFileSync('git', ['ls-files', '-z', '--', '.teamx/teams'], { cwd: root, encoding: 'utf8' }).split('\0').filter(Boolean).sort();
  same(assets.files.map((file) => file.source).filter((path) => path.startsWith('.teamx/teams/')).sort(), tracked, 'Team resources missing or unreviewed; update explicit allowlist');
  same(assets.teams, tracked.filter((path) => path.endsWith('/team.json')).map((path) => path.split('/')[2]).sort());
  for (const build of assets.builds) {
    localFile(build.package + '/main.go');
    check(!destinations.has(build.destination), `Duplicate executable: ${build.destination}`);
    destinations.add(build.destination);
  }
  same(assets.builds, [{ package: './cmd/teamx', destination: 'bin/teamx' }, ...deliveryPlan('standard').programs],
    'Default helper inventory differs from delivery ownership');
  for (const path of assets.embedded_resources) localFile(path);
  for (const notice of lock.go_module_notices) {
    localFile(notice.license_file);
    same(digest(notice.license_file), notice.license_sha256, `Go license digest drift: ${notice.module}`);
    check(sources.has(notice.license_file), `Go license missing from asset list: ${notice.module}`);
    check(read('go.sum').toString().split('\n').includes(`${notice.module} ${notice.version} ${notice.sum}`), `Go module sum drift: ${notice.module}`);
  }
  for (const policy of Object.values(lock.profiles)) {
    for (const name of policy.required_dependencies) check(dependencies[name], `Unknown profile dependency: ${name}`);
  }
  // Enforce actual runtime closure, independently of historical acceptance.
  if (hasDependency(profile, 'git', lock)) {
    for (const t of target ? [target] : targets)
      check(!lock.targets[t].blockers.includes('git_tls_runtime'), `full blocked for ${t}: git_tls_runtime; ${lock.blockers.git_tls_runtime}`);
  }
  console.log(`P0 inventory valid: ${targets.length} targets, ${assets.teams.length} teams, ${deployment.package_count} locked npm packages.`);
} catch (error) {
  console.error(`Invalid packaging inventory: ${error.message}`);
  process.exitCode = 1;
}
