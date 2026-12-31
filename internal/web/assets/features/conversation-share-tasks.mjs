import { compactViewport } from "../client.mjs";
import { createTaskPanel, createTaskViewPreference, renderTaskDetail, renderTaskSummary } from "./task-panel.mjs";
import { stageLabels } from "./collaboration-presentation.mjs";
import { createNavigationIcon, createPathIcon, expandIconPath } from "../icons.mjs";
import { renderMessageBody } from "../markdown.mjs";
import { formatLocalMinute } from "../time.mjs";

const filters = {
  initial:"all",
  options:[["all","全部任务"],["hasBlockers","受阻任务"],["dependencies","等待依赖"],
    ["executing","执行中"],["acceptance","验收与交付"],["cancelled","已取消"]],
  helpText:"箭头从前置指向后续任务。虚线表示尚未确认前置已完成。筛选会淡化其他任务。可拖动、双指缩放或用方向键平移，打开节点查看详情。"
};
const blockers = {
  dependency:"等待依赖", verification:"等待核验", waiting_answer:"等待答复",
  execution_paused:"执行已暂停", dispatch_paused:"派发已暂停", dispatch_disabled:"未启用派发",
  collaboration_ended:"协作已结束", task_stopped:"任务已停止", parallel_capacity:"等待执行名额",
  review_draft:"评审处于草稿阶段", native_checks_failed:"检查未通过", native_checks_pending:"等待检查",
  native_approval_required:"等待批准", native_gate_unknown:"评审条件待核对", needs_check:"需要核对"
};
const acceptance = {
  unknown:"验收暂无法确认", pending:"待验收", accepted:"技术已接受", ready_for_review:"可提交评审", needs_verification:"需要补充核验",
  changes_requested:"需要返工", legacy_completed:"已完成", automatic_completed:"按策略完成"
};
const review = {unknown:"评审暂无法确认", open:"评审中", pending:"评审待确认", merged:"已合并"};
const merge = {unknown:"合并暂无法确认", merged:"已合并", pending:"等待合并", rejected:"合并被拒绝", not_applied:"未合并"};
const verification = {verified:"已验证", failed:"验证未通过"};
const label = (labels, key) => Object.hasOwn(labels, key) ? labels[key] : "暂无法确认";

function deliverySummary(t) {
  const parts = [];
  if (t.delivery) {
    parts.push("已提交", label(acceptance, t.delivery.acceptance));
    if (t.delivery.version_verified) parts.push("交付版本已核对");
  }
  if (t.review && !(t.review === "merged" && t.merge === "merged")) parts.push(label(review, t.review));
  if (t.merge) parts.push(label(merge, t.merge));
  if (t.result_verification) parts.push("合并结果" + label(verification, t.result_verification));
  return parts.join(" · ") || "暂无法确认";
}

// The numbers are local to this grant. Never synthesize an assignment or look
// up a member. Only in-scope prerequisites can create an edge or a detail link.
export function sharedTaskView(panel) {
  const refs = new Map(panel.tasks.map(t => [t.number, {scope:"分享任务", native_id:String(t.number)}]));
  const tasks = [], progress = [], byNumber = new Map();
  for (const t of panel.tasks) {
    const ref = refs.get(t.number), parent = refs.get(t.parent);
    const dependencies = (t.depends_on || []).filter(n => refs.has(n));
    const blocked = (t.blocked_by || []).filter(n => refs.has(n));
    const notes = [];
    if (blocked.length) notes.push("等待 " + blocked.map(n => "#" + n).join("、") + " 完成");
    if (t.external_dependency || dependencies.length < (t.depends_on?.length || 0)) notes.push("有外部依赖");
    for (const code of t.blockers || []) {
      if (code === "dependency" && (blocked.length || t.stage === "waiting_dependencies")) continue;
      notes.push(label(blockers, code));
    }
    const task = {ref, parent, title:t.title,
      relations:dependencies.map(n => ({kind:"blocked_by", target:refs.get(n)}))};
    const p = {task_ref:ref, stage:t.stage, container:t.stage === "container", freshness:{stale:panel.stale}};
    const stage = label(stageLabels, t.stage);
    p.description = {
      label:t.integration ? "集成步骤 · " + stage : stage, hint:stage,
      summary:notes.join(" · "), blocked:!!(t.blockers?.length || blocked.length),
      worker:t.assignee ? {name:t.assignee, label:t.assignee} : undefined
    };
    tasks.push(task);
    progress.push(p);
    byNumber.set(t.number, {task:{...task, body:t.body, acceptance:t.acceptance}, p,
      dependencies, successors:[], delivery:deliverySummary(t)});
  }
  for (const [number, item] of byNumber) {
    for (const n of item.dependencies) byNumber.get(n).successors.push(number);
  }
  const {counts, total, cancelled, stale, unclassified} = panel;
  const incomplete = stale || unclassified || counts.unknown || !panel.observed_at;
  const summary = [incomplete ? "已知计划任务 " + total + " 项" : "已完成 " + (counts.completed || 0) + "/" + total];
  for (const [stage, count] of Object.entries(counts)) {
    if (count && (stage !== "completed" || incomplete)) summary.push(label(stageLabels, stage) + " " + count);
  }
  if (cancelled) summary.push("已取消 " + cancelled);
  if (unclassified) summary.push("待确认范围 " + unclassified);
  return {tasks, progress, byNumber, summary, containerRows:true, includeCancelled:true};
}

