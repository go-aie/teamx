// L0 capability fixture only. No input-updates endpoint or production bridge.
import {appendFileSync, readFileSync} from 'node:fs';
export const name = 'teamx-running-input-probe';
export const inject = ['agents', 'tools', 'sessions'];

export async function apply(ctx, config) {
  // The host resolves this public export from the explicit installed CLI.
  // This module is copied outside node_modules, just like the real bridge.
  const {createUserMessage} = await import(config.llmModule);
  if (typeof createUserMessage !== 'function') throw new Error('Public message factory unavailable');
  let preStepAdded = false, stoppingAdded = false;
  const record = value => appendFileSync(config.trace, JSON.stringify(value) + '\n');
  function isRoot(agent) {
    const runtime = JSON.parse(readFileSync(config.runtimeSessionPath, 'utf8'));
    return runtime.version === 1 && runtime.session_id === agent.session.id;
  }
  const message = text => createUserMessage({
    content: [{type: 'text', text}], source: {kind: 'teamx-input-update'},
  });
  ctx.on('agent/created', ({agent}) => {
    // The controlled model is deliberately incapable of running any tool.
    agent.ctx.tools.restrict({allow: []});
  });
  ctx.on('agent/pre-step', async (event, next) => {
    const decision = await next();
    const root = isRoot(event.agent);
    record({hook: 'pre-step', root, session: event.agent.session.id, turn: event.turn, step: event.step, decision: decision.kind});
    if (!root || event.signal.aborted || decision.kind !== 'enter' || preStepAdded) return decision;
    preStepAdded = true;
    return {...decision, messages: [...decision.messages, message('TEAMX_L0_PRE_STEP')]};
  });
  ctx.on('agent/turn-stopping', event => {
    const root = isRoot(event.agent);
    record({hook: 'turn-stopping', root, session: event.agent.session.id, turn: event.turn});
    if (!root || event.signal.aborted || stoppingAdded) return;
    stoppingAdded = true;
    const update = message('TEAMX_L0_TURN_STOPPING');
    event.agent.inject(update);
    if (!event.agent.inbox.nextStep.some(item => item.id === update.id)) throw new Error('inject did not enqueue next-step');
    // Exercise public removal only for this fixture's own expendable message.
    const disposable = message('TEAMX_L0_REMOVE_ME');
    event.agent.inject(disposable);
    if (!event.agent.inbox.remove(disposable.id)) throw new Error('Public Inbox removal unavailable');
    record({hook: 'injected', id: update.id, turn: event.turn, publicRemove: true});
  });
  ctx.provide('teamxRunningInputProbeReady', true);
}
