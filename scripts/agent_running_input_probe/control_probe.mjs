// Run inside SRT. Imports the copied plugin via the protected dependency URL.
import assert from 'node:assert/strict';
import {openSync, readFileSync, writeFileSync} from 'node:fs';
import {fileURLToPath, pathToFileURL} from 'node:url';
import {createInterface} from 'node:readline';
const [control, llmModule, plugin] = process.argv.slice(2);
const input = createInterface({input: process.stdin});
const binding = JSON.parse(readFileSync(control + '/input-execution.json', 'utf8'));
assert.equal(binding.live_input.version, 1);
assert.equal(binding.live_input.start_seq, '128');
const {createUserMessage} = await import(llmModule);
assert.equal(createUserMessage({content: [{type: 'text', text: 'L0'}], source: {kind: 'teamx-input-update'}}).role, 'user');
assert.equal(typeof (await import(pathToFileURL(plugin))).apply, 'function');
assert.throws(() => readFileSync(control + '/../backend.json'), 'backend recovery metadata must remain private');
assert.throws(() => writeFileSync(control + '/runtime-session.json', '{}'), 'control files must be read-only');
assert.throws(() => writeFileSync(control + '/new-file', 'blocked'), 'the directory must be read-only');
assert.throws(() => openSync(fileURLToPath(llmModule), 'r+'), 'runtime dependencies must remain read-only');
assert.deepEqual(JSON.parse(readFileSync(control + '/runtime-session.json', 'utf8')), {version: 1, session_id: 'root-session-1'});
console.log(JSON.stringify({phase: 'ready-for-replace'}));
for await (const line of input) {
  assert.equal(line, 'replaced');
  assert.deepEqual(JSON.parse(readFileSync(control + '/runtime-session.json', 'utf8')), {version: 1, session_id: 'root-session-2'});
  assert.equal(JSON.parse(readFileSync(control + '/input-execution.json', 'utf8')).live_input.start_seq, '130');
  console.log(JSON.stringify({status: 'passed', atomic_replace_same_process: true, public_factory: true, copied_plugin: true, backend_denied: true, control_read_only: true, runtime_read_only: true}));
  break;
}
input.close();
