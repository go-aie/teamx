import { checkLoginAssets } from './package-quick.mjs';
import { checkSRTArchive } from './package-srt.mjs';
import * as fs from 'node:fs';
import * as p from 'node:path';
import * as os from 'node:os';
import { spawn, spawnSync } from 'node:child_process';
import { createHmac } from 'node:crypto';
import { once } from 'node:events';
import { fileURLToPath } from 'node:url';
import {
  hash,
  json,
  writeJSON,
  run,
  must,
  inventory,
  inventoryFile,
  extract
} from './package-lib.mjs';
import { checkDependencySupply } from './package-delivery.mjs';
import { checkBinaries } from './package-platform.mjs';
import { checkPackagedBuild } from './package-build.mjs';
import {seedOfflineModels} from './fixtures/models.mjs';
import { checkManifestProfile, deliveryPlan, extensionNames, packageName, readDeliveryPolicy } from './package-profiles.mjs';
// Exercise the extracted executable, not cmd/teamx or a test-process helper.
// No platform credentials, network or sandbox configuration are required.
function checkCommandEntrypoints(bundle, temp) {
  if (process.platform !== 'linux') return;
  const directory = fs.mkdtempSync(p.join(temp, 'command-entry-'));
  try {
    const binary = p.join(bundle, 'bin/teamx');
    const invoke = (mode, launch) => {
      const config = p.join(directory, 'config.json');
      const receipt = p.join(directory, 'receipt.json');
      fs.writeFileSync(config, JSON.stringify(launch), { mode: 0o600 });
      const input = fs.openSync(config, 'r'), output = fs.openSync(receipt, 'w', 0o600);
      try {
        const child = mode === 'child';
        const result = spawnSync(binary, ['__teamx_command_' + mode], {
          cwd: directory, env: { PATH: '/usr/bin:/bin', LANG: 'C.UTF-8' },
          stdio: ['ignore', 'pipe', 'pipe', child ? output : input, child ? input : output, 'pipe'],
          encoding: 'utf8', timeout: 10000, killSignal: 'SIGKILL'
        });
        must(!result.error && result.status === 0, `Command ${mode} entry failed: ${result.error || result.stderr}`);
        if (!child) must(result.output[5] === '\u0001', 'Command host did not signal readiness');
        return { result, receipt: JSON.parse(fs.readFileSync(receipt, 'utf8')) };
      } finally { fs.closeSync(input); fs.closeSync(output); }
    };
    const key = 'offline-entry-smoke';
    const child = invoke('child', { Executable: '/bin/sh', Args: ['-c', 'printf TEAMX_COMMAND_CHILD; exit 7'], ReceiptKey: key });
    must(child.result.stdout === 'TEAMX_COMMAND_CHILD', 'Command child did not execute workload');
    const status = JSON.parse(child.receipt.data);
    must(status.exit_code === 7 && !status.failure &&
      child.receipt.mac === createHmac('sha256', key).update(child.receipt.data).digest('hex'),
      'Command child exit receipt is invalid');
    const host = invoke('host', {
      Node: p.join(bundle, 'runtime/node/bin/node'), Temp: directory,
      Supervisor: "import fs from 'node:fs'; fs.writeFileSync(4, JSON.stringify({exit_code:23}));"
    });
    must(host.receipt.settled && host.receipt.exit_code === 23 && !host.receipt.failure &&
      host.receipt.pid > 0 && host.receipt.boot_id && host.receipt.start_time,
      'Command host did not return an identified settlement receipt');
  } finally { fs.rmSync(directory, { recursive: true, force: true }); }
}

const scriptRoot = p.dirname(fileURLToPath(import.meta.url));
const args = process.argv.slice(2),
  archive = p.resolve(args.shift() || '');
let reportPath;
if (args.length) {
  must(
    args.shift() === '--report' && args.length === 1,
    'Usage: package-smoke.sh ARCHIVE [--report FILE]'
  );
  reportPath = p.resolve(args.shift());
}
const temp = fs.mkdtempSync(p.join(os.tmpdir(), 'teamx archive smoke ')),
  children = new Set();
