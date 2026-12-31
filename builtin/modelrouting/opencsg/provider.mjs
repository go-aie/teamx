// Loaded from the private session directory. Resolve only public entries in the
// launcher's npm installation, including pi-ai's import-only exports.
import { AsyncLocalStorage } from 'node:async_hooks'
import { readFileSync, realpathSync, writeFileSync } from 'node:fs'
import { findPackageJSON } from 'node:module'
import { dirname, join, sep } from 'node:path'
import { pathToFileURL } from 'node:url'

export const name = 'llm-opencsg-auto'
export const inject = ['agents', 'llm']

export async function loadRuntime(entry = process.argv[1]) {
  const launcher = realpathSync(entry)
  const marker = sep + 'node_modules' + sep
  const offset = launcher.lastIndexOf(marker)
  if (offset < 0) throw new Error('Expected a DSH npm installation')
  const root = launcher.slice(0, offset + marker.length)
  function resolve(parent, pkg, api) {
    try {
      const file = realpathSync(findPackageJSON(pkg, pathToFileURL(parent)))
      if (!file.startsWith(root)) throw new Error('Dependency outside DSH installation')
      const manifest = JSON.parse(readFileSync(file, 'utf8'))
      const target = manifest.exports[api ? './api/*' : '.']
      const relative = api ? target.import.replace('*', api) : target.import ?? target.default
      const path = realpathSync(join(dirname(file), relative))
      if (manifest.name === pkg && path.startsWith(dirname(file) + sep)) return path
    } catch {
      // Report a stable package name without disclosing installation paths.
    }
    throw new Error('OpenCSG Auto dependency unavailable: ' + pkg + (api ? '/api/' + api : ''))
  }
  const adapter = resolve(launcher, '@deepseek-ai/dsh-llm-pi-ai')
  const pi = '@earendil-works/pi-ai'
  const [llm, bridge, credentials, models, protocol] = await Promise.all([
    resolve(launcher, '@deepseek-ai/dsh-llm'), adapter, resolve(launcher, '@deepseek-ai/dsh-credentials'),
    resolve(adapter, pi), resolve(adapter, pi, 'openai-completions.lazy'),
  ].map(path => import(pathToFileURL(path))))
  return { llm, bridge, credentials, models, protocol }
}

function fields(object, allowed) {
  if (Object.keys(object).some(key => !allowed.includes(key))) throw new Error('Unsupported OpenCSG Auto configuration')
}

