// Both settings and chat continue one durable operation with explicit identity.
export function createGitLabInteractionAuthorization({env,runtime,actions,scope}) {
  const {window,request}=env,{state}=runtime;
  const context=op=>({operation_id:op.operation_id,version:op.version,room_id:op.room_id,room_instance:op.room_instance,agent_id:op.agent_id,membership_id:op.membership_id,source_seq:op.source_seq,origin:op.origin,
    service:structuredClone(state.info),generation:scope.generation()});
  function current(ref){return scope.current(ref.generation) && JSON.stringify(ref.service)===JSON.stringify(state.info);}
  async function authorize(ref,application={},preparedPopup) {
    const id=ref.operation_id;if(!current(ref) || scope.busy(id)){preparedPopup?.close();return;}
    let popup=preparedPopup;try{if(popup===undefined)popup=window.open?.("about:blank","_blank");}catch{popup=null;}if(popup)popup.opener=null;
    scope.begin(id);
    try {
      // Re-read through the existing scheduler; settings never consults UI caches.
      const op=await actions.readOperation(id);
      if(!current(ref)) {popup?.close();return;}
      if(!op || op.version!==ref.version || !op.target_available || !["waiting","running"].includes(op.status) || op.origin!==ref.origin || ["room_id","room_instance","agent_id","membership_id","source_seq"].some(key=>op[key]!==ref[key]))throw Object.assign(Error("changed operation"),{code:"conflict"});
      actions.rememberAuthorization(op);
      const receipt=await request("/v1/platforms/gitlab/connect",{...actions.identity(op),version:op.version,...application},undefined,5000);
      if(!current(ref)){popup?.close();return;}
      const target=new URL(receipt.authorization_url);
      if(target.origin!==new URL(op.origin).origin || target.pathname!=="/oauth/authorize" || target.protocol!=="https:" || target.username || target.password)throw Error("invalid authorization target");
      if(popup && !popup.closed)popup.location.replace(target.href);else window.location?.assign(target.href);
    }catch(error){
      popup?.close();
      if(current(ref))scope.setError(id,error.code==="conflict" ? "原操作已变化，请核对最新进度后继续。" : error.code==="identity" ? error.field==="browser_session" ? "请使用最初发起授权的浏览器继续，或取消后从新请求重新连接。" : "页面或请求身份校验未通过，请刷新当前服务页面后重试；仍失败时通过完整设置核对原操作。" : "授权入口暂不可用，请核对最新进度或进入完整设置。");
    }finally{if(current(ref)){scope.end(id);void actions.reconcile();}}
  }
  return {context,authorize,isCurrent:current};
}
