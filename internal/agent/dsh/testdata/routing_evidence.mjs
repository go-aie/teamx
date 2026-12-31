import { appendFileSync, writeFileSync } from 'node:fs'

export const name = 'routing-evidence'
export const inject = ['agents', 'llm']
export function apply(ctx, { trace, entry, fail }) {
  ctx.on('llm-opencsg-auto/transport', event => appendFileSync(trace, event + '\n', { mode: 0o600 }))
  ctx.on('llm-pi-ai/request-headers', (_, headers, next) => {
    headers.set('X-Test-Prepared', 'yes')
    return next()
  })
  ctx.on('agent/pre-step', async (_, next) => {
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
