// R0 experiment only. No product imports, Session identity or DSH supervisor edits.
// fd 3: configuration; fd 4: private receipt. Neither is inherited by the workload.
import fs from 'node:fs';
import { spawn } from 'node:child_process';
import { lookup } from 'node:dns';
import { pathToFileURL } from 'node:url';
import { Server } from 'node:http';
const config = JSON.parse(fs.readFileSync(3, 'utf8'));
fs.closeSync(3);
let manager, child, interrupted = false;
const receipt = { stage: 'initialize', exit_code: null, signal: null, cleanup: false, connects: 0, connect_targets: [] };
// Observation only: preserve the real SRT server's listeners and return value.
// Count CONNECT at the actual SRT proxy, not the separate native control proxy.
const emit = Server.prototype.emit;
Server.prototype.emit = function(event, ...args) {
  if (event === 'connect') {
    receipt.connects++;
    receipt.connect_targets.push(args[0].url);
  }
  return Reflect.apply(emit, this, [event, ...args]);
};
for (const signal of ['SIGINT', 'SIGTERM']) process.on(signal, () => {
  interrupted = true;
  child?.kill(signal);
});
try {
  if (process.platform !== 'linux' || process.getuid() === 0 || process.versions.node !== config.nodeVersion) throw new Error('host');
  ({ SandboxManager: manager } = await import(pathToFileURL(`${config.runtime}/node_modules/@anthropic-ai/sandbox-runtime/dist/index.js`)));
  config.policy.network.resolve = (host, options, callback) => {
    if (['r0-scion.execution.invalid', 'r0-hub.execution.invalid'].includes(host)) return callback(null, [{ address: '127.0.0.1', family: 4 }]);
    return lookup(host, options, callback);
  };
  const start = performance.now();
  await manager.initialize(config.policy);
  receipt.initialize_ms = performance.now() - start;
  receipt.stage = 'wrap';
  const quote = value => `'${String(value).replaceAll("'", "'\\''")}'`;
  // env -i prevents interpreter/model/admin variables reaching the actual command.
  const proxyKeys = ['HTTP_PROXY', 'HTTPS_PROXY', 'http_proxy', 'https_proxy'];
  const proxies = proxyKeys.map(key => `${key}=${config.brokenProxy ? quote('http://127.0.0.1:1') : `"\${${key}-}"`}`).join(' ');
  const command = await manager.wrapWithSandbox(
    ['/usr/bin/env', '-i', ...config.environment].map(quote).join(' ') + ' ' + proxies + ' ' +
    [config.binary, ...config.args].map(quote).join(' '));
  receipt.wrap_ms = performance.now() - start - receipt.initialize_ms;
  if (interrupted) throw new Error('interrupted');
  receipt.stage = 'spawn';
  child = spawn(command, { shell: '/bin/bash', cwd: config.cwd, stdio: ['inherit', 'inherit', 'inherit'] });
  const status = await new Promise((resolve, reject) => {
    child.once('error', reject);
    child.once('exit', (code, signal) => resolve({ code, signal }));
  });
  receipt.exit_code = status.code;
  receipt.signal = status.signal;
  receipt.stage = 'cleanup';
  await manager.cleanupAfterCommand();
  await manager.reset();
  receipt.cleanup = true;
  receipt.stage = 'done';
  process.exitCode = interrupted || status.signal ? 130 : status.code;
} catch {
  // A receipt is distinct from business exit 1, and contains no argv or private errors.
  receipt.failure = receipt.stage;
  try { await manager?.reset(); receipt.cleanup = true; } catch {}
  process.exitCode = 125;
} finally {
  Server.prototype.emit = emit;
  fs.writeSync(4, JSON.stringify(receipt));
  fs.closeSync(4);
}
