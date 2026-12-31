#!/usr/bin/env node
// Explicit, bounded L0 acceptance. Run with a Node version supported by DSH.
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import {createHash} from 'node:crypto';
import {createRequire} from 'node:module';
import {fileURLToPath, pathToFileURL} from 'node:url';
import {spawn, spawnSync} from 'node:child_process';

process.umask(0o077);
const here = path.dirname(fileURLToPath(import.meta.url));
const root = path.resolve(here, '../..');
assert.equal(process.argv.length, 3, 'run.mjs NEW_OUTPUT_DIRECTORY');
const output = path.resolve(process.argv[2]);
fs.mkdirSync(output, {mode: 0o700}); // Never reuse a profile or evidence directory.
const hash = value => createHash('sha256').update(value).digest('hex');
const save = (name, value) => fs.writeFileSync(path.join(output, name), JSON.stringify(value, null, 2) + '\n');
const report = {status: 'failed', real_model: false, production_changes: false, node: process.version, platform: process.platform, arch: process.arch};
// Do not pass model credentials, TeamX homes, proxy settings or profile overrides.
const cleanEnv = {PATH: process.env.PATH, HOME: path.join(output, 'supervisor-home'), TMPDIR: path.join(output, 'tmp')};
fs.mkdirSync(cleanEnv.HOME); fs.mkdirSync(cleanEnv.TMPDIR);
function run(name, command, args, options = {}) {
  const result = spawnSync(command, args, {cwd: root, env: cleanEnv, encoding: 'utf8', timeout: 120_000, maxBuffer: 4 << 20, ...options});
  fs.writeFileSync(path.join(output, name + '.log'), (result.stdout ?? '') + (result.stderr ?? ''));
  assert.equal(result.status, 0, `${name} failed; see ${path.join(output, name + '.log')}: ${result.error ?? ''}`);
  return result.stdout;
}
try {
  const require = createRequire(import.meta.url);
  const cliPackage = require.resolve('@deepseek-ai/dsh/package.json');
  const cli = JSON.parse(fs.readFileSync(cliPackage));
  assert.equal(cli.version, JSON.parse(fs.readFileSync(path.join(here, 'package.json'))).dependencies['@deepseek-ai/dsh'], 'L0 target differs from fixture lock');
  const semver = require('semver');
  assert.ok(semver.satisfies(process.version, cli.engines.node), `DSH requires Node ${cli.engines.node}`);
  const entry = path.join(path.dirname(cliPackage), cli.bin.dsh);
  const runtimeRequire = createRequire(entry);
  const llmPath = fs.realpathSync(runtimeRequire.resolve('@deepseek-ai/dsh-llm'));
  assert.ok(llmPath.startsWith(fs.realpathSync(path.join(here, 'node_modules')) + path.sep), 'Public dependency escaped explicit installation');
  const llmModule = pathToFileURL(llmPath).href;
  report.dsh_version = cli.version;
  report.dsh_entry_sha256 = hash(fs.readFileSync(entry));
  report.npm_lock_sha256 = hash(fs.readFileSync(path.join(here, 'package-lock.json')));
  report.node_sha256 = hash(fs.readFileSync(process.execPath));
  report.sources = Object.fromEntries(['hook_probe.mjs', 'control_probe.mjs', 'run.mjs'].map(name => [name, hash(fs.readFileSync(path.join(here, name)))]));
  report.sources['internal/agent/dsh/running_input_runtime_test.go'] = hash(fs.readFileSync(path.join(root, 'internal/agent/dsh/running_input_runtime_test.go')));
  // Keep the native test's absolute evidence outside Go's temporary directories.
  // Use a separate build cache, while preserving the user's normal module cache.
  const goEnv = {...cleanEnv, GOPATH: process.env.GOPATH ?? path.join(process.env.HOME, 'go'), GOCACHE: path.join(output, 'go-cache'),
    TEAMX_RUNNING_INPUT_PROBE: '1', TEAMX_RUNNING_INPUT_OUTPUT: path.join(output, 'native'),
    TEAMX_DSH_BINARY_PATH: process.execPath, TEAMX_DSH_BINARY_ARGS: JSON.stringify([entry]),
    TEAMX_RUNNING_INPUT_PLUGIN: path.join(here, 'hook_probe.mjs'), TEAMX_RUNNING_INPUT_LLM_MODULE: llmModule};
  run('native', 'go', ['test', '-tags=e2e', './internal/agent/dsh', '-run=^TestRunningInputInstalledRuntime$', '-count=1', '-v', '-timeout=90s'], {env: goEnv, timeout: 180_000});
  report.native = JSON.parse(fs.readFileSync(path.join(output, 'native/report.json')));
  assert.equal(report.native.status, 'passed');

  // Minimal filesystem probe only, not a second ACP or full Linux matrix.
  const state = path.join(output, 'srt-state'), control = path.join(state, 'control');
  fs.mkdirSync(control, {recursive: true});
  const plugin = path.join(state, 'input_bridge.mjs');
  const probe = path.join(state, 'probe.mjs');
  fs.copyFileSync(path.join(here, 'hook_probe.mjs'), plugin);
  fs.copyFileSync(path.join(here, 'control_probe.mjs'), probe);
  fs.writeFileSync(path.join(state, 'backend.json'), '{"private":"must-not-read"}');
  function publish(session) {
    // Directory permission, rather than an individual read grant pinned to inode.
    const pending = path.join(control, '.runtime-session.pending');
    fs.writeFileSync(pending, JSON.stringify({version: 1, session_id: session}));
    fs.renameSync(pending, path.join(control, 'runtime-session.json'));
    const binding = path.join(control, '.input-execution.pending');
    fs.writeFileSync(binding, JSON.stringify({token: 'synthetic-only', live_input: {version: 1, start_seq: session === 'root-session-1' ? '128' : '130'}}));
    fs.renameSync(binding, path.join(control, 'input-execution.json'));
  }
  const srtPackage = require.resolve('@anthropic-ai/sandbox-runtime/package.json');
  const srt = JSON.parse(fs.readFileSync(srtPackage));
  const srtEntry = path.join(path.dirname(srtPackage), srt.bin.srt);
  assert.ok(['darwin', 'linux'].includes(process.platform), 'SRT probe requires macOS or Linux');
  const systemRead = process.platform === 'darwin'
    ? ['/usr', '/bin', '/sbin', '/System/Library', '/dev', '/private/etc']
    : ['/usr', '/bin', '/sbin', '/lib', '/lib64', '/dev', '/proc', '/etc/ssl/certs', '/etc/alternatives', '/etc/ld.so.cache', '/etc/hosts', '/etc/resolv.conf', '/etc/protocols', '/etc/services', '/etc/nsswitch.conf'];
  const settings = {network: {allowedDomains: [], deniedDomains: [], strictAllowlist: true, allowAllUnixSockets: false, allowLocalBinding: false},
    filesystem: {denyRead: ['/'],
      allowRead: [...systemRead, process.execPath, path.join(here, 'node_modules'), control, plugin, probe],
      allowWrite: [], denyWrite: [state]}};
  const settingsPath = path.join(output, 'srt-policy.json');
  save('srt-policy.json', settings);
  const srtEnv = {...cleanEnv, HOME: path.join(output, 'srt-home')};
  fs.mkdirSync(srtEnv.HOME);
  publish('root-session-1');
  const srtResult = await new Promise((resolve, reject) => {
    const child = spawn(process.execPath, [srtEntry, '--settings', settingsPath, '--', process.execPath, probe, control, llmModule, plugin], {cwd: root, env: srtEnv, stdio: ['pipe', 'pipe', 'pipe']});
    let stdout = '', stderr = '', replaced = false, failure;
    const timer = setTimeout(() => { failure = new Error('SRT probe timed out'); child.kill('SIGTERM'); }, 25_000);
    // SRT owns a process group and escalates to SIGKILL within its grace period.
    child.stdout.on('data', data => {
      stdout += data;
      if (!replaced && stdout.includes('"phase":"ready-for-replace"')) {
        replaced = true;
        try {
          publish('root-session-2');
          child.stdin.end('replaced\n');
        } catch (error) { failure = error; child.kill('SIGTERM'); }
      }
    });
    child.stderr.on('data', data => { stderr += data; });
    child.stdin.on('error', () => {}); // Exit evidence below owns early failure.
    child.on('error', error => { clearTimeout(timer); reject(error); });
    child.on('close', code => {
      clearTimeout(timer);
      fs.writeFileSync(path.join(output, 'srt.log'), stdout + stderr);
      try {
        if (failure) throw failure;
        assert.equal(code, 0, 'SRT failed; inspect srt.log');
        assert.ok(replaced, 'Probe did not reach replacement barrier');
        const result = JSON.parse(stdout.trim().split('\n').at(-1));
        assert.equal(result.status, 'passed');
        assert.equal(result.atomic_replace_same_process, true);
        resolve(result);
      } catch (error) { reject(error); }
    });
  });
  // The host owns these files; remove them only after the sandbox has settled.
  for (const name of ['runtime-session.json', 'input-execution.json']) fs.unlinkSync(path.join(control, name));
  report.srt = {status: 'passed', version: srt.version, ...srtResult, scope: 'control metadata and public dependency paths only'};
  report.status = 'passed';
} catch (error) {
  report.error = error.message;
  process.exitCode = 1;
} finally {
  save('report.json', report);
  console.log(JSON.stringify({status: report.status, report: path.join(output, 'report.json'), error: report.error}));
}