// Only the hand-declared teamx/auto route emitted by TeamX. Config supplies
// adapter defaults, including input modalities and stream idle timeout.
function profileFor(route, runtime, api) {
  const { bridge, credentials, llm, models } = runtime
  fields(route, ['api', 'apiKeyEnv', 'baseURL', 'models', 'reasoning', 'retryPolicy', 'timeoutMs', 'streamIdleTimeoutMs'])
  if (route.api !== 'openai-completions' || route.models?.length !== 1 || route.models[0].id !== 'auto'
      || !route.apiKeyEnv || !route.baseURL) throw new Error('Expected a single OpenAI teamx/auto route with a credential reference')
  const raw = route.models[0]
  fields(raw, ['id', 'contextWindow', 'maxTokens', 'input', 'reasoningEfforts', 'compat'])
  fields(raw.compat ?? {}, ['supportsDeveloperRole'])
  const source = bridge.Config({ providers: { teamx: structuredClone(route) } }).providers.get().teamx
  const { models: entries, ...defaults } = source
  const { id, contextWindow, maxTokens, input, reasoningEfforts } = entries[0]
  if (!contextWindow || !maxTokens || maxTokens > contextWindow) throw new Error('Invalid Auto token budget')
  const model = {
    id, name: id, provider: 'teamx', api: source.api, baseUrl: source.baseURL,
    contextWindow, maxTokens, input: input.length ? input : source.defaultInput,
    cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0 },
    reasoning: !!reasoningEfforts, compat: raw.compat,
  }
  if (reasoningEfforts) {
    const levels = ['off', 'minimal', 'low', 'medium', 'high', 'xhigh', 'max']
    fields(raw.reasoningEfforts, levels)
    if (reasoningEfforts.off !== null || !reasoningEfforts.high ||
        levels.slice(1).some(level => reasoningEfforts[level] === null || reasoningEfforts[level] === '')) {
      throw new Error('Invalid Auto reasoning levels')
    }
    // Unlisted levels are unavailable. A null "off" means protocol default.
    model.thinkingLevelMap = Object.fromEntries(levels.slice(1).map(level => [level, reasoningEfforts[level] ?? null]))
  }
  if (source.reasoning && !Object.hasOwn(reasoningEfforts ?? {}, source.reasoning)) throw new Error('Unsupported Auto reasoning effort')
  const apiKey = {
    name: 'teamx',
    async resolve({ credential }) {
      if (!credential?.key) throw new Error('Missing bound Auto credential')
      return { auth: { apiKey: credential.key }, source: 'teamx' }
    },
  }
  return {
    ...defaults, provider: 'teamx', displayName: 'teamx',
    // DSH 0.2.3 resolves this documented default after Config parsing.
    imageOffloadCountQuantum: Math.min(10, source.maxRequestImages),
    apiKeyEnv: credentials.credentialRef(source.apiKeyEnv),
    retryPolicy: llm.resolveRetryPolicy(source.retryPolicy, 'teamx retryPolicy'),
    configuredMaxTokens: new Map([[id, maxTokens]]), modelErrors: new Map(),
    piProvider: models.createProvider({ id: 'teamx', name: 'teamx', baseUrl: source.baseURL, models: [model], auth: { apiKey }, api }),
  }
}

const sessionHeader = 'CSG-Router-Session-Id'
const turnHeader = 'CSG-Router-Turn-Id'

const validSession = value => /^ses_[0-9a-fA-F]{32}$/.test(value)
const validTurn = value => /^turn_[0-9a-fA-F]{32}$/.test(value)
const validPair = headers => validSession(headers.get(sessionHeader)) && validTurn(headers.get(turnHeader))

function learn(state, headers) {
  // Fetch combines duplicate fields with a comma, which neither format allows.
  const session = headers.get(sessionHeader)
  if (!validSession(session)) return false
  if (session !== state.session) state.turn = undefined
  state.session = session
  const turn = headers.get(turnHeader)
  if (!validTurn(turn)) return false
  state.turn = turn
  return true
}

function failure(code) {
  return { type: 'finish', reason: { kind: 'error', failure: { code, message: code } } }
}

// Only the isolated probe records evidence. Compare each outgoing pair with
// the previous response before learning the next one. No IDs leave memory.
function probeEvidence(ctx) {
  let first, second, failure, reported
  return (state, headers, tool, response) => {
    if (reported || !state) return
    const session = headers.get(sessionHeader)
    const turn = headers.get(turnHeader)
    if (session !== (state.session ?? null) || turn !== (state.turn ?? null)) failure = 'association_missing'
    if (response.ok && !validPair(response.headers)) failure ??= 'headers_missing'
    if (!first) {
      if (!response.ok) return
      first = { state, turn: state.stepTurn }
    } else if (first.state === state && first.turn !== state.stepTurn) {
      if (second === undefined) {
        if (!session || turn) failure ??= 'association_missing'
        second = state.stepTurn
      }
      if (tool && response.ok) {
        if (second !== state.stepTurn || !session || !turn) failure ??= 'association_missing'
        // Missing evidence fails validation in Go. Never turn a local write
        // error into a retryable upstream failure after a tool ran.
        try {
          writeFileSync('routing.result', failure ?? 'verified', { flag: 'wx', mode: 0o600 })
        } catch {
          ctx.logger?.warn('OPENCSG_AUTO_PROBE_RESULT_UNAVAILABLE')
        }
        reported = true
        return
      }
    }
  }
}

