import { appendFileSync, writeFileSync } from 'node:fs'

export const name = 'routing-evidence'
export const inject = ['agents', 'llm']
export async function apply(ctx, { trace, entry, fail, peer, enabled }) {
  if (peer) await installPeer(ctx, trace)
  ctx.on('llm-opencsg-auto/transport', event => appendFileSync(trace, event + '\n', { mode: 0o600 }))
  ctx.on('llm-pi-ai/request-headers', (_, headers, next) => {
    headers.set('X-Test-Prepared', 'yes')
    return next()
  })
  ctx.on('agent/pre-step', async (_, next) => {
    if (Boolean(ctx.get('teamxRoutingReady')) !== enabled) throw new Error('unexpected routing registration')
    const providers = ctx.llm.listProviders().filter(p => p.id === 'teamx')
    if (providers.length !== 1) throw new Error('expected one teamx registration')
    const model = await ctx.llm.resolveModelInfo('teamx', entry.id)
    if (model.context.contextWindow !== entry.contextWindow || model.defaultMaxTokens !== entry.maxTokens ||
        JSON.stringify(model.inputModalities) !== JSON.stringify(entry.input ?? ['text'])) {
      throw new Error('model capabilities changed')
    }
    const retry = ctx.llm.providerRetryPolicy('teamx')
    writeFileSync(trace + '.model', JSON.stringify({ providers, model, retry }), { mode: 0o600 })
    if (fail) throw new Error('unrelated ACP failure')
    return next()
  })
  ctx.provide('routingEvidenceReady', true)
}

// Run another native DSH session under the same adapter while ACP is active.
// Only synthetic labels, never native session IDs, reach the loopback gateway.
async function installPeer(ctx, trace) {
  const { createRequire } = await import('node:module')
  const { pathToFileURL } = await import('node:url')
  const entry = createRequire(process.argv[1]).resolve('@deepseek-ai/dsh-llm')
  const { createUserMessage } = await import(pathToFileURL(entry))
  const prompt = text => createUserMessage({ source: { kind: 'user' }, content: [{ type: 'text', text }] })
  let owner, peer
  ctx.on('llm-pi-ai/request-headers', (request, headers, next) => {
    if (request.sessionId === peer?.agent.session.id) headers.set('X-Test-Peer', request.purpose ?? 'main')
    return next()
  })
  ctx.on('agent/pre-step', async ({ agent, signal }, next) => {
    if (!owner) {
      owner = agent
      peer = await ctx.agents.create({ sessionId: crypto.randomUUID(), agentOptions: { provider: 'teamx', model: 'auto' }, signal })
      peer.agent.followup(prompt('peer history '.repeat(512)))
    }
    return next()
  })
  ctx.on('agent/turn-stopping', async ({ agent, signal }) => {
    if (agent !== owner || !peer) return
    const other = peer.agent
    try {
      await other.whenIdle()
      if (!await ctx.get('compaction').compactNow(other, signal)) throw new Error('no compaction')
      const chunks = await Array.fromAsync(ctx.llm.stream({
        provider: 'teamx', model: 'auto', purpose: 'title', sessionId: other.session.id,
        signal, messages: [prompt('title')],
      }))
      if (chunks.at(-1)?.reason?.kind !== 'stop') throw new Error('auxiliary call failed')
      other.followup(prompt('peer followup'))
      await other.whenIdle()
    } finally {
      await peer.dispose()
      peer = undefined
    }
    if (ctx.agents.get(other.id)) throw new Error('peer still active')
    appendFileSync(trace, 'disposed\n')
  })
}
