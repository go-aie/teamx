import * as fs from 'node:fs';
import * as p from 'node:path';
import { fileURLToPath } from 'node:url';
import { hash, json, must, run, writeJSON } from './package-lib.mjs';
import { assertNative } from './package-ci.mjs';
import { assertReleaseSource, releaseBatch } from './package-release-source.mjs';
import { workerTargets, workerProtocol } from './package-worker-release.mjs';
import { compressArchive } from './package-archive.mjs';

process.chdir(fileURLToPath(new URL('..', import.meta.url)));
const targets = ['darwin-arm64', 'linux-amd64', 'linux-arm64', 'windows-amd64', 'darwin-amd64', 'windows-arm64'];
const [selection = 'all', output = 'dist/worker', releaseVersion] = process.argv.slice(2);
if (selection === 'matrix') {
  const tools = json('packaging/dependencies.lock.json').build_tools;
  console.log('targets=' + JSON.stringify(targets));
  console.log('go_version=' + tools.go.version);
  console.log('node_version=' + tools.node);
  process.exit(0);
}
must(selection === 'all' || targets.includes(selection), 'Expected all, matrix or a Worker target');
if (releaseVersion) {
  must(workerTargets.includes(selection), 'Unsupported Worker release target');
  assertNative(selection);
  assertReleaseSource(process.cwd(), releaseVersion);
}
const commit = run('git', ['rev-parse', 'HEAD']).trim();
const dirty = !!run('git', ['status', '--porcelain']).trim();
const version = releaseVersion || 'dev-' + commit.slice(0, 12) + (dirty ? '-dirty' : '');
const protocol = workerProtocol(process.cwd());
const dest = p.resolve(output);
fs.mkdirSync(dest, { recursive: true });
for (const target of selection === 'all' ? targets : [selection]) {
  const [GOOS, GOARCH] = target.split('-');
  const env = { ...process.env, GOOS, GOARCH, CGO_ENABLED: '0', GOWORK: 'off' };
  const pkg = './cmd/teamx-worker';
  const deps = run('go', ['list', '-deps', pkg], { env });
  must(!/^github\.com\/go-aie\/teamx\/(internal\/(room|web|app|platform|agent\/dsh|collaboration\/workerlink\/server)|builtin\/(platforms|agents\/dsh))(\/|$)/m.test(deps), 'Server dependency in ' + target);
  const stem = 'teamx-worker-' + target;
  const windows = GOOS === 'windows';
  const name = stem + (windows ? '.zip' : '.tar.gz');
  const tmp = fs.mkdtempSync(p.join(dest, '.build-'));
  try {
    const dir = p.join(tmp, stem), archive = p.join(tmp, name);
    fs.mkdirSync(dir);
    const binary = p.join(dir, windows ? 'teamx-worker.exe' : 'teamx-worker');
    run('go', ['build', '-trimpath', '-ldflags', '-X main.version=' + version, '-o', binary, pkg], { env });
    const codex = GOOS === 'darwin' || GOOS === 'linux';
    const execution = releaseVersion
      ? 'Codex with ChatGPT login' + (GOOS === 'linux' ? ' (Linux preview, end-to-end acceptance pending)' : '')
      : codex ? 'Codex / gpt-6.1-sol, acceptance pending' : 'Inspection only. Codex execution disabled.';
    writeJSON(p.join(dir, 'manifest.json'), { version, commit, dirty, target, protocol, binary_sha256: hash(fs.readFileSync(binary)),
      channel: releaseVersion ? 'release' : 'candidate', build: releaseVersion ? releaseBatch() : undefined,
      verified_combinations: [], execution });
    fs.writeFileSync(p.join(dir, 'README.txt'), [
      'TeamX Worker ' + version + ' / ' + target + ' / protocol ' + protocol + ' only',
      ...(releaseVersion ? [] : ['Acceptance candidate. No verified combinations for this archive.']), execution,
      'Use the connect command from TeamX Settings > Collaboration. Use HTTPS across machines or HTTP on a personal server\'s numeric loopback address.',
      ...(codex ? ['Paired devices default to 4 concurrent assignments across all Rooms. Append --max-workers N (1–31) to connect to change the limit. Keep the worker running to reconnect automatically after temporary outages.',
        'Install Codex and sign in with ChatGPT. Optional absolute path overrides are TEAMX_CODEX_BINARY (native executable) and TEAMX_CODEX_AUTH (local auth.json).',
        'Keep codex-code-mode-host beside codex from the same package. Connect and doctor check login and the sandbox without a model turn. Run ./teamx-worker doctor --full to test model access and thread resume using model quota. Keep the worker running when signing in again. Use a fresh private -state directory. Never send credentials to the server.'] : []),
      ...(GOOS === 'darwin' ? ['Codex uses manual macOS HTTP/HTTPS proxies when no proxy environment variables are set. For PAC or SOCKS-only setups, set the proxy environment explicitly.'] : []),
      ...(GOOS === 'linux' ? ['Run as a non-root user with working bubblewrap and user namespaces. Keep the native package layout.'] : []),
      'Confirm only your own pairing code and review the device before binding. Stop with Ctrl-C after settlement.', ''
    ].join('\n'));
    if (releaseVersion) fs.copyFileSync('LICENSE', p.join(dir, 'LICENSE'));
    if (windows) run('zip', ['-qr', archive, stem], { cwd: tmp });
    else await compressArchive(archive, tmp, stem);
    const check = p.join(tmp, 'unpacked');
    fs.mkdirSync(check);
    if (windows) run('unzip', ['-q', archive, '-d', check]);
    else run('tar', ['-xzf', archive, '-C', check]);
    const unpacked = p.join(check, stem);
    must(fs.readdirSync(unpacked).sort().join() === [...(releaseVersion ? ['LICENSE'] : []), 'README.txt', 'manifest.json', p.basename(binary)].join(),
      'Unexpected Worker contents');
    const executable = p.join(unpacked, p.basename(binary));
    must(hash(fs.readFileSync(executable)) === json(p.join(unpacked, 'manifest.json')).binary_sha256,
      'Worker archive digest mismatch');
    if (!windows) fs.accessSync(executable, fs.constants.X_OK);
    if (releaseVersion) {
      const info = run(executable, ['version']).trim();
      must(info === `teamx-worker ${version} ${GOOS}/${GOARCH} protocol=${protocol}`, 'Worker version mismatch');
    }
    const sha = hash(fs.readFileSync(archive));
    fs.renameSync(archive, p.join(dest, name));
    fs.writeFileSync(p.join(dest, name + '.sha256'), sha + '  ' + name + '\n');
    console.log(sha, name);
  } finally { fs.rmSync(tmp, { recursive: true, force: true }); }
}
