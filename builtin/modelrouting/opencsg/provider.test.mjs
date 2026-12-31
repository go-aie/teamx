import assert from 'node:assert/strict'
import test from 'node:test'
import { routing } from './provider.mjs'

const endpoint = 'https://gateway.invalid/v1/chat/completions'
const session = 'CSG-Router-Session-Id'
const turn = 'CSG-Router-Turn-Id'
const profile = 'CSG-Router-Auto-Profile'
const id = n => n && 'ses_' + String(n).repeat(32)
const tid = n => n && 'turn_' + String(n).repeat(32)
const model = { provider: 'teamx', id: 'auto' }
const stop = { type: 'finish', reason: { kind: 'stop' } }
function reply(s, t) {
  return new Response(null, { headers: [...(s ? [[session, id(s)]] : []), ...(t ? [[turn, tid(t)]] : [])] })
}

// Drive the actual middleware and per-call fetch without replacing global fetch.
// The transport ignores abort deliberately, so late headers really reach the plugin.
function fixture() {
  const hooks = {}, warnings = [], requests = []
  const ctx = {
    effect: setup => { hooks.dispose = setup() },
    on: (name, fn) => { hooks[name] = fn }, emit() {},
    logger: { warn: reason => warnings.push(reason) },
  }
  const api = routing(ctx, endpoint, 'quality', options => options.loop, {
    streamSimple: (_, run, options) => run(options.fetch),
  }, (_, { headers }) => {
    const pending = Promise.withResolvers()
    requests.push({ headers, ...pending })
    return pending.promise
  })
  let agent = { session: { id: 'local' } }
  let controller
  function step(turn = 1, instance = agent) {
    agent = instance
    controller = new AbortController()
    hooks['agent/pre-step']({ agent, turn, signal: controller.signal }, () => {})
    return controller
  }
  function stream(run, extra = {}) {
    const opts = { provider: 'teamx', model: 'auto', sessionId: agent.session.id, signal: controller.signal, loop: true, ...extra }
    return hooks['llm/stream'](opts, () => api.streamSimple(model, run, { ...opts, maxRetries: 0 }))
  }
  const send = (fetch, signal) => fetch(endpoint, {
    method: 'POST', signal, headers: { [profile]: 'old', [session]: id(9), [turn]: tid(9) },
  })
  function start(wantS, wantT, extra, signal) {
    const done = Array.fromAsync(stream(async function* (fetch) {
      await send(fetch, signal)
      yield stop
    }, extra))
    const request = requests.shift()
    assert.ok(request)
    check(request, wantS, wantT)
    return { done, ...request }
  }
  function check({ headers }, s, t) {
    assert.equal(headers.get(profile), 'quality')
    assert.ok(headers.get(session) === (id(s) ?? null), 'unexpected session')
    assert.ok(headers.get(turn) === (tid(t) ?? null), 'unexpected turn')
  }
  async function exchange(s, t, response = reply(1, 1), extra) {
    const request = start(s, t, extra)
    request.resolve(response)
    assert.deepEqual(await request.done, [stop])
  }
  step()
  return { hooks, agent, warnings, step, stream, start, exchange, requests, send, check }
}

test('invalid pairs preserve the current turn only for the same session', async () => {
  const f = fixture()
  await f.exchange()
  for (const headers of [
    [], [[turn, tid(2)]], [[session, 'ses_bad'], [turn, tid(2)]],
    [[session, id(2)], [session.toLowerCase(), id(2)], [turn, tid(2)]],
    [[session, id(2) + ', ' + id(3)], [turn, tid(2)]],
    [[session, id(1)], [turn, tid(2)], [turn.toUpperCase(), tid(3)]],
    [[session, id(1)], [turn, tid(2) + ', ' + tid(3)]],
    [[session, id(1)], [turn, 'turn_' + 'z'.repeat(32)]], [[session, id(1)]],
  ]) await f.exchange(1, 1, new Response(null, { headers }))
  await f.exchange(1, 1, reply(2))
  await f.exchange(2)
  assert.deepEqual(f.warnings, ['OPENCSG_AUTO_INCOMPLETE_ROUTING_HEADERS'])
})

test('auxiliary, unmarked and unrelated signals cannot borrow or advance main IDs', async () => {
  const f = fixture()
  await f.exchange()
  const main = f.start(1, 1)
  for (const extra of [{ purpose: 'compaction' }, { purpose: 'title' }, { loop: false }, { signal: new AbortController().signal }]) {
    await f.exchange(undefined, undefined, reply(4, 4), extra)
  }
  main.resolve(reply(2, 2))
  await main.done
  await f.exchange(2, 2)
})

for (const action of ['abort', 'timeout', 'replace', 'turn', 'dispose', 'recreate', 'unload']) {
  test('late response after ' + action, async () => {
    const f = fixture()
    const control = f.step()
    await f.exchange()
    const timeout = new AbortController()
    const old = f.start(1, 1, {}, timeout.signal)
    let s = 1, t = 1
    switch (action) {
      case 'abort': control.abort(); f.step(2); t = undefined; break
      case 'timeout': timeout.abort(new Error('timeout')); break
      case 'turn': f.step(2); t = undefined; break
      case 'dispose': f.hooks['agent/disposed']({ agent: f.agent }); f.step(); s = t = undefined; break
      case 'recreate':
        f.step(1, { session: f.agent.session })
        f.hooks['agent/disposed']({ agent: f.agent })
        s = t = undefined
        break
      case 'unload': f.hooks.dispose(); break
    }
    const current = action === 'unload' ? undefined : f.start(s, t)
    let cancelled = false
    old.resolve(new Response(new ReadableStream({ cancel() { cancelled = true } }), { headers: reply(3, 3).headers }))
    await assert.rejects(old.done, /Inactive Auto response/)
    assert.ok(cancelled)
    if (current) {
      current.resolve(reply(2, 2))
      await current.done
      await f.exchange(2, 2)
    }
  })
}

test('stale send within a stream and early consumer return both invalidate pending responses', async () => {
  const f = fixture()
  let pending, closed = false
  const iterator = f.stream(async function* (fetch) {
    try {
      const stale = f.send(fetch)
      await f.send(fetch)
      await assert.rejects(stale, /Inactive Auto response/)
      pending = f.send(fetch)
      yield { type: 'text-delta', text: 'partial' }
    } finally { closed = true }
  })
  const first = iterator.next()
  const [a, b] = f.requests.splice(0)
  b.resolve(reply(1, 1))
  a.resolve(reply(3, 3))
  assert.equal((await first).value.type, 'text-delta')
  const c = f.requests.shift()
  f.check(c, 1, 1)
  await iterator.return()
  assert.ok(closed)
  c.resolve(reply(4, 4))
  await assert.rejects(pending, /Inactive Auto response/)
  await f.exchange(1, 1)
})

test('preflight failure and cancellation survive, successful bypass disables only this instance', async () => {
  const f = fixture()
  for (const kind of ['error', 'aborted']) {
    const chunks = [{ type: 'usage' }, { type: 'finish', reason: { kind } }]
    assert.deepEqual(await Array.fromAsync(f.stream(async function* () { yield* chunks })), chunks)
  }
  let calls = 0
  for (let i = 0; i < 2; i++) {
    const chunks = await Array.fromAsync(f.stream(async function* () {
      calls++
      yield { type: 'text-delta', text: 'unexpected' }
      yield stop
    }))
    assert.equal(chunks.length, 1)
    assert.equal(chunks[0].reason.failure.code, 'OPENCSG_AUTO_TRANSPORT_BYPASSED')
  }
  assert.equal(calls, 1)
  await fixture().exchange()
})
