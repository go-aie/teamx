const dns = require('node:dns/promises');
const timers = require('node:timers/promises');

async function prepareArtifactDns(env) {
  // JavaScript actions receive this endpoint from the runner. A configured
  // HTTPS proxy may own resolution, so leave that case to the uploader.
  if (env.https_proxy || env.HTTPS_PROXY || !env.ACTIONS_RESULTS_URL) return;
  let endpoint;
  try { endpoint = new URL(env.ACTIONS_RESULTS_URL); } catch { return; }
  if (endpoint.protocol !== 'https:') return;

  // CreateArtifact treats these lookup errors as terminal. Wait before any
  // artifact is created; the original upload still owns writes and errors.
  for (const base of [5000, 10000, 20000]) {
    try {
      await dns.lookup(endpoint.hostname);
      console.log('Artifact DNS resolved.');
      return;
    } catch (err) {
      if (!['ENOTFOUND', 'EAI_AGAIN'].includes(err.code)) return;
      const pause = base + Math.floor(base * Math.random());
      // The runner endpoint, credentials and raw exception stay out of logs.
      console.log(`Artifact DNS ${err.code}; retrying after ${pause}ms.`);
      await timers.setTimeout(pause);
    }
  }
}

module.exports = { prepareArtifactDns };
if (require.main === module) prepareArtifactDns(process.env);
