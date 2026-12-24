import {integrationLabel} from "./collaboration-presentation.mjs";
export const roomIdentity=({room_id,room_instance})=>({room_id,room_instance});
export const sameRoom=(a,b)=>!!a?.room_id && !!a.room_instance && a.room_id===b?.room_id && a.room_instance===b.room_instance;

export function relatedRooms(source,rooms=[]) {
  if (!source || source.collaboration) return [];
  return rooms.filter(r=>sameRoom(source,r.collaboration?.source))
    .sort((a,b)=>Number(a.collaboration.control_status==="ended")-Number(b.collaboration.control_status==="ended") ||
      (Date.parse(b.created_at)||0)-(Date.parse(a.created_at)||0));
}

export const roomKey=room=>JSON.stringify([room.room_id,room.room_instance]);
export function taskDirectory(items,rooms,links=[],executions={}) {
  const remaining=new Map(rooms.map(r=>[roomKey(r),r]));
  const rows=items.map(item=>{
    const key=item.collaboration_room&&roomKey(item.collaboration_room);
    const room=remaining.get(key);
    remaining.delete(key);
    return {item,room};
  });
  const groups=new Map();
  for(const link of links){
    for(const id of executions[link.link_id]||[])groups.set(roomKey(id),link.link_id);
  }
  const children=new Map();
  for(const [key,room] of remaining){
    const parent=groups.get(key);
    if(!parent)continue;
    if(!children.has(parent))children.set(parent,[]);
    children.get(parent).push({room,parent});
    remaining.delete(key);
  }
  for(const link of links)rows.push({link},...children.get(link.link_id)||[]);
  for(const room of remaining.values())rows.push({room});
  return rows;
}

export function readCollaboration(request,state,room,action,data={}) {
  return request("/v1/collaboration/"+action,{service_epoch:state.catalog.service_epoch,
    caller:{kind:"human",id:state.operator},...roomIdentity(room),...data},undefined,55000);
}

const statuses={pending:"控制结果待确认",ended:"已结束",paused:"已暂停",dispatch_paused:"派发已暂停",dispatch_enabled:"派发已开启",dispatch_disabled:"尚未启用派发"};
export function relatedStatus(status,{attention,total,completed=0,integration}={}) {
  const label={answer:"待你答复",final_authorization:"等待你授权",native_approval:"等待平台批准",operator_reconcile:"待你核对"}[attention];
  // A positive total proves completeness. The server omits a zero completed count.
  const progress=total>0&&status==="dispatch_enabled"?"已完成 "+completed+"/"+total+" 项任务":"";
  if(integration&&total>0){
    const step={...integration,code:true,next:integration,reasons:integration.reasons?.map(code=>({code}))};
    const state=label||(progress||integration.stage==="completed"?integrationLabel(step,total===completed):statuses[status]);
    return {status:label?"attention":status,text:`任务 ${completed}/${total} · ${state}`};
  }
  return {status:label?"attention":status||"",text:label||progress||statuses[status]||"状态待同步"};
}

export function observeRelated({window,request,state,root,rows}) {
  let active=true;
  const identity=()=>JSON.stringify([state.installationID,state.operator,state.catalog?.service_epoch,state.info?.room_id,state.info?.room_instance]);
  const initial=identity();
  const update=(item,summary)=>{
    const {row,room}=item;
    const result=relatedStatus(room.collaboration.control_status,summary);
    row.dataset.status=result.status;
    item.display(result.text);
  };
  const targets=new Map();
  function intersect(entries){
    for(const entry of entries) {
      const item=targets.get(entry.target);
      if(!active||!entry.isIntersecting||!item||identity()!==initial)continue;
      targets.delete(entry.target);
      observer?.unobserve(entry.target);
      readCollaboration(request,state,item.room,"attention").then(summary=>{
        if(active&&initial===identity()&&state.catalogConnected)update(item,summary);
      },()=>{}); // Keep the catalog status when progress is unavailable.
    }
  }
  const observer=window.IntersectionObserver && new window.IntersectionObserver(intersect,{root});
  function checkVisible(){
    const bounds=root.getBoundingClientRect();
    for(const target of targets.keys()){
      const rect=target.getBoundingClientRect();
      if(rect.height&&rect.bottom>bounds.top&&rect.top<bounds.bottom)intersect([{target,isIntersecting:true}]);
    }
  }
  for(const item of rows){
    update(item);
    if(item.room.status==="ready"&&!["ended","pending","paused"].includes(item.room.collaboration.control_status)){
      targets.set(item.row,item);
      observer?.observe(item.row);
    }
  }
  if(!observer){
    root.addEventListener("scroll",checkVisible);
    checkVisible();
  }
  return ()=>{
    active=false;
    observer?.disconnect();
    if(!observer)root.removeEventListener("scroll",checkVisible);
  };
}
