// Disposable gRPC fixture for the pinned scn. Synthetic accounts only.
// Minimal wire contract exercised by the locked scn (see the dated R0 record).
// Empty by default. R2.1 explicitly opts into one synthetic nonempty baseline.
import fs from 'node:fs';
import http from 'node:http';
import http2 from 'node:http2';
import net from 'node:net';

const directory = process.argv[2];
const bindHost = process.argv[3] ?? '127.0.0.1';
if (!['127.0.0.1', '::1'].includes(bindHost)) throw Error('fixture must stay on loopback');
const bytes = (field, value) => {
  const data = Buffer.from(value);
  const length = []; let n = data.length;
  do { length.push((n & 127) | (n > 127 ? 128 : 0)); n >>>= 7; } while (n);
  return Buffer.concat([Buffer.from([field * 8 + 2, ...length]), data]);
};
// Canonical Scion tree encoding with a real BLAKE3 content digest. The commit
// identity is synthetic; this fixture is not a production Scion server.
const blob = Buffer.from('R2.1 fixture baseline\n');
const blobID = Buffer.from('010191e5a9f89565b670ba8c822079730538c67b88eb6ae72e0fda3363a6b1ad44c7', 'hex');
const tree = Buffer.from('02010109524541444d452e6d6401010191e5a9f89565b670ba8c822079730538c67b88eb6ae72e0fda3363a6b1ad44c716', 'hex');
const treeID = Buffer.from('0102d9773ac9712fe4ec4d4354479fc4caeae5a4d13942c305c330e5e1f2c73e1315', 'hex');
const commitID = Buffer.from('0103' + 'aa'.repeat(32), 'hex');
function fields(data) {
  let i = 0; const out = [];
  function integer() { let n = 0, shift = 0; do { const b = data[i++]; n += (b & 127) * 2 ** shift; if (!(b & 128)) return n; shift += 7; } while (i < data.length && shift < 35); throw Error('invalid fixture request'); }
  while (i < data.length) { const tag = integer(); if ((tag & 7) === 0) integer(); else if ((tag & 7) === 2) { const length = integer(); out.push([tag >>> 3, data.subarray(i, i + length)]); i += length; } else throw Error('unsupported fixture field'); }
  return out;
}
const info = bytes(1, Buffer.concat([
  bytes(1, '1.0'), bytes(3, Buffer.from([8, 100])), Buffer.from([40, 1]), bytes(6, 'r0-fixture'),
]));
const calls = [];
const sessions = new Set();
function handler(endpoint, stream, headers) {
  const method = String(headers[':path']).split('/').at(-1);
  calls.push({ endpoint, method, authenticated: headers.authorization === 'Bearer r0-synthetic-token' });
  fs.writeFileSync(`${directory}/requests.json`, JSON.stringify(calls), { mode: 0o600 });
  // Never store the request body or authorization header.
  const chunks = [];
  stream.on('data', chunk => chunks.push(chunk));
  stream.on('end', () => {
    const nonempty = fs.existsSync(`${directory}/workspace-nonempty`);
    // Opt-in R1b contention check: delay only the synthetic Review read.
    // Leave the default R0/R1a fixture unchanged and cap the delay at 7s.
    const delayFile = `${directory}/delay-reviews-ms`;
    let delay = method === 'ListReviews' && fs.existsSync(delayFile)
      ? Number(fs.readFileSync(delayFile, 'utf8')) : 0;
    if (nonempty && method === 'ResolveRef') {
      fs.writeFileSync(`${directory}/clone-started`, '1', { mode: 0o600 });
      if (fs.existsSync(`${directory}/delay-clone-ms`)) delay = Number(fs.readFileSync(`${directory}/delay-clone-ms`, 'utf8'));
    }
    if (!Number.isInteger(delay) || delay < 0 || delay > 7000) throw Error('invalid fixture delay');
    const respond = () => {
      if (stream.destroyed) return;
      let status = '0';
      let body = Buffer.alloc(0);
      let bodies;
      if (method === 'GetServerInfo') body = info;
      else if (method === 'ExchangeToken') status = '12'; // permitted native fallback to PAT
      else if (headers.authorization !== 'Bearer r0-synthetic-token') status = '16';
      else if (method === 'WhoAmI') body = bytes(1, 'r0-fixture-user');
      else if (method === 'GetRepo') body = bytes(1, Buffer.concat([bytes(1, nonempty ? 'user/fixture/repo' : 'fixture/repo'), bytes(2, 'main')]));
      else if (nonempty && method === 'ListRefs') body = bytes(1, Buffer.concat([bytes(1, 'main'), bytes(2, commitID), Buffer.from([24, 1])]));
      else if (nonempty && method === 'ResolveRef') {
        if (fs.existsSync(`${directory}/fail-clone`)) status = '13';
        else body = Buffer.concat([bytes(1, commitID), bytes(2, treeID), Buffer.from([24, 1])]);
      }
      else if (nonempty && method === 'GetObjects') {
        bodies = fields(Buffer.concat(chunks).subarray(5)).filter(([key]) => key === 2).map(([, want]) => {
          const id = fields(want).find(([key]) => key === 1)?.[1];
          const data = id?.equals(treeID) ? tree : id?.equals(blobID) ? blob : undefined;
          if (!data) throw Error('unrecognized fixture object');
          return Buffer.concat([bytes(1, id), bytes(3, data), Buffer.from([32, 1, 40, 1, 48, data.length])]);
        });
      }
      else if (method === 'ResolveRef') status = '5'; // default empty repository
      else if (!['ListRepos', 'ListReviews', 'ListRefs'].includes(method)) status = '12';
      stream.respond({ ':status': 200, 'content-type': 'application/grpc' }, { waitForTrailers: true });
      stream.on('wantTrailers', () => {
        const trailers = { 'grpc-status': status };
        if (method === 'ResolveRef' && status === '5') {
          const detail = bytes(3, Buffer.concat([
            bytes(1, 'type.googleapis.com/google.rpc.ErrorInfo'),
            bytes(2, Buffer.concat([bytes(1, 'REF_NOT_FOUND'), bytes(2, 'scion.dev')])),
          ]));
          trailers['grpc-status-details-bin'] = Buffer.concat([Buffer.from([8, 5]), detail]).toString('base64');
        }
        stream.sendTrailers(trailers);
      });
      if (status === '0') {
        for (const data of bodies ?? [body]) {
          const prefix = Buffer.alloc(5);
          prefix.writeUInt32BE(data.length, 1);
          stream.write(Buffer.concat([prefix, data]));
        }
      }
      stream.end();
    };
    if (delay) setTimeout(respond, delay);
    else respond();
  });
  stream.on('error', () => {});
}
const clear = http2.createServer();
const secure = http2.createSecureServer({ key: fs.readFileSync(`${directory}/key.pem`), cert: fs.readFileSync(`${directory}/cert.pem`) });
const hub = http2.createSecureServer({ key: fs.readFileSync(`${directory}/key.pem`), cert: fs.readFileSync(`${directory}/cert.pem`) });
for (const [endpoint, server] of [['core_http', clear], ['core_tls', secure], ['hub_tls', hub]]) {
  server.on('stream', (stream, headers) => handler(endpoint, stream, headers));
  server.on('session', session => { sessions.add(session); session.on('close', () => sessions.delete(session)); });
  server.on('sessionError', () => {});
  await new Promise(resolve => server.listen(0, bindHost, resolve));
}
let connects = 0;
const targets = [];
fs.writeFileSync(`${directory}/requests.json`, '[]', { mode: 0o600 });
fs.writeFileSync(`${directory}/proxy-count.json`, JSON.stringify({ connects, targets }), { mode: 0o600 });
const sockets = new Set();
const proxy = http.createServer((req, res) => { res.writeHead(400); res.end(); });
proxy.on('connect', (req, socket, head) => {
  connects++;
  targets.push(req.url);
  fs.writeFileSync(`${directory}/proxy-count.json`, JSON.stringify({ connects, targets }), { mode: 0o600 });
  // The fixture proxy can dial only these fixtures, never arbitrary destinations.
  const port = Number(req.url.split(':').at(-1));
  if (!['127.0.0.1', 'localhost', 'r0-scion.execution.invalid', 'r0-hub.execution.invalid'].includes(req.url.split(':')[0]) || ![clear.address().port, secure.address().port, hub.address().port].includes(port)) return socket.destroy();
  const upstream = net.connect(port, bindHost, () => {
    socket.write('HTTP/1.1 200 Connection Established\r\n\r\n');
    if (head.length) upstream.write(head);
    socket.pipe(upstream).pipe(socket);
  });
  upstream.on('error', () => socket.destroy());
  socket.on('error', () => upstream.destroy());
  for (const s of [socket, upstream]) { sockets.add(s); s.on('close', () => sockets.delete(s)); }
});
await new Promise(resolve => proxy.listen(0, '127.0.0.1', resolve));
fs.writeFileSync(`${directory}/endpoints.json`, JSON.stringify({
  http: `http://${bindHost === '::1' ? '[::1]' : bindHost}:${clear.address().port}`, https: `https://localhost:${secure.address().port}`,
  routed_https: `https://r0-scion.execution.invalid:${secure.address().port}`,
  routed_http: `http://r0-scion.execution.invalid:${clear.address().port}`,
  hub_https: `https://r0-hub.execution.invalid:${hub.address().port}`,
  proxy: `http://127.0.0.1:${proxy.address().port}`,
}), { mode: 0o600 });
for (const signal of ['SIGINT', 'SIGTERM']) process.on(signal, () => {
  for (const session of sessions) session.destroy();
  for (const socket of sockets) socket.destroy();
  for (const server of [clear, secure, hub, proxy]) server.close();
});
