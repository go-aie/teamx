// Compare user-visible facts while ignoring surface-specific DOM IDs and actions.
exports.listFacts=host=>host.locator("button.collaboration-task").evaluateAll(rows=>
  rows.map(b=>[b.dataset.taskKey,b.dataset.stage,b.getAttribute("aria-label")]));

exports.graphFacts=host=>host.evaluate(n=>({
  nodes:[...n.querySelectorAll(".collaboration-graph-node")].map(b=>[b.dataset.taskKey,b.dataset.stage,b.dataset.dimmed]),
  edges:[...n.querySelectorAll("path[data-from]")].map(b=>[b.dataset.from,b.dataset.to,b.dataset.state])
}));
