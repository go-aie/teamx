import { test } from 'node:test';
import assert from 'node:assert/strict';
import dns from 'node:dns/promises';
import timers from 'node:timers/promises';
import action from '../.github/actions/artifact-dns/index.cjs';

const endpoint = { ACTIONS_RESULTS_URL: 'https://artifact.invalid/private?token=not-for-logs' };
function fixture(t, errors = []) {
  const lookedUp = [], waits = [], logs = [];
  t.mock.method(dns, 'lookup', async host => {
    lookedUp.push(host);
    if (errors.length) throw Object.assign(new Error(endpoint.ACTIONS_RESULTS_URL), { code: errors.shift() });
    return { address: '127.0.0.1', family: 4 };
  });
  t.mock.method(timers, 'setTimeout', async duration => { waits.push(duration); });
  t.mock.method(Math, 'random', () => 0.5);
  t.mock.method(console, 'log', line => logs.push(line));
  return { lookedUp, waits, logs };
}

test('artifact DNS preparation skips absent, malformed, non-HTTPS and proxied endpoints', async t => {
  const f = fixture(t);
  for (const env of [{}, { ACTIONS_RESULTS_URL: 'invalid' }, { ACTIONS_RESULTS_URL: 'http://artifact.invalid' },
    { ...endpoint, HTTPS_PROXY: 'http://proxy.invalid' }, { ...endpoint, https_proxy: 'http://proxy.invalid' }])
    await action.prepareArtifactDns(env);
  assert.deepEqual(f.lookedUp, []);
  assert.deepEqual(f.waits, []);
});

test('artifact DNS recovery stops waiting as soon as lookup succeeds', async t => {
  const f = fixture(t, ['ENOTFOUND', 'EAI_AGAIN']);
  await action.prepareArtifactDns(endpoint);
  assert.deepEqual(f.lookedUp, Array(3).fill('artifact.invalid'));
  assert.deepEqual(f.waits, [7500, 15000]);
  assert.ok(f.logs.every(line => !line.includes('artifact.invalid') && !line.includes('not-for-logs')));
});

test('persistent artifact DNS failure exhausts bounded waits and returns to normal upload', async t => {
  const f = fixture(t, Array(5).fill('ENOTFOUND'));
  await action.prepareArtifactDns(endpoint);
  assert.equal(f.lookedUp.length, 3);
  assert.deepEqual(f.waits, [7500, 15000, 30000]);
});

test('successful lookups and unrelated failures do not delay artifact upload', async t => {
  const f = fixture(t);
  await action.prepareArtifactDns(endpoint);
  assert.deepEqual(f.waits, []);
  const g = fixture(t, ['EINVAL']);
  await action.prepareArtifactDns(endpoint);
  assert.deepEqual(g.waits, []);
  assert.deepEqual(g.logs, []);
});