const checks = [], timings = [];
const started = performance.now();
let previousCheck = started;
console.log('Smoke: started (extracting archive and checking inventory)');
const pass = (name) => {
  checks.push(name);
  const now = performance.now();
  timings.push({ stage: name, duration_ms: Math.round(now - previousCheck) });
  previousCheck = now;
  console.log(`Smoke: ${name} (${(timings.at(-1).duration_ms / 1000).toFixed(2)}s; total ${((now - started) / 1000).toFixed(2)}s)`);
};
const pause = () => new Promise((resolve) => setTimeout(resolve, 100));
async function until(fn, description) {
  const deadline = Date.now() + 30000;
  let last;
  while (Date.now() < deadline) {
    try {
      const value = await fn();
      if (value) return value;
    } catch (e) {
      last = e;
    }
    await pause();
  }
  throw Error(`Timed out: ${description}${last ? ': ' + last.message : ''}`);
}
try {
  const archiveHash = hash(fs.readFileSync(archive));
  pass('archive digest');
  const extracted = p.join(temp, 'extracted');
  const extractedInventory = extract(archive, extracted, 0, { step: (label, fn) => {
    const result = fn();
    pass(label);
    return result;
  } });
  const entries = fs.readdirSync(extracted);
  must(entries.length === 1, 'Archive must have a single root');
  const bundle = fs.realpathSync(p.join(extracted, entries[0])),
    manifest = json(p.join(bundle, 'manifest.json'));
  must(
    manifest.target ===
      `${process.platform}-${process.arch === 'x64' ? 'amd64' : process.arch}`,
    'Archive architecture differs from native smoke host'
  );
  must(
    !fs.existsSync(p.join(bundle, '.teamx')),
    'Private runtime home in archive'
  );
  const expected = json(p.join(bundle, 'checksums.txt')),
    actual = extractedInventory.map(f => ({...f,path:f.path.slice(entries[0].length+1)})).filter((f) => f.path !== 'checksums.txt');
  must(
    JSON.stringify(actual) === JSON.stringify(expected),
    'Immutable contents/permissions/checksums differ'
  );
  checkManifestProfile(manifest);
  must(entries[0] === packageName(manifest.version, manifest.target, manifest.profile, manifest.composition),
    'Archive root/name and composition differ');
  const plan = deliveryPlan(manifest.profile, manifest.composition);
  const hasBundled = name => plan.bundled_dependencies.includes(name);
  checkDependencySupply(bundle, plan);
  checkPackagedBuild(bundle, manifest);
  checkSRTArchive(bundle, manifest, actual);
  if (manifest.execution_runtimes?.srt) pass('SRT resource digests and locked module load');
  checkBinaries(bundle, manifest.target, manifest.profile, manifest.composition);
  for (const item of actual) {
    must(
      !/(?:^|\/)(?:\.env(?:\..*)?|\.git|\.local|\.teamx)(?:\/|$)/.test(
        item.path
      ),
      `Private file: ${item.path}`
    );
  }
  for (const name of [
    'start',
    'bin/teamx',
    ...(manifest.target === 'darwin-arm64' ? ['bin/teamx-mac-control', 'bin/teamx-worktab'] : []),
    ...plan.programs.map(program => program.destination),
    'bin/dsh',
    'runtime/node/bin/node'
  ])
    must(
      (fs.statSync(p.join(bundle, name)).mode & 0o111) !== 0,
      `Not executable: ${name}`
    );
  pass('archive contents, hashes, modes and internal symlinks');
  if (process.platform === 'linux') {
    checkCommandEntrypoints(bundle, temp);
    pass('packaged command host settlement and child exit receipts');
  }
  const system = p.join(temp, 'system-tools'),
    home = p.join(temp, 'isolated-home'),
    cwd = p.join(temp, 'unrelated cwd');
  for (const dir of [system, home, cwd]) fs.mkdirSync(dir);
  for (const name of ['dirname', 'sh', 'basename', 'uname', 'sed'])
    fs.symlinkSync(name === 'sh' ? '/bin/sh' : `/usr/bin/${name}`, p.join(system, name));
  const env = {
    HOME: home,
    PATH: system,
    LANG: 'en_US.UTF-8',
    TMPDIR: temp,
    OPENAI_API_KEY: '',
    TEAMX_PACKAGING_FIXTURE_LOG: p.join(temp, 'fixture.jsonl')
  };
  const exec = (name, argv = [], options = {}) =>
    run(p.join(bundle, name), argv, { cwd, env, timeout: 30000, ...options });
  must(
    exec('bin/teamx', ['--version']).startsWith(
      `teamx ${manifest.version} commit=${manifest.source.commit} dirty=${manifest.source.dirty}`
    ),
    'TeamX build identity mismatch'
  );
  if (manifest.composition) {
    const declarations = JSON.parse(exec('bin/teamx', ['extensions', 'check']));
    const recipe = json(p.join(bundle, 'share/teamx/build/recipe.json'));
    const names = extensionNames(recipe);
    must(JSON.stringify(declarations.extensions.slice().sort()) === JSON.stringify(names), 'Extracted CLI composition mismatch');
  }
  must(
    exec('runtime/node/bin/node', ['--version']).trim() ===
      manifest.dependencies.node.expected_version,
    'Node version mismatch'
  );
  must(
    exec('bin/dsh', ['--version']).trim() ===
      manifest.dependencies.dsh.expected_version,
    'DSH version mismatch'
  );
  for (const [name, argv] of [
    ['bin/teamx', ['--help']],
    ...(plan.platforms.includes('gitlab') ? [['bin/teamx-gitlab', ['work-items', 'view', '--help']]] : []),
    ['bin/dsh', ['--help']]
  ])
    exec(name, argv);
  {
    for (const [name, dependency] of [
      ...(plan.platforms.includes('gitlab') && !hasBundled('glab') ? [['bin/teamx-gitlab', 'glab']] : []),
      ...(plan.platforms.includes('scion') && !hasBundled('scn') ? [['bin/teamx-scion', 'scn']] : [])
    ]) {
      let absent = false;
      try {
        exec(name, ['--help'], { stdio: ['ignore', 'pipe', 'pipe'] });
      } catch (e) {
        absent = e.status === 127 && String(e.stderr).includes(dependency);
      }
      must(absent, `Expected missing optional dependency guidance: ${name}`);
    }
  }
  for (const [name, argv, key] of [
    ['bin/glab', ['version'], 'glab'], ['bin/lark-cli', ['--version'], 'lark-cli'], ['bin/scn', ['--version'], 'scn'], ['bin/git', ['--version'], 'git']
  ]) {
    if (hasBundled(key)) {
      const value = exec(name, argv).trim(), dep = manifest.dependencies[key];
      must(dep && (dep.expected_version ? value === dep.expected_version : value.startsWith(dep.expected_version_prefix + ' ')), `Bundled runtime version mismatch: ${key}`);
    }
  }
  if (hasBundled('glab')) {
    exec('bin/glab', ['--help']); exec('bin/teamx-gitlab', ['--help']);
    // Shared GitLab strips host tools from PATH before probing the packaged
    // launcher. Ordinary version/help checks above cannot detect that seam.
    const restrictedPath = p.join(temp, 'restricted-glab-path');
    fs.mkdirSync(restrictedPath);
    must(
      exec('bin/glab', ['version'], { env: { ...env, PATH: restrictedPath } }).trim()
        .startsWith(manifest.dependencies.glab.expected_version_prefix + ' '),
      'Packaged glab cannot run with the shared tool PATH'
    );
    pass('packaged glab launcher with restricted PATH');
  }
  if (hasBundled('lark-cli')) exec('bin/lark-cli', ['--help']);
  if (hasBundled('scn')) {
    const restrictedPath = [p.join(bundle, 'bin'), p.join(bundle, 'runtime/node/bin')].join(p.delimiter);
    must(exec('bin/teamx-scion', ['--version'], { env: { ...env, PATH: restrictedPath } }).trim() === manifest.dependencies.scn.expected_version,
      'Packaged Scion wrapper cannot resolve its native CLI');
    exec('bin/teamx-scion', ['--help'], { env: { ...env, PATH: restrictedPath } });
    pass('packaged Scion wrapper with restricted PATH');
  }
  if (hasBundled('git')) {
    exec('bin/git', ['help', '-a']); exec('bin/git', ['lfs', 'version']);
    const gitRoot = p.join(bundle, 'runtime/git');
    let httpsHelperLoaded = false;
    try { exec('runtime/git/libexec/git-core/git-remote-https', [], { stdio: ['ignore', 'pipe', 'pipe'] }); }
    catch (error) { httpsHelperLoaded = error.status === 1 && /usage/i.test(String(error.stderr)); }
    must(httpsHelperLoaded, 'Git HTTPS helper cannot load its TLS/system libraries');
    if (fs.existsSync(p.join(gitRoot, 'libexec/git-core/git-credential-manager')))
      must(exec('bin/git', ['credential-manager', '--version']).trim().startsWith(manifest.dependencies.git.bundled_components['git-credential-manager']), 'GCM version mismatch');
    must(exec('bin/git', ['--exec-path']).trim() === p.join(gitRoot, 'libexec/git-core'), 'Git exec-path did not relocate');
    const repo = p.join(temp, 'offline git repository');
    exec('bin/git', ['init', '--quiet', repo]);
    must(fs.existsSync(p.join(repo, '.git/hooks/pre-commit.sample')), 'Git templates did not relocate');
    must(exec('bin/git', ['-C', repo, 'hash-object', '--stdin']).trim() === 'e69de29bb2d1d6434b8b29ae775ad8c2e48c5391', 'Git object helper failed');
    const material = json(p.join(bundle, 'THIRD_PARTY_NOTICES/git-materials.json'));
    must(material.source_tree_sha256 === hash(JSON.stringify(inventory(p.join(bundle, 'THIRD_PARTY_NOTICES/git-source')))), 'Git source material digest mismatch');
    pass('Git helpers/templates and corresponding source without host Git');
  }
  pass('declared CLI versions/help without host tools');
  exec('runtime/node/bin/node', [
    p.join(scriptRoot, 'check-dsh-native.mjs'),
    p.join(bundle, 'runtime/dsh')
  ]);
  pass(
    'bundled runtime versions and CLI help without host Go/Node/platform CLIs'
  );
  const start = p.join(bundle, 'start');
  const portable = p.join(home, '.teamx'), config = p.join(portable, 'config.toml');
  async function launch(homeArg = []) {
    const child = spawn(start, [...homeArg, '--listen', '127.0.0.1:0'], {
      cwd,
      env,
      stdio: ['ignore', 'pipe', 'pipe']
    });
    children.add(child);
    let output = '',
      errors = '';
    child.stdout.on('data', (b) => (output += b));
    child.stderr.on('data', (b) => (errors += b));
    const exited = once(child, 'exit');
    const info = await until(() => {
      for (const line of output.split('\n')) {
        try {
          const obj = JSON.parse(line);
          if (obj.endpoint) return obj;
        } catch {}
      }
      if (child.exitCode !== null) throw Error(`Service exited: ${errors}\n${output}`);
    }, 'service readiness');
    const homeIndex = homeArg.indexOf('--home');
    const accessHome = homeIndex < 0 ? portable : homeArg[homeIndex + 1];
    const tokenFile = p.join(accessHome, 'auth/admin-token');
    const token = fs.existsSync(tokenFile) ? fs.readFileSync(tokenFile, 'utf8').trim() : '';
    const session = await fetch(info.endpoint + '/v1/access/session', {headers: token ? {Authorization: `Bearer ${token}`} : {Origin: info.endpoint}});
    must(session.ok, 'Authenticated session unavailable');
    const {operator} = await session.json();
    return { child, info, exited, token, operator, errors: () => errors };
  }
  async function stop(service, signal = 'SIGTERM') {
    service.child.kill(signal);
    const result = await Promise.race([
      service.exited,
      new Promise((_, reject) => {
        const timer = setTimeout(
          () => reject(Error('Service shutdown timeout')),
          35000
        );
        timer.unref();
      })
    ]);
    children.delete(service.child);
    must(result[0] === 0, `Shutdown failed: ${service.errors()}`);
    await until(async () => {
      try {
        await fetch(service.info.endpoint + '/v1/rooms', {
          signal: AbortSignal.timeout(300)
        });
        return false;
      } catch {
        return true;
      }
    }, 'port release');
  }
  const request = async (service, path, body) => {
    const deadline = Date.now() + 30000;
    for (;;) {
      const response = await fetch(service.info.endpoint + path, {
        method: body ? 'POST' : 'GET',
        headers: {'Content-Type': 'application/json', ...(service.token ? {Authorization: `Bearer ${service.token}`} : {Origin: service.info.endpoint})},
        ...(body
          ? {
              body: JSON.stringify(body)
            }
          : {}),
        signal: AbortSignal.timeout(3000)
      });
      const text = await response.text();
      // Catalog recovery reports busy before mutation. Keep the same operation
      // ID on create/open; never retry transport failures or unknown outcomes.
      const catalogOperation = !body && path === '/v1/rooms' ||
        path === '/v1/rooms/create' && body?.create_id ||
        path === '/v1/rooms/open' && body?.open_id;
      if (catalogOperation && response.status === 409 &&
          JSON.parse(text).code === 'busy' && Date.now() < deadline) {
        await pause();
        continue;
      }
      must(response.ok, `HTTP ${path}: ${response.status}: ${text}`);
      return path === '/' ? text : JSON.parse(text);
    }
  };
  let service = await launch();
  must(service.info.status === 'setup_required', 'Fresh direct start must offer web setup');
  const setup = await request(service, '/v1/setup');
  must(setup.writable, 'Fresh web setup unavailable');
  const routed = manifest.composition?.entries.includes(readDeliveryPolicy().model_routing_entries['opencsg-auto']) ?? false;
  must(routed === !!setup.model_routing && (!routed || setup.model_routing.model_id === 'auto'),
    'First-use model routing differs from packaged composition');
  let locked = false;
  try {exec('start', ['--listen','127.0.0.1:0'], {stdio:['ignore','pipe','pipe']});}
  catch(e) {locked = String(e.stderr).includes('state directory already in use');}
  must(locked, 'Concurrent first start was not refused');
  await stop(service);
  // Portable local homes may deliberately default to login disabled. Exercise
  // that first-use path above, then explicitly opt in for the token checks.
  if (!service.token) exec('bin/teamx', ['access', 'init', '--config', config]);
  const initialized = fs.readFileSync(config,'utf8'), tokenBefore = fs.readFileSync(p.join(portable,'auth/admin-token'),'utf8');
  const template = p.join(portable,'teams/bookstore-night/prompts/alan.md');
  fs.appendFileSync(template,'\nuser change\n'); const changed = fs.readFileSync(template,'utf8');
  exec('start',['init']); exec('start',['init','--non-interactive']);
  must(fs.readFileSync(config,'utf8')===initialized && fs.readFileSync(template,'utf8')===changed && fs.readFileSync(p.join(portable,'auth/admin-token'),'utf8')===tokenBefore,'Repeated init replaced user files or identity');
  const tokenFile = p.join(portable,'auth/admin-token');
  fs.renameSync(tokenFile,tokenFile+'.retained');
  let lostTokenBlocked=false;
  try{exec('start',['--listen','127.0.0.1:0'],{stdio:['ignore','pipe','pipe']});}catch{lostTokenBlocked=!fs.existsSync(tokenFile);}
  fs.renameSync(tokenFile+'.retained',tokenFile);
  must(lostTokenBlocked,'Lost historical token was silently reissued');
  seedOfflineModels(portable,p.join(bundle,'bin/dsh'),manifest.dependencies.dsh.version);
  const doctor = JSON.parse(exec('start',['doctor']));
  must(doctor.ready,'Configured offline smoke home must pass local diagnostics');
  for (const name of ['glab', 'lark-cli', 'scn', 'git']) {
    const check = doctor.checks.find(c => c.name === name);
    const selected = name === 'git' || plan.bundled_dependencies.includes(name) || plan.host_dependencies.includes(name);
    if (!selected) must(!check, `Doctor probed unselected dependency: ${name}`);
    else must(check && check.required === hasBundled(name) && check.status === (hasBundled(name) ? 'ok' : 'missing'), `Doctor capability differs: ${name}`);
  }
  pass('direct first start, optional init, concurrent ownership, lost token and file/identity preservation');
  service = await launch();
  await checkLoginAssets(service.info.endpoint);
  pass('anonymous login assets and transitive dependencies');
  const catalog = await request(service, '/v1/rooms');
  must(
    catalog.teams
      .map((t) => t.id)
      .sort()
      .join() === manifest.teams.slice().sort().join(),
    'Not all templates load'
  );
  must((await request(service, '/')).includes('<html'), 'Homepage unavailable');
  // Same home cannot serve through a second launcher, even before port binding.
  locked = false;
  try {
    exec('start', [], { stdio: ['ignore', 'pipe', 'pipe'], timeout: 30000 });
  } catch (e) {
    locked = String(e.stderr).includes('state directory already in use');
  }
  must(locked, 'Second home owner was not refused');
  const room = await request(service, '/v1/rooms/create', {
    service_epoch: catalog.service_epoch,
    caller: { kind: 'human', id: service.operator },
    team_id: 'takeout-dinner',
    create_id: 'packaging-smoke'
  });
  await stop(service, 'SIGINT');
  service = await launch();
  must(
    (await request(service, '/v1/rooms')).rooms.some(
      (r) => r.room_id === room.room_id
    ),
    'Room lost after restart'
  );
  await stop(service);
  pass(
    'HTTP homepage, all teams, Room creation, home lock, SIGINT/SIGTERM and persistence'
  );
  // A separate explicit home exercises ACP with a fixed fixture. The real bundled
  // DSH already passed version/help checks above; this is not model acceptance.
  const external = p.join(temp, 'external home');
  exec('start', ['init', '--non-interactive', '--home', external]);
  const fixture = p.join(temp, 'fixture');
  fs.mkdirSync(fixture);
  fs.copyFileSync(
    p.join(scriptRoot, 'fixtures/acp.mjs'),
    p.join(fixture, 'acp.mjs')
  );
  const quote = (s) => "'" + s.replaceAll("'", "'\\''") + "'";
  const fixtureBin = p.join(fixture, 'dsh');
  fs.writeFileSync(
    fixtureBin,
    `#!/bin/sh\nif [ "\${1:-}" = --version ]; then echo ${manifest.dependencies.dsh.version}; exit 0; fi\nexec ${quote(p.join(bundle, 'runtime/node/bin/node'))} ${quote(p.join(fixture, 'acp.mjs'))} "$@"\n`,
    { mode: 0o755 }
  );
  seedOfflineModels(external, fixtureBin, manifest.dependencies.dsh.version);
  // Explicit home must run with a read-only bundle, including first init.
  fs.rmSync(external, { recursive: true });
  // This phase only needs current permission bits, not another SHA-256 pass
  // over every runtime byte. Include any files created by earlier probes and
  // retain link containment checks before making the whole bundle read-only.
  const modes = [];
  const collectModes = (dir) => {
    modes.push([dir, fs.statSync(dir).mode & 0o777]);
    for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
      const file = p.join(dir, entry.name);
      if (entry.isDirectory()) collectModes(file);
      else if (entry.isSymbolicLink()) inventoryFile(bundle, p.relative(bundle, file));
      else {
        must(entry.isFile(), `Unsupported asset: ${file}`);
        modes.push([file, fs.statSync(file).mode & 0o777]);
      }
    }
  };
  collectModes(bundle);
  for (const [file, mode] of modes) fs.chmodSync(file, mode & ~0o222);
  try {
    // Choose custom roots before first Space registration. Changing data_dir
    // on an already registered home must remain a startup error.
    exec('start', ['init', '--non-interactive', '--home', external]);
    const externalConfig = p.join(external, 'config.toml');
    fs.writeFileSync(
      externalConfig,
      fs
        .readFileSync(externalConfig, 'utf8')
        .replace("data_dir = './data'", "data_dir = '.'")
    );
    service = await launch(['--home',external]);
    must(service.info.status === 'setup_required','Read-only bundle first start did not reach web setup');
    const identityFile = p.join(external, 'personal-space-registration.json');
    const identityBefore = fs.readFileSync(identityFile, 'utf8');
    await stop(service);
    if (!service.token) exec('bin/teamx', ['access', 'init', '--config', p.join(external, 'config.toml')]);
    seedOfflineModels(external, fixtureBin, manifest.dependencies.dsh.version);
    service = await launch(['--home', external]);
    const cat = await request(service, '/v1/rooms');
    const created = await request(service, '/v1/rooms/create', {
      service_epoch: cat.service_epoch,
      caller: { kind: 'human', id: service.operator },
      team_id: 'takeout-dinner',
      create_id: 'fixture'
    });
    await request(service, '/v1/rooms/open', {
      service_epoch: cat.service_epoch,
      caller: { kind: 'human', id: service.operator },
      room_id: created.room_id,
      room_instance: created.room_instance,
      open_id: 'fixture'
    });
    await until(async () => {
      const rooms = await request(service, '/v1/rooms');
      return rooms.rooms.some(
        (r) => r.room_id === created.room_id && r.service
      );
    }, 'fixture Room open');
    exec('bin/teamx', [
      'send',
      created.room_id,
      '--token-file', p.join(external,'auth/admin-token'),
      '--endpoint',
      service.info.endpoint,
      '--id',
      'packaging-fixture-turn',
      '--text',
      'Offline packaging fixture turn'
    ]);
    await until(
      () =>
        fs.existsSync(env.TEAMX_PACKAGING_FIXTURE_LOG) &&
        fs
          .readFileSync(env.TEAMX_PACKAGING_FIXTURE_LOG, 'utf8')
          .includes('session/prompt'),
      'ACP fixture prompt'
    );
    await stop(service);
    const events = fs
      .readFileSync(env.TEAMX_PACKAGING_FIXTURE_LOG, 'utf8')
      .trim()
      .split('\n')
      .map(JSON.parse);
    must(
      events.some((e) => e.method === 'session/close'),
      'ACP close not observed'
    );
    for (const pid of new Set(events.map((e) => e.pid)))
      must(
        (() => {
          try {
            process.kill(pid, 0);
            return false;
          } catch {
            return true;
          }
        })(),
        'Fixture process leaked'
      );
    service = await launch(['--home', external]);
    const restoredCatalog = await request(service, '/v1/rooms');
    await request(service, '/v1/rooms/open', {
      service_epoch: restoredCatalog.service_epoch, caller: {kind: 'human', id: service.operator},
      room_id: created.room_id, room_instance: created.room_instance, open_id: 'fixture-history'
    });
    let restoredRoom;
    await until(async () => {
      restoredRoom = (await request(service, '/v1/rooms')).rooms.find(r => r.room_id === created.room_id && r.service);
      return restoredRoom;
    }, 'restored fixture Room');
    const history = await request(service, '/v1/read', {
      ...restoredRoom.service, caller: {kind: 'human', id: service.operator}, mode: 'latest', latest: 100
    });
    must(history.messages.some(message => message.text === 'Offline packaging fixture turn'), 'Human input/history lost after restart');
    await stop(service);
    must(fs.readFileSync(identityFile, 'utf8') === identityBefore, 'External home identity or registered roots changed');
  } finally {
    for (const [file, mode] of modes) fs.chmodSync(file, mode);
  }
  pass(
    'explicit home, read-only bundle, fixed ACP fixture prompt/close, input/history recovery and process cleanup'
  );
  const report = {
    schema_version: 1,
    status: 'passed',
    smoke_level: 'full',
    archive_sha256: archiveHash,
    target: manifest.target,
    profile: manifest.profile,
    composition: manifest.composition,
    source_commit: manifest.source.commit,
    environment: { os_release: os.release(), process_arch: process.arch, machine: os.machine(), platform: process.platform },
    checks,
    timings,
    duration_ms: Math.round(performance.now() - started),
    srt_execution: manifest.execution_runtimes?.srt ? 'not_run' : 'not_selected',
    real_dsh_acp: 'not_run',
    real_platforms: 'not_run',
    browser: 'not_run',
    smoke_sha256: hash(fs.readFileSync(fileURLToPath(import.meta.url))),
    srt_check_sha256: hash(fs.readFileSync(p.join(scriptRoot, 'package-srt.mjs'))),
    native_check_sha256: hash(
      fs.readFileSync(p.join(scriptRoot, 'check-dsh-native.mjs'))
    ),
    fixture: 'scripts/fixtures/acp.mjs',
    fixture_sha256: hash(
      fs.readFileSync(p.join(scriptRoot, 'fixtures/acp.mjs'))
    )
  };
  if (reportPath) writeJSON(reportPath, report);
} catch (error) {
  console.error(`Smoke failed: ${error.message}`);
  process.exitCode = 1;
} finally {
  for (const child of children) {
    const exited =
      child.exitCode === null && child.signalCode === null
        ? once(child, 'exit')
        : Promise.resolve();
    child.kill('SIGKILL');
    await exited;
  }
  fs.rmSync(temp, { recursive: true, force: true });
}
