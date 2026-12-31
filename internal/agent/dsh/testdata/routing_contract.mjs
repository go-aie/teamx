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
