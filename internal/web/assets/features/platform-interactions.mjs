import {createAskCard,createAskResult} from "./interaction-cards/ask.mjs";
import {relatedRooms,sameRoom} from "./collaboration-related.mjs";
import {createTaskSetCard,createTaskPlanFeedback} from "./interaction-cards/task-set.mjs";
import {createCollaborationOperationCard} from "./interaction-cards/collaboration-operation.mjs";
import {interactionView} from "./interaction-view.mjs";
import {pageSpaceID} from "../space-context.mjs";
import {createCollaborationStartupCard} from "./interaction-cards/collaboration-startup.mjs";
// Owns snapshots, scope fencing and timeline hosts. Factories own their cards.
export function createPlatformInteractions({env,runtime,conversationUI,settingsUI,roomsUI,taskSets,cardFactories}) {
  const {document,window,request}=env,{state,notice}=runtime;
  const platformInteractionState={views:new Map(),operations:[],busy:new Set(),errors:new Map(),observationFailed:false,generation:0,scope:""};
  let connectionHost=null, readSequence=0;
  const scopeIdentity=()=>JSON.stringify([pageSpaceID,state.installationID,state.catalog?.service_epoch,state.operator,state.info]);
  const currentGeneration=generation=>generation===platformInteractionState.generation && platformInteractionState.scope===scopeIdentity();
  const scope={generation:()=>platformInteractionState.generation,current:currentGeneration,
    busy:id=>platformInteractionState.busy.has(id),error:id=>platformInteractionState.errors.get(id),
    observationFailed:()=>platformInteractionState.observationFailed || state.recovering || state.suspended || state.authenticationUnavailable,
    clearError:id=>platformInteractionState.errors.delete(id),setError:(id,error)=>platformInteractionState.errors.set(id,error),
    begin(id){platformInteractionState.busy.add(id);platformInteractionState.errors.delete(id);renderPlatformInteractions();},
    end(id){platformInteractionState.busy.delete(id);renderPlatformInteractions();}};
  const actions={identity:op=>({...state.info,caller:{kind:"human",id:state.operator},operation_id:op.operation_id}),
    addWorker(opener){
      runtime.$("settings-dialog").addEventListener("close",()=>void reconcileInteractions(),{once:true});
      return settingsUI.openSettings("workers",opener,true);
    },
    openCollaboration:room=>{if(room)roomsUI.openRoomLink(room);},
    accept(receipt){platformInteractionState.operations=platformInteractionState.operations.map(op=>op.operation_id===receipt.operation_id && op.version<=receipt.version ? receipt : op);},
    reconcile:reconcileInteractions,rememberAuthorization,cancelConnection:cancelPlatformInteraction,openSettings:()=>settingsUI.openSettings("platforms"),
    async readOperation(id){await reconcileInteractions();if(platformInteractionState.observationFailed)return null;return platformInteractionState.operations.find(op=>op.operation_id===id);}};
  const factories=new Map();
  const key=(provider,type,kind)=>JSON.stringify([provider,type,kind]);
  let factorySelection="";
  function syncFactories() {
    const providers=state.platformGuidance || [];
    const selection=JSON.stringify([scopeIdentity(),providers]);
    if(selection===factorySelection)return;
    factorySelection=selection;
    platformInteractionState.generation++;platformInteractionState.busy.clear();
    for(const card of platformInteractionState.views.values())card.dispose();
    platformInteractionState.views.clear();factories.clear();
    factories.set(key("","ask","question"),op=>createAskCard({env,scope,actions},op));
    factories.set(key("","ask","result"),op=>createAskResult(document,op));
    factories.set(key("","task-set","feedback"),()=>createTaskPlanFeedback(document));
    factories.set(key("","task-set","draft"),op=>createTaskSetCard({
      document,scope,openPlan,revealStartup,openRoom:actions.openCollaboration,canEnter:room=>roomsUI.canStartSelection(room),
      relatedRoom:v=>v.collaboration_room && state.catalogConnected && relatedRooms(state.info,state.catalog.rooms)
        .find(r=>sameRoom(r,v.collaboration_room)&&r.status==="ready"&&r.collaboration.root?.provider==="builtin"&&r.collaboration.root.scope===v.task_set)
    },op));
    for(const [provider,type,kind,create] of cardFactories({env,runtime,conversationUI,actions,scope},providers)) {
      if(!providers.some(p=>p.provider===provider && p.allowed))continue;
      const id=key(provider,type,kind);if(factories.has(id))throw Error(`duplicate interaction factory: ${id}`);factories.set(id,create);
    }
  }
  if (Array.isArray(state.platformGuidance)) syncFactories();
  function syncTaskRooms(){
    for(const card of platformInteractionState.views.values())card.syncRoom?.();
  }
  async function revealStartup(op){
    const generation=scope.generation();
    if(!platformInteractionState.views.has(op.operation_id))await conversationUI.locateMessage(op.source_seq);
    if(!scope.current(generation))return;
    const card=platformInteractionState.views.get(op.operation_id);
    card?.element.scrollIntoView?.({block:"center"});
    card?.focus?.();
  }
  function openPlan(op,prepare=false) {
    const position=conversationUI.capturePosition();
    taskSets.open({
      id:op.task_set,firstVersion:op.first_version,prepare,
      restore(){
        const target=platformInteractionState.views.get(op.operation_id)?.opener;
        if(!target?.isConnected)return runtime.$("message-input").focus({preventScroll:true});
        conversationUI.restorePosition(position);
        target.focus({preventScroll:true});
      },
      unavailable(){
        // A detail denial also invalidates any older in-flight summary.
        readSequence++;
        const s=platformInteractionState;
        s.operations=s.operations.filter(item=>item.operation_id!==op.operation_id);
        renderPlatformInteractions();
      }
    });
  }

  function readOnlyCard(view) {
    const provider=(state.platformGuidance || []).find(p=>p.provider===view.provider);
    if(!provider || provider.allowed) {
      const element=document.createElement("p");element.textContent="不支持此交互，请刷新页面或查看设置";
      return {element,update(){},dispose(){element.remove();}};
    }
    const element=document.createElement("section"),status=document.createElement("p"),details=document.createElement("p"),cancel=document.createElement("button"),feedback=document.createElement("p");
    cancel.type="button";cancel.className="text-button";cancel.textContent="取消剩余操作";
    let op=view.data;
    cancel.addEventListener("click",()=>void cancelPlatformInteraction(op));
    feedback.setAttribute("role","status");
    element.append(status,details,cancel,feedback);
    return {element,update(view){
      op=view.data;
      const p=(state.platformGuidance || []).find(p=>p.provider===view.provider);
      const statuses={waiting:"等待处理",running:"进行中",cancelling:"正在取消",completed:"已完成",cancelled:"已取消",expired:"已过期",failed:"失败",unknown:"结果未确认"};
      status.textContent=`${p?.label || view.provider} · ${statuses[op.status] || "结果未确认"}`;
      details.textContent=[p?.reason || "当前未提供此交互，保留原操作记录。",op.name,op.origin,op.account_username].filter(Boolean).join(" · ");
      cancel.hidden=!p || p.allowed || !["waiting","running","cancelling"].includes(op.status);
      cancel.disabled=scope.busy(op.operation_id) || op.status==="cancelling";
      feedback.textContent=scope.error(op.operation_id) || "";
    },dispose(){element.remove();}};
  }
  const returnKey="teamx.platform-return";
  const identityFields=["room_id","room_instance","agent_id","membership_id","operation_id","source_seq"];
  let returning=null, returnSelected=false;
  function rememberAuthorization(op) {
    const ref={...(pageSpaceID ? {space_id:pageSpaceID} : {}),...Object.fromEntries(identityFields.map(key=>[key,op[key]])),installation_id:state.installationID || "",operator:state.operator};
    returning=null;returnSelected=true;
    try{runtime.storage?.setItem(returnKey,JSON.stringify(ref));}catch{}
    conversationUI.saveDraft();
  }
  function restoreAuthorizationSelection(catalog) {
    if(returnSelected)return;
    if(!returning) {
      try {
        const hash=window.location?.hash || "";
        returning=JSON.parse(hash.startsWith("#platform-connection=") ? decodeURIComponent(hash.slice(21)) : runtime.storage?.getItem(returnKey) || "null");
      }catch{returning=null;}
    }
    if(!returning)return;
    if((returning.space_id && returning.space_id !== pageSpaceID) || identityFields.some(key=>!returning[key]) || returning.installation_id!==(state.installationID || "") || returning.operator!==catalog.operator) {clearAuthorizationReturn();return;}
    const room=catalog.rooms.find(r=>r.room_id===returning.room_id && r.room_instance===returning.room_instance);
    if(!room){clearAuthorizationReturn();return;}
    returnSelected=true;roomsUI.selectRoom(room);
  }
  function clearAuthorizationReturn() {
    returning=null;returnSelected=true;
    try{runtime.storage?.removeItem(returnKey);}catch{}
    if(window.location?.hash?.startsWith("#platform-connection="))window.history?.replaceState(null,"",window.location.pathname+window.location.search);
  }
  async function revealAuthorizationReturn(generation) {
    if(!returning || !returnSelected)return;
    const ref=returning;
    const op=platformInteractionState.operations.find(op=>identityFields.every(key=>op[key]===ref[key]));
    if(!op){clearAuthorizationReturn();notice("platform-interaction-error","原授权操作或成员已变化，请核对原会话；未重新发起连接。");return;}
    if(!state.messages.has(op.source_seq)) {
      // Keep history contiguous: adding just the old source would hide the
      // gap from the normal "load earlier" cursor.
      const before=Math.max(op.source_seq,(state.oldest || op.source_seq+1)-1);
      const read=await conversationUI.readPages({mode:"range",after:op.source_seq-1,snapshot_seq:before},state.info);
      if(!currentGeneration(generation) || returning!==ref)return;
      for(const message of read.messages)state.messages.set(message.seq,message);
      conversationUI.renderMessages();renderPlatformInteractions();
    }
    if(!currentGeneration(generation) || returning!==ref)return;
    const card=platformInteractionState.views.get(op.operation_id);
    card?.element.scrollIntoView?.({block:"center"});card?.focus?.();
    clearAuthorizationReturn();
  }

  function resetPlatformInteractions() {
    connectionHost?.changed(null,true);connectionHost=null;
    for(const card of platformInteractionState.views.values())card.dispose();
    factories.clear();factorySelection="";
    const s=platformInteractionState;s.generation++;s.scope="";s.observationFailed=false;s.operations=[];s.views.clear();s.busy.clear();s.errors.clear();
    taskSets?.setInteractionSync(false,actions.readOperation);
    notice("platform-interaction-error", "");conversationUI.renderInteractionMessages([]);
  }

  function renderPlatformInteractions() {
    const s=platformInteractionState;
    if(s.scope && s.scope!==scopeIdentity())return resetPlatformInteractions();
    syncFactories();
    if(!s.scope)return;
    const visible=new Set(),position=conversationUI.capturePosition();
    let invalid=false;
    const views=s.operations.map(interactionView).filter(view=>{
      const valid=!!view.id && (view.sourceAttached || !!view.agentID && !!view.membershipID) && view.sourceSeq>0 && Number.isFinite(Date.parse(view.createdAt)) && view.sourceAuthor?.kind==="human";
      if(!valid)invalid=true;
      return valid && view.sourceAuthor.id===state.operator;
    });
    const startups=new Map(views.filter(v=>v.kind==="startup"&&["waiting","accepted"].includes(v.data.status)).map(v=>[v.id,v.data]));
    for(const view of views)if(view.operationType==="task-set")
      view.startups=(view.data.startup_operation_ids||[]).map(id=>startups.get(id)).filter(Boolean);
    taskSets?.setInteractionSync(!scope.observationFailed(),actions.readOperation,
      id=>views.find(v=>v.operationType==="task-set"&&v.data.task_set===id),revealStartup);
    const planResults=new Set();
    for(const draft of views.filter(v=>v.operationType==="task-set")){
      planResults.add(draft.sourceSeq);
      for(const edit of draft.data.edits||[]){
        planResults.add(edit.source_seq);
        views.push({...draft,id:draft.id+"."+edit.source_seq,kind:"feedback",sourceAttached:true,sourceSeq:edit.source_seq,data:edit});
      }
    }
    // Only a draft or revision result for this exact request replaces the placeholder.
    if(!scope.observationFailed())for(const msg of state.messages?.values() || []){
      if(!msg.plan_tasks || msg.author.kind!=="human" || msg.author.id!==state.operator || planResults.has(msg.seq))continue;
      views.push({id:"draft-request."+msg.seq,provider:"",operationType:"task-set",kind:"feedback",
        sourceAttached:true,sourceSeq:msg.seq,createdAt:msg.created_at,data:{status:"awaiting_draft"}});
    }
    if(!views.length && !s.operations.length && !s.views.size){conversationUI.renderInteractionMessages([]);connectionHost?.changed(null,s.observationFailed);return;}
    const hosts=conversationUI.renderInteractionMessages(views.map(({id,agentID,membershipID,sourceSeq,noticeSeq,replyToSeq,createdAt,message,sourceAttached,companionSeq})=>({id,agentID,membershipID,sourceSeq,noticeSeq,replyToSeq,createdAt,message,sourceAttached,companionSeq})));
    const mounted=connectionHost && views.filter(v=>v.provider===connectionHost.provider && v.data.target_available && (!connectionHost.platformID || v.data.platform_id===connectionHost.platformID)).sort((a,b)=>Date.parse(a.createdAt)-Date.parse(b.createdAt)).at(-1);
    for(const view of views) {
      const op=view.data,host=mounted?.id===view.id ? connectionHost.element : hosts.get(view.id);
      if(!host){const saved=s.views.get(view.id);if(saved?.settingsHosted){saved.element.remove();visible.add(view.id);}continue;}
      const factoryKey=key(view.provider,view.operationType,view.kind);
      let card=s.views.get(view.id);
      if(card && card.factoryKey!==factoryKey){card.dispose();s.views.delete(view.id);card=null;}
      if(!card) {
        const create=view.operationType==='collaboration'?(view.kind==='startup'?op=>createCollaborationStartupCard({env,runtime,actions,scope},op):['final_authorization','native_approval','operator_reconcile'].includes(view.kind)?op=>createCollaborationOperationCard({env,runtime,scope,actions,timeline:true},op):null):factories.get(key(view.provider,view.operationType,view.kind));
        if(create)card=create(op);
        else card=readOnlyCard(view);
        card.factoryKey=factoryKey;s.views.set(view.id,card);
      }
      card.settingsHosted=mounted?.id===view.id;
      if(!card.unsupported)card.update(view);
      if(card.element.parentElement!==host)host.append(card.element);visible.add(view.id);
    }
    for(const [id,card] of s.views)if(!visible.has(id)){card.dispose();s.views.delete(id);}
    if(invalid)notice("platform-interaction-error","交互记录缺少创建时间或原操作人，请刷新页面后核对原操作。");
    conversationUI.restorePosition(position);
    connectionHost?.changed(mounted?.data || null,s.observationFailed,mounted ? s.views.get(mounted.id) : null);
  }

  function reconcileInteractions() {
    runtime.supersede("interactions");
    return runtime.observe("interactions");
  }

  async function refreshPlatformInteractions({ current = () => true, onFailure = () => {} } = {}) {
    const s=platformInteractionState;
    if(s.scope && s.scope!==scopeIdentity())resetPlatformInteractions();
    if(!state.managed || !state.info)return;
    s.scope=scopeIdentity();
    syncFactories();
    const generation=s.generation,info=state.info,operator=state.operator,sequence=++readSequence;
    const valid=()=>sequence===readSequence && currentGeneration(generation) && current();
    try{
      const data=await request("/v1/platforms/interactions/list",{...info,caller:{kind:"human",id:operator}},undefined,5000);
      if(!valid())return;
      // Do not let a list read begun before cancellation replace its newer receipt.
      const previous=new Map(s.operations.map(op=>[op.operation_id,op]));
      const receipts=[...data.interactions,...(data.asks||[]),...(data.selections || []),...(data.collaborations||[]),...(data.collaboration_operations||[])];
      s.operations=receipts.map(op=>{
        const old=previous.get(op.operation_id);
        return old?.version>op.version ? old : op;
      });
      // Startup availability can change independently at the same draft revision.
      for(const draft of data.task_sets||[]){
        const old=previous.get(draft.operation_id);
        s.operations.push(old?.revision>draft.revision ? old : draft);
      }
      s.observationFailed=false;notice("platform-interaction-error","");renderPlatformInteractions();
      await revealAuthorizationReturn(generation);
    }catch(error){
      if(!valid())return;
      if(error.code==="identity" || [401,403].includes(error.status)){
        resetPlatformInteractions();taskSets?.close(true);onFailure(error);return;
      }
      s.observationFailed=true;
      // Invalidate live links on a failed observation; retain the last receipt.
      for(const op of s.operations)op.interaction={id:op.interaction?.id || op.operation_id,kind:op.interaction?.kind};
      renderPlatformInteractions();notice("platform-interaction-error","操作进度暂未同步，正在重试。", { retrying: true });
      onFailure(error);
    }
  }

  async function cancelPlatformInteraction(op) {
    const s=platformInteractionState,id=op.operation_id;
    if(s.busy.has(id) || op.status==="cancelling")return;
    const generation=s.generation,payload={...state.info,caller:{kind:"human",id:state.operator},operation_id:id,version:op.version};
    s.busy.add(id);s.errors.delete(id);renderPlatformInteractions();
    try{
      const receipt=await request(op.input ? "/v1/platforms/selection-interactions/cancel" : "/v1/platforms/interactions/cancel",payload,undefined,5000);
      if(!currentGeneration(generation))return;
      s.operations=s.operations.map(old=>old.operation_id===id && old.version<=receipt.version ? receipt : old);
    }catch(error){if(currentGeneration(generation))s.errors.set(id,error.code==="conflict" ? "进度已变化，请核对最新状态后再操作。" : "取消结果未确认，正在读取原操作；已发生的配置与授权不会撤销。");}
    finally{if(currentGeneration(generation)){s.busy.delete(id);renderPlatformInteractions();void reconcileInteractions();}}
  }

  async function refreshEditableCards() {await Promise.all([...platformInteractionState.views.values()].map(card=>card.refresh?.()));}
  function clearSensitive(){for(const card of platformInteractionState.views.values())card.clearSensitive?.();}
  function mount(){runtime.$("settings-dialog").addEventListener("close",()=>void refreshEditableCards());window.addEventListener("pagehide",clearSensitive);}
  async function revealProvider(provider) {
    await reconcileInteractions();if(platformInteractionState.observationFailed)return false;
    const op=platformInteractionState.operations.filter(op=>op.provider===provider && op.target_available).sort((a,b)=>Date.parse(a.created_at)-Date.parse(b.created_at)).at(-1);
    const card=op && platformInteractionState.views.get(op.operation_id);
    if(!card)return false;card.element.scrollIntoView?.({block:"center"});card.focus?.();return true;
  }
  function mountConnection(provider,element,platformID,changed) {
    const host=connectionHost={provider,element,platformID,changed};
    renderPlatformInteractions();
    return ()=>{if(connectionHost===host){connectionHost=null;renderPlatformInteractions();}};
  }
  function acceptConnection(op) {
    if(op.room_id!==state.info?.room_id || op.room_instance!==state.info?.room_instance)return;
    const s=platformInteractionState;s.operations=[...s.operations.filter(old=>old.operation_id!==op.operation_id),op];renderPlatformInteractions();
  }
  return {syncTaskRooms,clearSensitive,mountConnection,acceptConnection,revealProvider,mount,refreshEditableCards,restoreAuthorizationSelection,renderPlatformInteractions,resetPlatformInteractions,refreshPlatformInteractions};
}
