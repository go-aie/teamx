// Isolated control. Change only pi-ai's own retry count, after DSH has
// provided its normal zero. Neither the installed runtime nor the script changes.
import { name, inject, install, loadRuntime } from './provider.mjs'
export { name, inject }
export async function apply(ctx, config) {
  const runtime = await loadRuntime()
  const protocol = runtime.protocol.openAICompletionsApi()
  runtime.protocol = { openAICompletionsApi: () => ({
    streamSimple: (model, context, options) => protocol.streamSimple(model, context, { ...options, maxRetries: 1 }),
  }) }
  install(ctx, config, runtime)
}
