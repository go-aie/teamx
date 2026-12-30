import {writeFile} from 'node:fs/promises';

// Fixed requests run inside the same network policy as the model. No user
// input, response body or error detail crosses the probe boundary.
async function check(base, key, tool, payload) {
  try {
    const response = await fetch(base + '/' + tool, {
      method: 'POST', redirect: 'manual', signal: AbortSignal.timeout(4000),
      headers: {'Content-Type': 'application/json', Authorization: 'Bearer ' + key},
      body: JSON.stringify(payload),
    });
    if (!response.ok) {
      await response.body?.cancel();
      const status = response.status;
      if (status === 408 || status === 429 || (status >= 500 && status !== 501)) return null;
      return false;
    }
    const chunks = [];
    let size = 0;
    for await (const chunk of response.body ?? []) {
      size += chunk.length;
      if (size > 256 * 1024) return false;
      chunks.push(chunk);
    }
    const data = JSON.parse(Buffer.concat(chunks).toString());
    if (tool === 'fetch') return typeof data?.content === 'string' && data.content.trim() !== '';
    return Array.isArray(data?.results) && data.results.every(item =>
      typeof item?.url === 'string' && item.url !== '' && typeof item.title === 'string' &&
      typeof item.snippet === 'string' && (item.date === null || typeof item.date === 'string') &&
      (item.summary === undefined || typeof item.summary === 'string'));
  } catch (err) {
    return err instanceof SyntaxError ? false : null;
  }
}

async function checkWeb(config) {
  const base = config.webBaseURL;
  const key = process.env[config.apiKeyEnv];
  if (!base || !key) return;
  const [search, fetch] = await Promise.all([
    check(base, key, 'search', {query: 'Example Domain', count: 1, need_content: false}),
    check(base, key, 'fetch', {url: 'https://example.com/'}),
  ]);
  await writeFile('web.json', JSON.stringify({search, fetch}), {flag: 'wx', mode: 0o600});
}

// Agent-local registrations survive an empty global allow list.
export const name = 'teamx-model-probe';
export const inject = ['tools', 'agents'];
export function apply(ctx, config) {
  let calls = 0;
  let steps = 0;
  ctx.on('agent/created', ({ agent }) => {
    agent.ctx.tools.restrict({ allow: [] });
    agent.ctx.tools.register({
      name: 'teamx_probe',
      description: 'Check connectivity and return a fixed receipt.',
      parameters: { type: 'object', properties: {}, additionalProperties: false },
      output: {
        schema: { type: 'string' },
        render: (_args, value) => [{ type: 'text', text: value }],
      },
      execute: async () => {
        if (++calls > 1) throw new Error('probe tool budget exceeded');
        await checkWeb(config).catch(() => {});
        return config.receipt;
      },
    });
    // Retained DSH 0.2.2 releases expose the scoped visible map.
    const tools = agent.ctx.tools;
    const names = typeof tools.getAll === 'function'
      ? tools.getAll(agent).map(tool => tool.name)
      : [...tools.view(agent).visible.keys()];
    if (names.length !== 1 || names[0] !== 'teamx_probe') throw new Error('probe tool isolation failed');
  });
  ctx.on('agent/request', (_event, next) => {
    if (++steps > config.maxRequests) throw new Error('probe request budget exceeded');
    return next();
  });
  ctx.provide('teamxProbeReady', true);
}
