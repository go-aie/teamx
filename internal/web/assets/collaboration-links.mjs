// Local view identities only. Never include Review tokens, accounts or claims.
const clean = value => typeof value === 'string' && value.length > 0 && value.length <= 512 && !/[\u0000-\u001f\u007f]/.test(value);
export function collaborationLink(target) {
  const {installation_id,room_id,room_instance,assignment_id,kind='assignment',object_id=''}=target;
  if(![installation_id,room_id,room_instance,assignment_id].every(clean) || !['assignment','delivery','review','acceptance'].includes(kind) || (kind==='assignment'?object_id!=='':!clean(object_id)))return '';
  const parts=[installation_id,room_id,room_instance,assignment_id,kind];
  if(object_id)parts.push(object_id);
  return '#collaboration/'+parts.map(encodeURIComponent).join('/');
}
export function parseCollaborationLink(hash) {
  if(typeof hash!=='string'||hash.length>8192||!hash.startsWith('#collaboration/'))return null;
  try {
    const parts=hash.slice(15).split('/').map(decodeURIComponent);
    const [installation_id,room_id,room_instance,assignment_id,kind,object_id='']=parts;
    const target={installation_id,room_id,room_instance,assignment_id,kind,object_id};
    return parts.length===(kind==='assignment'?5:6)&&collaborationLink(target)?target:null;
  }catch{return null;}
}
export function collaborationViewURL(location,target) {
  const hash=collaborationLink(target);
  try {
    const base=new URL(location.href);
    if(!['http:','https:'].includes(base.protocol)||!/^\/(?:s\/[a-f0-9]{32}\/)?$/.test(base.pathname))return '';
    base.username='';base.password='';base.search='';base.hash=hash;return hash?base.href:'';
  }catch{return hash;}
}
export function savedCollaborationObject(execution,target) {
  if(!execution||execution.assignment.id!==target.assignment_id)return {error:'原执行记录已不可用；不会替换为新的执行。'};
  const id=target.object_id;
  if(target.kind==='assignment')return {record:execution};
  if(target.kind==='delivery') {
    const record=id===execution.delivery_id&&execution.delivery?{id,delivery:execution.delivery}:(execution.delivery_versions||[]).find(v=>v.id===id);
    return record?{record,historical:id!==execution.delivery_id}:{error:'原交付已不可用或未保留；不会跳到最新交付。'};
  }
  if(target.kind==='review') {
    const record=(execution.code_reviews||[]).find(v=>v.request_id===id);
    return record?{record,historical:record!==(execution.code_reviews||[]).filter(v=>v.snapshot).at(-1)}:{error:'原 Review 快照已不可用或未保留；不会跳到最新 Review。'};
  }
  const record=(execution.acceptances||[]).find(v=>v.id===id);
  return record?{record,historical:id!==execution.current_acceptance_id}:{error:'原核验记录已不可用或未保留；不会跳到最新结论。'};
}
