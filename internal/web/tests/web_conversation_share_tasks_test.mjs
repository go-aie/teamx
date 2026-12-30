import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import { sharedTaskView } from "../assets/features/conversation-share-tasks.mjs";
import { dependencyGraph } from "../assets/features/collaboration-graph.mjs";
import { matchesFilter } from "../assets/features/collaboration-presentation.mjs";

const sample = JSON.parse(readFileSync(new URL("../../room/testdata/conversation_share_tasks.json", import.meta.url)));

test("shared totals exclude integration and groups while the graph keeps execution dependencies", () => {
  const view = sharedTaskView(sample);
  assert.equal(view.summary.join(" · "), "已完成 0/2 · 已交付，待验收 1 · 等待依赖 1 · 已取消 1");
  const graph = dependencyGraph(view.tasks, view.progress, undefined, 256, true);
  assert.deepEqual(graph.nodes.map(n => n.task.ref.native_id), ["2","3","4","5"]);
  assert.deepEqual(graph.edges.map(({from,to}) => [from,to]), [[graph.nodes[0].key,graph.nodes[1].key],[graph.nodes[1].key,graph.nodes[3].key]]);
  assert.deepEqual(view.progress.filter(p => matchesFilter(p, "hasBlockers")).map(p => p.task_ref.native_id), ["2","3","5"]);
  assert.equal(view.byNumber.get(2).p.description.summary, "等待答复");
  assert.match(view.byNumber.get(3).p.description.summary, /等待 #2 完成/);
});

test("incomplete shared progress omits the completion ratio and never links unavailable targets", () => {
  const task = {number:1, title:"任务", stage:"unknown", parent:78, depends_on:[79], blocked_by:[79],
    external_dependency:true, blockers:["new_reason"], delivery:{acceptance:"new_decision", commit:"private"}};
  for (const state of [{observed_at:undefined}, {unclassified:1}, {stale:true}, {counts:{unknown:1}}]) {
    const view = sharedTaskView({...sample, tasks:[task], ...state});
    assert.doesNotMatch(view.summary.join(" · "), /\d+\/\d+|%/);
    const item = view.byNumber.get(1);
    assert.match(item.p.description.summary, /有外部依赖/);
    assert.match(item.delivery, /暂无法确认/);
    assert.doesNotMatch(JSON.stringify(item), /78|79|new_reason|new_decision|private/);
  }
});

test("shared delivery distinguishes version checks, merge, verification and task completion", () => {
  const tasks = ["merged_awaiting_verification","merged_awaiting_task_completion","completed"].map((stage, i) => ({
    number:i+1, stage, merge:"merged", review:"merged", delivery:{acceptance:"accepted", version_verified:true},
    result_verification:i ? "verified" : "failed"
  }));
  const view = sharedTaskView({...sample, tasks, counts:{completed:1}, total:3});
  assert.deepEqual(view.progress.map(p => p.description.label), ["已合入，待结果核验","已合入，待任务收尾","已完成"]);
  assert.match(view.byNumber.get(1).delivery, /交付版本已核对.*已合并.*验证未通过/);
  assert.match(view.byNumber.get(2).delivery, /合并结果已验证/);
  assert.match(view.summary.join(" · "), /已完成 1\/3/);
});