export function routing(ctx, endpoint, profile, isAgentLoopRequest, protocol, transport = fetch, evidence) {
  const scope = new AsyncLocalStorage()
  const agents = new Map()
  let disposed = false
  let incompatible = false
  const current = call => !disposed && call.active && !call.signal?.aborted &&
    (!call.state || (agents.get(call.sessionId) === call.state && call.state.current === call))

  ctx.on('agent/pre-step', ({ agent, turn, signal }, next) => {
    const id = agent.session.id
    let state = agents.get(id)
    if (state?.agent !== agent) {
      state = { agent }
      agents.set(id, state)
    }
    if (state.stepTurn !== turn) {
      state.stepTurn = turn
      state.turn = undefined
    }
    state.current = undefined
    state.signal = signal
    return next()
  })
  ctx.on('agent/disposed', ({ agent }) => {
    if (agents.get(agent.session.id)?.agent === agent) agents.delete(agent.session.id)
  })
  // Fiber disposal removes hooks but does not stop an outstanding fetch.
  ctx.effect(() => () => {
    disposed = true
    agents.clear()
  })

  ctx.on('llm/stream', async function* (options, next) {
    if (options.provider !== 'teamx' || options.model !== 'auto') return yield* next()
    if (incompatible) {
      yield failure('OPENCSG_AUTO_TRANSPORT_BYPASSED')
      return
    }
    const { sessionId, signal } = options
    const state = agents.get(sessionId)
    const main = state && signal && state.signal === signal && options.purpose === undefined && isAgentLoopRequest(options)
    const call = { sessionId, signal, state: main ? state : undefined, active: true, attempt: 0 }
    if (main) state.current = call
    // next() is lazy. Scope the iterator operations, never the caller's continuation.
    let iterator
    try {
      iterator = scope.run(call, () => next()[Symbol.asyncIterator]())
      while (true) {
        const item = await scope.run(call, () => iterator.next())
        if (item.done) {
          iterator = undefined
          return
        }
        // A stream may still be producing SSE chunks after ownership ended.
        if (!current(call)) {
          yield { type: 'finish', reason: { kind: 'aborted', failure: { code: 'ABORTED', message: 'Inactive Auto request' } } }
          return
        }
        // The SDK wraps a thrown fetch error as a retryable connection failure.
        // Preserve only refusals proven by this call at the DSH stream boundary.
        if (call.refusal) {
          yield failure(call.refusal)
          return
        }
        // pi-ai also emits usage before an error. Only output or a successful
        // finish proves the adapter produced a result without our transport.
        const chunk = item.value
        if (!call.attempt && chunk.type !== 'usage' &&
            !(chunk.type === 'finish' && ['error', 'aborted'].includes(chunk.reason.kind))) {
          incompatible = true
          yield failure('OPENCSG_AUTO_TRANSPORT_BYPASSED')
          return
        }
        if (chunk.type === 'finish') call.active = false
        yield chunk
      }
    } finally {
      call.active = false
      if (state?.current === call) state.current = undefined
      if (iterator) await scope.run(call, () => iterator.return?.())
    }
  })

  return {
    stream() { throw new Error('Auto requires streamSimple') },
    streamSimple(model, context, options) {
      const call = scope.getStore()
      if (!call || model.id !== 'auto' || model.provider !== 'teamx' || options.maxRetries !== 0
          || options.sessionId !== call.sessionId) {
        throw new Error('Unsupported Auto inference entry')
      }
      const { state } = call
      const active = () => current(call) && !incompatible && !options.signal?.aborted
      ctx.emit('llm-opencsg-auto/transport', 'stream')
      async function send(url, init) {
        if (!active() || init?.signal?.aborted || call.refusal) throw new Error('Inactive Auto request')
        if (init?.method !== 'POST' || String(url) !== endpoint) {
          call.refusal = 'OPENCSG_AUTO_TARGET_REJECTED'
          throw new Error(call.refusal)
        }
        const attempt = ++call.attempt
        const headers = new Headers(init.headers)
        headers.set('CSG-Router-Auto-Profile', profile)
        headers.delete(sessionHeader)
        headers.delete(turnHeader)
        if (state?.session) {
          headers.set(sessionHeader, state.session)
          if (state.turn) headers.set(turnHeader, state.turn)
        }
        ctx.emit('llm-opencsg-auto/transport', 'fetch')
        const response = await transport(url, { ...init, headers, redirect: 'manual' })
        if (!active() || init.signal?.aborted || attempt !== call.attempt) {
          await response.body?.cancel().catch(() => {})
          throw new Error('Inactive Auto response')
        }
        if (response.status >= 300 && response.status < 400) {
          call.refusal = 'OPENCSG_AUTO_REDIRECT_REJECTED'
          ctx.emit('llm-opencsg-auto/transport', response.status)
          await response.body?.cancel().catch(() => {})
          throw new Error(call.refusal)
        }
        evidence?.(state, headers, context.messages.at(-1)?.role === 'toolResult', response)
        if (state && !learn(state, response.headers) && !state.reported) {
          state.reported = true
          ctx.logger?.warn('OPENCSG_AUTO_INCOMPLETE_ROUTING_HEADERS')
        }
        ctx.emit('llm-opencsg-auto/transport', response.status)
        return response
      }
      return protocol.streamSimple(model, context, { ...options, fetch: send })
    },
  }
}

