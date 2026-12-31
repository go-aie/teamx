// Failure boundaries exercised with the installed DSH registry, before ACP or HTTP.
import assert from 'node:assert/strict'
import { once } from 'node:events'
import { createServer } from 'node:http'
import { mkdirSync, writeFileSync } from 'node:fs'
import { createRequire } from 'node:module'
import { dirname, join } from 'node:path'
import { pathToFileURL } from 'node:url'

const [entry, state] = process.argv.slice(2)
const { install, loadRuntime } = await import(pathToFileURL(join(state, 'provider.mjs')))
const incomplete = join(state, 'node_modules/@deepseek-ai/dsh/lib/bin.js')
mkdirSync(dirname(incomplete), { recursive: true })
writeFileSync(incomplete, '')
await assert.rejects(loadRuntime(incomplete), /dependency unavailable: @deepseek-ai\/dsh-llm-pi-ai/)

const runtime = await loadRuntime(entry)
const { Context } = await import(pathToFileURL(createRequire(entry).resolve('@deepseek-ai/cordis')))
const ctx = new Context()
const llm = new runtime.llm.LlmRuntime(ctx)
const route = {
  api: 'openai-completions', baseURL: 'http://127.0.0.1:1/v1', apiKeyEnv: 'ROUTING_KEY',
  models: [{ id: 'auto', contextWindow: 131072, maxTokens: 8192 }],
}
const config = { profile: 'balanced', route }
assert.throws(() => install(ctx, config, { ...runtime, protocol: {} }), /Missing Auto runtime export: openAICompletionsApi/)
assert.throws(() => install(ctx, { ...config, route: { ...route, unknown: true } }, runtime), /Unsupported/)
assert.equal(ctx.get('teamxRoutingReady'), undefined)
assert.deepEqual(llm.listProviders(), [])

const release = llm.registerAdapter(['teamx'], new runtime.llm.LlmAdapter())
assert.throws(() => install(ctx, config, runtime), { code: 'DUPLICATE_ADAPTER' })
assert.equal(ctx.get('teamxRoutingReady'), undefined)
release()
install(ctx, config, runtime)
assert.equal(ctx.get('teamxRoutingReady'), true)
// The ambient OpenAI key must not substitute for the missing binding.
assert.deepEqual(await llm.listModels('teamx'), [])

// A failed ACP turn disables its session. Exercise the lower-level stream
// directly to observe whether a rejected response changed that same turn.
const sid = 'ses_' + 'a'.repeat(32)
const tid = 'turn_' + 'a'.repeat(32)
const received = []
const gateway = createServer((req, res) => {
  const session = req.headers['csg-router-session-id']
  const turn = req.headers['csg-router-turn-id']
  received.push(!session && !turn ? 'empty' : session === sid && turn === tid ? 'original' : 'unexpected')
  const redirect = received.length === 2
  res.writeHead(redirect ? 307 : 400, {
    'Content-Type': 'application/json',
    'CSG-Router-Session-Id': redirect ? 'ses_' + 'b'.repeat(32) : sid,
    'CSG-Router-Turn-Id': redirect ? 'turn_' + 'b'.repeat(32) : tid,
  })
  res.end('{"error":{"message":"fixture"}}')
})
gateway.listen(0, '127.0.0.1')
await once(gateway, 'listening')
try {
  const host = new Context()
  const service = new runtime.llm.LlmRuntime(host)
  host.provide('credentials', { resolve: () => ({ value: 'fixture' }) })
  install(host, { ...config, route: { ...route, baseURL: 'http://127.0.0.1:' + gateway.address().port + '/v1' } }, runtime)
  const agent = { session: { id: 'local' } }
  const signal = new AbortController().signal
  await host.waterfall('agent/pre-step', { agent, turn: 1, signal }, () => {})
  for (const redirect of [false, true, false]) {
    const options = runtime.llm.markAgentLoopRequest({
      model: 'auto', provider: 'teamx', sessionId: agent.session.id, signal, messages: [],
    })
    const chunks = await Array.fromAsync(service.stream(options))
    const reason = chunks.at(-1).reason
    assert.equal(reason.kind, 'error')
    assert.equal(reason.failure.code === 'OPENCSG_AUTO_REDIRECT_REJECTED', redirect)
  }
  assert.deepEqual(received, ['empty', 'original', 'original'])
} finally {
  gateway.close()
}

