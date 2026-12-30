package dsh

import (
	"context"
	"encoding/json"
	"os/exec"
	"testing"
	"time"
)

func TestProbeRequestBudgetAllowsRetriesAndRetainsToolLimit(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node.js is required for the probe plugin contract")
	}
	opts := Options{StateDir: t.TempDir(), Model: ModelConfig{Protocol: "openai-completions", ModelID: "probe-model"}, probe: &probeOptions{receipt: "fixed-receipt"}}
	patch, err := json.Marshal(profile(opts))
	if err != nil {
		t.Fatal(err)
	}
	const script = `
import assert from 'node:assert/strict';
import {apply} from './probe_tool.mjs';
const patches = JSON.parse(process.argv[1]);
const config = patches.flatMap(p => p.insert || []).find(p => p.id === 'teamx-probe').config;
const retries = patches.find(p => p.id === 'llm-pi-ai').config.providers.teamx.retryPolicy.maxRetries;
const events = new Map(); let tool;
apply({on:(name,fn)=>events.set(name,fn),provide:()=>{}}, config);
const agent = {ctx:{tools:{restrict:({allow})=>assert.deepEqual(allow,[]),register:value=>{tool=value;},getAll:scope=>{assert.equal(scope,agent);return [{name:'teamx_probe'}];}}}};
const created = events.get('agent/created');
created({agent});
delete agent.ctx.tools.getAll;
const visible = new Map([['teamx_probe', tool]]);
agent.ctx.tools.view = scope => { assert.equal(scope, agent); return {visible}; };
created({agent});
visible.set('unexpected', {});
assert.throws(() => created({agent}), /probe tool isolation failed/);
let requests = 0;
const request = () => events.get('agent/request')({agent},()=>{requests++;});
// Each of the three required model requests may consume all provider retries.
for (let step=0; step<3; step++) for (let attempt=0; attempt<=retries; attempt++) request();
assert.equal(await tool.execute(), 'fixed-receipt');
await assert.rejects(tool.execute(), /probe tool budget exceeded/);
while (requests < config.maxRequests) request();
assert.throws(request, /probe request budget exceeded/);
assert.equal(requests, 4 * (retries + 1));
`
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, node, "--input-type=module", "-e", script, string(patch))
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("probe contract: %v\n%s", err, output)
	}
}

func TestProbeChecksWebIndependentlyWithoutChangingReceipt(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node.js is required for the probe plugin contract")
	}
	const script = `
import assert from 'node:assert/strict';
import {readFile, unlink} from 'node:fs/promises';
import {apply} from './probe_tool.mjs';
process.chdir(process.argv[1]);
process.env.TEST_MODEL_KEY = 'fixture';
const config = {webBaseURL:'https://gateway.invalid/v1/tools', apiKeyEnv:'TEST_MODEL_KEY', receipt:'receipt'};
for (const [search, fetch, expected] of [
  [Response.json({results:[]}), new Response('', {status:404}), {search:true,fetch:false}],
  [Response.json({results:[{}]}), Response.json({content:'ok'}), {search:false,fetch:true}],
  [new Response('', {status:429}), new Response('', {status:503}), {search:null,fetch:null}],
  [new Response('<html>'), Response.redirect('https://other.invalid'), {search:false,fetch:false}],
]) {
  let execute;
  const requests = [];
  globalThis.fetch = async (url, options) => {
    requests.push([url, options.method, options.redirect, options.headers.Authorization]);
    return url.endsWith('/search') ? search : fetch;
  };
  const tools = {restrict(){}, register(tool){execute = tool.execute}, getAll(){return [{name:'teamx_probe'}]}};
  apply({provide(){},on(name,fn){if (name === 'agent/created') fn({agent:{ctx:{tools}}})}}, config);
  assert.equal(await execute(), 'receipt');
  assert.deepEqual(requests, ['/search','/fetch'].map(path=>[config.webBaseURL+path,'POST','manual','Bearer fixture']));
  assert.deepEqual(JSON.parse(await readFile('web.json')), expected);
  await unlink('web.json');
}
`
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, node, "--input-type=module", "-e", script, t.TempDir())
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("web probe contract: %v\n%s", err, output)
	}
}