export async function apply(ctx, config) {
  return install(ctx, config, await loadRuntime())
}

export function install(ctx, { route, profile, probe }, runtime) {
  const { llm, bridge, credentials, models, protocol } = runtime
  for (const [module, keys] of [
    [llm, ['isAgentLoopRequest', 'resolveRetryPolicy', 'LlmError', 'resolveImageAttachmentAccess']],
    [bridge, ['Config', 'PiAiAdapter']], [credentials, ['credentialRef', 'resolveCredentialRef', 'normalizeApiKey']],
    [models, ['createProvider']], [protocol, ['openAICompletionsApi']],
  ]) {
    for (const key of keys) if (typeof module?.[key] !== 'function') throw new Error('Missing Auto runtime export: ' + key)
  }
  if (!['economy', 'balanced', 'quality'].includes(profile)) throw new Error('Invalid OpenCSG Auto profile')
  const endpoint = route.baseURL.replace(/\/+$/, '') + '/chat/completions'
  const completions = protocol.openAICompletionsApi()
  if (typeof completions?.streamSimple !== 'function') throw new Error('Missing Auto protocol streamSimple')
  const api = routing(ctx, endpoint, profile, llm.isAgentLoopRequest, completions, fetch, probe ? probeEvidence(ctx) : undefined)
  const resolved = profileFor(route, runtime, api)
  const profiles = new Map([['teamx', resolved]])
  const adapter = new bridge.PiAiAdapter({
    profiles: () => profiles,
    async resolveApiKey() {
      const value = await credentials.resolveCredentialRef(ctx, resolved.apiKeyEnv)
      if (!value) throw new llm.LlmError('Missing bound Auto credential', 'MISSING_CREDENTIAL')
      const checked = credentials.normalizeApiKey(value)
      if (!checked.ok) throw new llm.LlmError('Invalid bound Auto credential', llm.INVALID_CREDENTIAL_CODE)
      return checked.value
    },
    prepareHeaders: (request, headers) => ctx.waterfall('llm-pi-ai/request-headers', request, headers, () => headers),
    resolveAttachments: () => ctx.get('attachments'),
    resolveImageAccess: (attachments, ref) => llm.resolveImageAttachmentAccess(attachments, path => ctx.get('fs')?.processPathFromHostPath(path), ref),
  })
  // Cordis owns the registration and listeners for this plugin's lifetime.
  ctx.llm.registerAdapter(['teamx'], adapter)
  ctx.provide('teamxRoutingReady', true)
}