// Changing sidebar width reflows the discussion. Keep the first visible
// message in place, or stay pinned to the end for a reader following along.
export function retainDiscussion(timeline, change) {
  const bottom = timeline.scrollHeight - timeline.scrollTop - timeline.clientHeight <= 1;
  const top = timeline.getBoundingClientRect().top;
  const anchor = !bottom && [...timeline.querySelectorAll(".message")].find(el => el.getBoundingClientRect().bottom > top);
  const offset = anchor && anchor.getBoundingClientRect().top - top;
  change();
  if (bottom) timeline.scrollTop = timeline.scrollHeight;
  else if (anchor) timeline.scrollTop += anchor.getBoundingClientRect().top - timeline.getBoundingClientRect().top - offset;
}

// Mount only after the host has established task access. The host owns the
// request cycle and must destroy this instance when the grant changes.
export function mountSharedTasks(host, {toolbar, timeline, onOpenChange, navigationChanged}) {
  const document = host.ownerDocument, window = document.defaultView;
  const trigger = document.createElement("button"), drawer = document.createElement("dialog");
  trigger.type = "button";
  trigger.className = "text-button button-compact shared-tasks-trigger";
  trigger.textContent = "任务与进展";
  trigger.setAttribute("aria-expanded", "false");
  drawer.className = "shared-tasks";
  drawer.setAttribute("aria-label", "任务与进展");
  drawer.innerHTML = `
    <header>
      <div class="auxiliary-header">
        <button type="button" class="icon-button back-button shared-back" hidden></button>
        <h2>任务与进展</h2>
        <button type="button" class="icon-button" aria-label="展开侧栏" aria-expanded="false"></button>
        <button type="button" class="icon-button" aria-label="关闭任务面板"></button>
      </div>
      <div class="panel-toolbar shared-observation quiet" role="status"></div>
    </header>
    <section class="shared-overview collaboration-page" hidden>
      <p class="shared-summary"></p>
      <nav aria-label="任务视图与筛选">
        <div role="radiogroup" aria-label="任务视图" class="collaboration-view-switch">
          <button type="button" class="icon-button" role="radio" aria-label="任务列表"></button>
          <button type="button" class="icon-button" role="radio" aria-label="依赖图"></button>
        </div>
        <select class="field-control" aria-label="筛选任务"></select>
      </nav>
      <div class="shared-list"></div><div class="shared-graph" hidden></div>
    </section>
    <section class="shared-detail collaboration-page" hidden>
      <h3></h3><div class="shared-stage"></div><p class="quiet"></p><p></p>
      <div class="shared-relations"></div>
      <section class="shared-delivery"><h4>交付进展</h4><p></p></section>
      <div class="shared-material"></div>
    </section>`;
  const find = selector => drawer.querySelector(selector);
  const [back, expand, close] = drawer.querySelectorAll("header button");
  const [listButton, graphButton] = drawer.querySelectorAll('[role="radio"]');
  const filter = find("select"), overview = find(".shared-overview"), observation = find(".shared-observation");
  const list = find(".shared-list"), graph = find(".shared-graph"), detail = find(".shared-detail");
  const relations = find(".shared-relations"), material = find(".shared-material");
  const [member, reasons] = detail.querySelectorAll(":scope > p");
  const slots = {heading:find("h3"), status:find(".shared-stage"), member, reasons, material};
  const panel = createTaskPanel({
    document, window, preference:createTaskViewPreference(null, {}), prefix:"shared", filters,
    list, graph, listButton, graphButton, filter, id:ref => "shared-task-" + ref.native_id,
    onSelect:ref => select(Number(ref.native_id)), onChange:() => renderOverview(true)
  });
  panel.restore();
  const path = [];
  let view, destroyed = false;
  toolbar.append(trigger);
  host.classList.add("shared-tasks-host");
  host.append(drawer);
  back.append(createNavigationIcon(document, "left"));
  close.append(createNavigationIcon(document, "close"));
  function setExpanded(expanded) {
    drawer.classList.toggle("expanded", expanded);
    expand.setAttribute("aria-expanded", String(expanded));
    expand.setAttribute("aria-label", expanded ? "收起侧栏" : "展开侧栏");
    expand.replaceChildren(createPathIcon(document, expandIconPath(expanded)));
  }
  setExpanded(false);

  function show() {
    const narrow = host.clientWidth < 840 || compactViewport(window);
    if (drawer.open && drawer.matches(":modal") === narrow) return;
    retainDiscussion(timeline, () => {
      if (drawer.open) drawer.close();
      expand.hidden = narrow;
      if (narrow) drawer.showModal();
      else drawer.show();
    });
  }
  const observer = new window.ResizeObserver(() => { if (drawer.open) show(); });
  observer.observe(host);
  function toggle() {
    if (drawer.open) {
      retainDiscussion(timeline, () => drawer.close());
      trigger.focus({preventScroll:true});
    } else {
      show();
      render();
      (path.length ? back : close).focus({preventScroll:true});
    }
    trigger.setAttribute("aria-expanded", String(drawer.open));
    onOpenChange?.(drawer.open);
    navigationChanged?.();
  }

  function renderOverview(changed = false) {
    const scroll = list.scrollTop, focused = document.activeElement;
    const moving = changed && list.hidden !== (panel.mode === "topology");
    const active = (graph.contains(focused) || list.contains(focused)) && focused.id;
    const top = list.getBoundingClientRect().top;
    const anchor = !changed && !list.hidden && [...list.querySelectorAll(".collaboration-task")].find(b => b.getBoundingClientRect().bottom > top);
    const offset = anchor && anchor.getBoundingClientRect().top - top;
    renderTaskSummary(document, find(".shared-summary"), view.summary);
    panel.render(view);
    if (!list.hidden) {
      list.scrollTop = changed && !moving ? 0 : scroll;
      const next = anchor && list.querySelector("#" + anchor.id);
      if (next) list.scrollTop += next.getBoundingClientRect().top - list.getBoundingClientRect().top - offset;
    }
    if (moving) {
      const selected = (list.hidden ? graph : list).querySelector('[aria-pressed="true"]');
      selected?.scrollIntoView({block:"nearest", inline:"nearest"});
    }
    if (active && !focused.isConnected) (find("#" + active) || filter).focus({preventScroll:true});
  }

  function select(number, opener) {
    if (opener) Object.assign(path.at(-1), {scroll:detail.scrollTop, opener});
    path.push({number, scroll:0});
    navigationChanged?.();
    render();
    detail.scrollTop = 0;
    back.focus({preventScroll:true});
  }
  function goBack() {
    if (!drawer.open) return false;
    const last = path.pop();
    navigationChanged?.();
    if (!last) toggle();
    else {
      render();
      const previous = path.at(-1);
      if (previous) {
        detail.scrollTop = previous.scroll;
        (relations.querySelector("#" + previous.opener) || back).focus({preventScroll:true});
      } else panel.focusTask(view.byNumber.get(last.number).task.ref);
    }
    return true;
  }
  function markdown(text) {
    const body = document.createElement("div");
    body.className = "message-text";
    renderMessageBody(body, text, "", {shareOrigin:document.location.origin});
    return body;
  }
  function renderDetail(number) {
    const {task, p, dependencies, successors, delivery} = view.byNumber.get(number);
    const scroll = detail.scrollTop, focus = relations.contains(document.activeElement) && document.activeElement.id;
    back.setAttribute("aria-label", path.length > 1 ? "返回任务 #" + path.at(-2).number : panel.backLabel);
    renderTaskDetail(document, slots, {
      task:{...task, title:"#"+number+" "+task.title}, p, worker:p.description.worker?.name,
      markdown, prerequisites:[], prefix:"shared-task"
    });
    const section = find(".shared-delivery");
    section.hidden = p.container;
    section.querySelector("p").textContent = delivery;
    relations.replaceChildren();
    function links(kind, title, numbers) {
      if (!numbers.length) return;
      const group = document.createElement("div"), heading = document.createElement("h4");
      heading.textContent = title;
      group.append(heading);
      for (const n of numbers) {
        const link = document.createElement("button");
        link.type = "button";
        link.id = "shared-" + kind + "-" + n;
        link.className = "text-button";
        link.textContent = "#" + n + " " + view.byNumber.get(n).task.title;
        link.addEventListener("click", () => select(n, link.id));
        group.append(link);
      }
      relations.append(group);
    }
    if (task.parent) links("parent", "父任务", [Number(task.parent.native_id)]);
    links("before", "前置任务", dependencies);
    links("after", "后续任务", successors);
    if (focus) (find("#" + focus) || back).focus({preventScroll:true});
    detail.scrollTop = scroll;
  }
  function render() {
    if (!drawer.open || !view) return;
    const current = path.at(-1);
    overview.hidden = !!current;
    detail.hidden = back.hidden = !current;
    if (current) renderDetail(current.number);
    else renderOverview();
  }
  function update(snapshot) {
    if (destroyed) return;
    view = sharedTaskView(snapshot);
    if (path.some(item => !view.byNumber.has(item.number))) path.length = 0;
    const at = snapshot.observed_at;
    observation.textContent = [snapshot.stale && at ? "进展可能已过期" : "", snapshot.unclassified && at ? "部分任务进展暂不可用" : "",
      at ? "最近观察 " + formatLocalMinute(at) : "进展暂不可用"].filter(Boolean).join(" · ");
    observation.classList.toggle("warning", !!(!at || snapshot.stale || snapshot.unclassified));
    render();
  }
  observation.textContent = "正在读取任务…";
  trigger.addEventListener("click", toggle);
  close.addEventListener("click", toggle);
  expand.addEventListener("click", () => retainDiscussion(timeline, () => setExpanded(!drawer.classList.contains("expanded"))));
  back.addEventListener("click", goBack);
  drawer.addEventListener("cancel", event => { event.preventDefault(); goBack(); });
  drawer.addEventListener("keydown", event => {
    if (event.key === "Escape") { event.preventDefault(); event.stopPropagation(); goBack(); }
  });
  return {
    update, back:goBack, close() { if (drawer.open) toggle(); },
    get layer() { return drawer.open ? {id:"shared-tasks-" + path.length, close:goBack} : null; },
    unavailable() {
      observation.textContent = "任务进展暂不可用，稍后将自动重试。";
      observation.classList.add("warning");
    },
    get open() { return drawer.open; },
    destroy() {
      if (destroyed) return;
      destroyed = true;
      observer.disconnect();
      if (drawer.open) retainDiscussion(timeline, () => drawer.close());
      panel.reset();
      view = null;
      path.length = 0;
      list.replaceChildren();
      graph.replaceChildren();
      for (const element of Object.values(slots)) element.replaceChildren();
      delete material.dataset.signature;
      relations.replaceChildren();
      detail.replaceChildren();
      drawer.replaceChildren();
      drawer.remove();
      trigger.remove();
      host.classList.remove("shared-tasks-host");
    }
  };
}