// Exercise actual fiber disposal, including a fetch in flight when a new
// adapter with a different credential takes ownership of the same route.
const host = new Context()
const service = new runtime.llm.LlmRuntime(host)
let key = 'old'
host.provide('credentials', { resolve: () => ({ value: key }) })
const signal = AbortSignal.timeout(10000)
const agent = { session: { id: 'local' } }
const events = []
const streaming = Promise.withResolvers()
host.on('llm-opencsg-auto/transport', event => {
  events.push(event)
  if (event === 200 && requests.length === 6) streaming.resolve()
})
const requests = []
const held = Promise.withResolvers()
let finishBody
const sse = 'data: {"choices":[{"index":0,"delta":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}\n\ndata: [DONE]\n\n'
const server = createServer((req, res) => {
  req.resume()
  const s = req.headers['csg-router-session-id'], t = req.headers['csg-router-turn-id']
  const pair = !s && !t ? 'empty' : s === sid && t === tid ? 'both' : 'unexpected'
  const bound = req.headers.authorization === 'Bearer ' + key
  requests.push(bound ? pair : 'wrong credential')
  res.setHeader('Content-Type', 'text/event-stream')
  if (requests.length === 1) {
    held.resolve(() => {
      res.setHeader('CSG-Router-Session-Id', 'ses_' + 'c'.repeat(32))
      res.end(sse)
    })
    return
  }
  if (requests.length === 4) return res.socket.destroy()
  if (requests.length === 5) return res.end('data: {invalid}\n\n')
  if (requests.length !== 3) {
    res.setHeader('CSG-Router-Session-Id', sid)
    res.setHeader('CSG-Router-Turn-Id', tid)
  }
  if (requests.length === 6) {
    res.flushHeaders()
    finishBody = () => res.end(sse)
    return
  }
  res.end(sse)
})
server.listen(0, '127.0.0.1')
await once(server, 'listening')
const local = { ...config, route: { ...route, baseURL: 'http://127.0.0.1:' + server.address().port + '/v1' } }
async function mount(dependencies = runtime) {
  const fiber = host.plugin({ name: 'routing', inject: ['llm'], apply: ctx => install(ctx, local, dependencies) })
  await fiber
  assert.equal(host.get('teamxRoutingReady'), true)
  assert.equal(service.listProviders().length, 1)
  await host.waterfall('agent/pre-step', { agent, turn: 1, signal }, () => {})
  return async () => {
    await fiber.dispose()
    assert.equal(host.get('teamxRoutingReady'), undefined)
    assert.deepEqual(service.listProviders(), [])
  }
}
async function invoke() {
  const options = runtime.llm.markAgentLoopRequest({
    model: 'auto', provider: 'teamx', sessionId: agent.session.id, signal, messages: [],
  })
  const chunks = await Array.fromAsync(service.stream(options))
  return { reason: chunks.at(-1).reason, text: chunks.some(chunk => chunk.type === 'text-delta') }
}
try {
  const unload = await mount()
  const old = invoke()
  const finish = await Promise.race([held.promise, old.then(() => { throw new Error('no pending send') })])
  await unload()
  key = 'new'
  const release = await mount()
  assert.equal((await invoke()).reason.kind, 'stop')
  finish()
  assert.equal((await old).reason.kind, 'aborted')
  assert.deepEqual(events.splice(0), ['stream', 'fetch', 'stream', 'fetch', 200])
  for (const [kind, expected] of [['stop', [200]], ['error', []], ['error', [200]]]) {
    const { reason } = await invoke()
    assert.equal(reason.kind, kind)
    assert.ok(!reason.failure?.code?.startsWith('OPENCSG_AUTO_'))
    assert.deepEqual(events.splice(0), ['stream', 'fetch', ...expected])
  }
  assert.deepEqual(requests, ['empty', 'empty', 'both', 'both', 'both'])
  const unfinished = invoke()
  await Promise.race([streaming.promise, unfinished.then(() => { throw new Error('no pending SSE') })])
  await release()
  const reset = await mount()
  assert.equal((await invoke()).reason.kind, 'stop')
  finishBody()
  const stale = await unfinished
  assert.equal(stale.reason.kind, 'aborted')
  assert.equal(stale.text, false)
  assert.equal((await invoke()).reason.kind, 'stop')
  assert.deepEqual(requests.slice(5), ['both', 'empty', 'both'])
  assert.deepEqual(events.splice(0), Array(3).fill(['stream', 'fetch', 200]).flat())
  await reset()

  // Simulate a protocol update ignoring the supplied fetch. Use real pi-ai
  // parsing of a successful SSE response, without sending an unguarded request.
  const api = runtime.protocol.openAICompletionsApi()
  let bypass = 0
  const dispose = await mount({ ...runtime, protocol: { openAICompletionsApi: () => ({
    streamSimple: (model, context, options) => api.streamSimple(model, context, {
      ...options, fetch: async () => {
        bypass++
        return new Response(sse, { headers: { 'Content-Type': 'text/event-stream' } })
      },
    }),
  }) } })
  for (let i = 0; i < 2; i++) {
    const { reason, text } = await invoke()
    assert.equal(reason.failure.code, 'OPENCSG_AUTO_TRANSPORT_BYPASSED')
    assert.equal(text, false)
  }
  assert.equal(bypass, 1)
  assert.deepEqual(events.splice(0), ['stream'])
  await dispose()
  const clean = await mount()
  assert.equal((await invoke()).reason.kind, 'stop')
  assert.equal(requests.at(-1), 'empty')
  await clean()
} finally {
  server.closeAllConnections()
  server.close()
}
