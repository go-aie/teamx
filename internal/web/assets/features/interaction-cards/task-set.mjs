// Only the summary lives on the timeline. Opening a plan reads its current detail.
export function createTaskSetCard({document,scope,openPlan,relatedRoom,openRoom,canEnter,revealStartup},initial) {
  const element=document.createElement("section"),heading=document.createElement("h3");
  const title=document.createElement("span"),privacy=document.createElement("small");
  const summary=document.createElement("p"),actions=document.createElement("div");
  element.className="platform-connect-interaction task-set-card";
  actions.className="platform-connect-actions";
  privacy.textContent="仅你可见";
  heading.append(title,privacy);
  const generation=scope.generation();
  function button(label,click){
    const b=document.createElement("button");
    b.type="button";b.className="secondary-button";b.textContent=label;
    b.addEventListener("click",()=>{if(scope.current(generation)&&!b.disabled)click();});
    return b;
  }
  const opener=button("查看计划",()=>openPlan(initial));
  opener.setAttribute("aria-controls","task-sets");
  const prepare=button("准备代码协作",()=>openPlan(initial,true));
  const enter=button("进入协作",()=>openRoom(room));
  let room,view,links="";
  actions.append(opener);
  element.append(heading,summary,actions);

  function update(next){
    view=next;
    syncRoom();
  }
  function syncRoom(){
    const {data:v,startups:pending}=view;
    title.textContent=v.title;
    room=relatedRoom(v);
    const offline=scope.observationFailed();
    const status=v.archived?"已归档":room?"已冻结":v.reserved?"已冻结 · 协作进展待核对":v.has_results?"手动执行":"内置草稿";
    const version=v.version===v.first_version?"v"+v.version:"创建时 v"+v.first_version+" · 当前 v"+v.version;
    summary.textContent=[status,version,v.count+" 项任务",offline?"暂未同步":""].filter(Boolean).join(" · ");
    opener.textContent=room?"查看进展":"查看计划";
    prepare.disabled=offline;
    enter.disabled=offline||!room||!canEnter(room);
    enter.title=enter.disabled?"会话暂不可用，请稍后再试。":room.name;
    const next=JSON.stringify([!!room,v.can_start_code,pending.map(s=>s.operation_id)]);
    if(next===links)return;
    links=next;
    actions.replaceChildren(opener);
    if(room)actions.append(enter);
    else if(v.can_start_code)actions.append(prepare);
    else for(const s of pending){
      const label="查看启动卡"+(pending.length>1?" · 请求 #"+s.source_seq:"");
      actions.append(button(label,()=>revealStartup(s)));
    }
  }
  return {element,opener,update,syncRoom,dispose(){element.remove();}};
}
