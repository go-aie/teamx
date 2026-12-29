import assert from 'node:assert/strict';
import { test } from 'node:test';
import { promisify } from 'node:util';
import { initializeWeb } from './network.mjs';

test('SRT only consults the public policy for web destinations', () => {
  for (const strictAllowlist of [false, true]) {
    const policy = { network: { strictAllowlist } };
    const ask = initializeWeb({ initialize: (_, callback) => callback }, policy, new Map());
    if (strictAllowlist) {
      assert.equal(ask, undefined);
      continue;
    }
    for (const port of [80, 443]) assert.ok(ask({ host: 'docs.example', port }));
    assert.equal(ask({ host: 'docs.example', port: 8080 }), false);
    for (const host of ['localhost', 'a.localhost', 'a.execution.invalid', '127.0.0.1', '127.1', '::1', '[::1]', '10.0.0.1', '192.0.2.1']) {
      assert.equal(ask({ host, port: 443 }), false, host);
    }
  }
});

test('only callback aliases may resolve to loopback', async () => {
  const alias = 'tx-callback.execution.invalid';
  const policy = { network: { resolve: (_, answers, done) => done(null, answers) } };
  initializeWeb({ initialize() {} }, policy, new Map([[alias, '127.0.0.1']]));
  const resolve = promisify(policy.network.resolve);
  const web = { address: '192.0.2.1', family: 4 };
  assert.deepEqual(await resolve('docs.example', [web]), [web]);
  for (const address of ['127.0.0.1', '::1', '::ffff:127.0.0.1']) {
    const local = { address, family: address.includes(':') ? 6 : 4 };
    await assert.rejects(resolve('docs.example', [web, local]), { code: 'EACCES' });
    assert.deepEqual(await resolve(alias, [local]), [local]);
  }
});
