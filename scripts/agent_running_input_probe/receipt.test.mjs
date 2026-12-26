// Exercise the installed scheduler and final-result observer. Only dispatch,
// the event registry and Session storage are controlled by this probe.
import assert from 'node:assert/strict';
import test from 'node:test';
import { executeToolBatch, ToolExecutionPipeline } from '@deepseek-ai/dsh-tools/pipeline';

test('tools/result precedes Session append and cannot fence sibling calls', {timeout: 5000}, async () => {
  const trace = [];
  const sibling = Promise.withResolvers();
  const observer = Promise.withResolvers();
  const page = JSON.stringify({entries:[{text:'撤回，不要回复。'}], remaining_entries:0});
  const ctx = {
    tools: {},
    events: {dispatch: (_, [, name]) => {
      assert.equal(name, 'tools/result');
      return [(exec, result) => {
        trace.push([name, exec.callId, result.content[0].text]);
        return observer.promise;
      }];
    }},
  };
  const pipeline = new ToolExecutionPipeline(ctx, {});
  pipeline.executionMode = () => ({kind:'parallel'});
  pipeline.prepare = async exec => ({kind:'dispatch', exec});
  pipeline.dispatch = async exec => {
    trace.push(['dispatch', exec.callId]);
    if (exec.callId === 'read') await sibling.promise;
    else sibling.resolve();
    const text = exec.callId === 'read' ? page : 'other';
    return {kind:'final-result', result:{content:[{type:'text', text}], isError:false}};
  };
  const failure = new Error('Session append failed');
  const agent = {session:{append(kind, data) {
    if (kind === 'tool/result') {
      trace.push([kind, data.message.toolCallId, data.message.content[0].text]);
      throw failure;
    }
    return {seq:trace.length+1};
  }}};
  try {
    const calls = [{id:'read', name:'inbox_read'}, {id:'other', name:'sibling'}];
    await assert.rejects(executeToolBatch({
      calls, agent, log:{turn:1, step:1}, signal:new AbortController().signal,
    }, pipeline), err => err.cause === failure);
    assert.deepEqual(trace, [
      ['dispatch','read'], ['dispatch','other'], ['tools/result','read',page], ['tool/result','read',page],
    ]);
  } finally {
    observer.resolve();
  }
});
