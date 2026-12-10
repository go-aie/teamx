// Command-only supervision. DSH supervision and recovery identity stay separate.
// Host config fd 3 and receipt fd 4 never enter the sandbox.
import fs from 'node:fs';
import net from 'node:net';
import { spawn } from 'node:child_process';
import { pathToFileURL } from 'node:url';
import { randomBytes, createHmac, timingSafeEqual } from 'node:crypto';

const config = JSON.parse(fs.readFileSync(3, 'utf8'));
fs.closeSync(3);
let manager, child, interrupted = false;
let result = { exit_code: -1, failure: 'initialize' };
for (const signal of ['SIGTERM', 'SIGINT']) process.on(signal, () => {
  interrupted = true;
  child?.kill(signal);
});
try {
  if (process.platform !== 'linux' || process.getuid() === 0 || !['24.22.2', '26.13.1'].includes(process.versions.node)) throw Error('host');
  ({ SandboxManager: manager } = await import(pathToFileURL(`${config.Runtime}/node_modules/@anthropic-ai/sandbox-runtime/dist/index.js`)));
  await manager.initialize(config.Policy);
  const deps = manager.checkDependencies(config.Policy.ripgrep);
  if (deps.errors?.length || deps.warnings?.length || interrupted) throw Error('dependencies');
  const quote = value => `'${String(value).replaceAll("'", "'\\''")}'`;
  const proxies = ['HTTP_PROXY', 'HTTPS_PROXY', 'http_proxy', 'https_proxy'].map(key => `${key}="\${${key}-}"`).join(' ');
  // exec removes the sandbox shell, so it cannot retain a copy of the private
  // child status FD visible to the workload through /proc/<parent>/fd.
  const command = await manager.wrapWithSandbox('exec ' + ['/usr/bin/env', '-i', ...config.Environment].map(quote).join(' ') +
    ' ' + proxies + ' ' + [config.Helper, '__teamx_command_child'].map(quote).join(' '));
  if (interrupted) throw Error('interrupted');
  result.failure = 'spawn';
  child = spawn(command, { shell: '/bin/bash', cwd: config.Directory, stdio: ['inherit', 'inherit', 'inherit', 'pipe', 'pipe'] });
  child.stdio[4].on('error', () => {});
  const key = randomBytes(32).toString('hex');
  child.stdio[4].end(JSON.stringify({ ...config, ReceiptKey: key }));
  let receipt = '', overflow = false;
  child.stdio[3].on('data', data => {
    if (receipt.length + data.length > 4096) { overflow = true; child.kill('SIGKILL'); }
    else receipt += data;
  });
  await new Promise((resolve, reject) => { child.once('error', reject); child.once('close', resolve); });
  if (overflow) throw Error('receipt');
  const signed = JSON.parse(receipt);
  const expected = createHmac('sha256', key).update(signed.data).digest();
  const received = Buffer.from(signed.mac, 'hex');
  if (received.length !== expected.length || !timingSafeEqual(received, expected)) throw Error('receipt authentication');
  result = JSON.parse(signed.data);
  if (!Number.isInteger(result.exit_code) || result.exit_code < -1 || result.exit_code > 255 ||
      (result.signal && !/^[1-9][0-9]?$/.test(result.signal))) throw Error('status');
  // The pinned runtime logs unexpected bridge exits without failing the
  // command. A dead local relay must not be reported as a platform exit (or
  // success). Inspect only its private local sockets, never the remote origin.
  const bridges = [...new Set([manager.getLinuxHttpSocketPath(), manager.getLinuxSocksSocketPath()])];
  if (bridges.some(path => !path)) throw Error('network bridge');
  for (const path of bridges) await new Promise((resolve, reject) => {
    let connected = false;
    const socket = net.createConnection(path);
    socket.once('connect', () => { connected = true; socket.destroy(); });
    socket.once('error', reject);
    socket.once('close', () => { if (connected) resolve(); });
    socket.setTimeout(1000, () => socket.destroy(Error('network bridge')));
  });
  await manager.cleanupAfterCommand();
  await manager.reset();
} catch {
  result = { exit_code: -1, failure: 'sandbox_supervision' };
  try { await manager?.reset(); } catch {}
} finally {
  fs.writeSync(4, JSON.stringify(result));
  fs.closeSync(4);
}
