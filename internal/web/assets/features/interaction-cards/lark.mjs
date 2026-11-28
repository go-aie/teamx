import {createConnectionCard,updateConnectionCard} from "./connection.mjs";
import {createSelectionCard} from "./selection.mjs";
import {connectionResult,selectionResult,accountChoice} from "./results.mjs";
import {selectField,accountLabel,chooseAccount,accountRows} from "./controls.mjs";
import {imageUploadStatus} from "../lark-capabilities.mjs";
export function createLarkCards(context) {
  const {env,actions,scope}=context,{document,window,request}=env;
  const connectionSpec={label:"飞书连接",qrAlt:"飞书授权二维码",platform:"飞书",applicationLabel:"前往飞书应用权限管理 ↗",applicationStage:"配置飞书应用",authorizationStage:"授权飞书账号",
    settings:()=>actions.openSettings(),authorize:openLarkAuthorization,result:op=>connectionResult(op,"飞书"),presentation};
  connectionSpec.update=(card,op)=>updateConnectionCard({scope,spec:connectionSpec},card,op);
  function presentation(card,op,{terminal}) {
    card.applicationLink.hidden=true;card.applicationLink.removeAttribute("href");
    if (op.intent === "authorize") {
      const rooms=new Set((op.affected || []).flatMap(a=>(a.referenced_rooms || []).map(r=>`${r.room_id}:${r.room_instance}`)));
      card.hint.textContent += ` 本次影响 ${(op.affected || []).length} 个共享连接、${rooms.size} 个会话；只恢复原账号，不修改成员许可。`;
      card.link.textContent="补全授权 ↗";
    }
    if (op.permissions) {
      const labels={"chat.read":"会话读取","message.read":"消息读取","document.read":"文档读取","notification.private":"私聊通知","notification.group":"群通知","token.renew":"自动续期","sender.name":"发送者姓名","people.search":"人员搜索","image.upload":"图片上传权限","message.reply":"普通回复","message.send":"指定群发送","message.send_self":"本人投递"};
      const gaps=op.permissions.capabilities.filter(c=>c.state!=="ready");
      card.hint.textContent += gaps.length ? ` 本次检查尚未就绪：${gaps.map(c=>`${labels[c.name] || c.name}（${c.state==="unsupported" ? "当前服务不支持" : c.next_action==="configure_application" ? "需管理员补权" : c.next_action==="authorize_user" ? "需补全授权" : "暂未确认"}）`).join("、")}。` : " 本次账号条件已核验；成员动作与本人证据仍按各自设置检查。";
      const imageUpload=op.permissions.capabilities.find(c=>c.name==="image.upload");
      if(imageUpload)card.hint.textContent+=` ${imageUploadStatus(imageUpload)}；此权限不代表图文发送已开放，也不影响文字能力的独立检查。`;
      const namespace=op.permissions.account?.id?.namespace || "",appID=namespace.startsWith("lark:open_id:") ? namespace.slice("lark:open_id:".length) : "";
      if(gaps.some(c=>c.next_action==="configure_application") && /^cli_[a-zA-Z0-9_]+$/.test(appID)){card.applicationLink.href=`https://open.feishu.cn/app/${encodeURIComponent(appID)}/auth`;card.applicationLink.hidden=false;}
    }
    // Only fixed official authorization links and this service's image proxy.
    let url="";try{const u=new URL(op.interaction.authorization_url);if(u.protocol==="https:" && ["open.feishu.cn","accounts.feishu.cn","passport.feishu.cn"].includes(u.hostname))url=u.href;}catch{}
    const active=!scope.observationFailed() && !terminal && op.status!=="cancelling" && op.target_available;
    card.link.hidden=!active || !url;card.link.textContent=op.stage==="application" ? "配置飞书应用 ↗" : op.intent === "authorize" ? "补全授权 ↗" : "授权飞书账号 ↗";
    if(active && url) {if(card.link.href!==url)card.link.href=url;}else card.link.removeAttribute("href");
    card.link.setAttribute("aria-disabled",scope.busy(op.operation_id) ? "true" : "false");
    const qr=op.interaction.qrcode_url || "";
    const showQR=active && qr.startsWith("/v1/platforms/lark/qrcode?");
    // One session spans app setup and user authorization. A different image URL
    // forces a fresh read when its QR changes, even if polling skipped the gap.
    const imageURL=`${qr}&stage=${encodeURIComponent(op.stage)}`;
    if(showQR){if(card.qr.getAttribute("src")!==imageURL){card.qr.src=imageURL;card.qr.hidden=false;}}else{card.qr.hidden=true;card.qr.removeAttribute("src");}
  }
  function openLarkAuthorization(card) {
    if(scope.busy(card.op.operation_id) || card.link.hidden)return;
    actions.rememberAuthorization(card.op);
    let popup;
    try {
      popup=window.open?.("about:blank","_blank");
      if(popup && !popup.closed){popup.opener=null;popup.location.replace(card.link.href);return;}
    }catch{popup?.close();}
    window.location?.assign(card.link.href);
  }


  function selection(op) {
    const account=op.input.kind==="account";
    const spec={controlType:account ? "radio" : "checkbox",
      build(card,{input,update}) {
        card.chatNames=new Map();
        if(account){card.name=input("新连接名称");card.name.addEventListener("input",()=>{card.draft.name=card.name.value;card.draft.platform_id="";card.draft.platform_version=0;card.dirty=true;update();});}
        else {card.query=input("搜索群聊");card.mode=selectField(document,card.fields,"群消息范围",[["","保留现有消息范围"],["all","全部群消息"],["mentions","仅提及我的消息"]],value=>{card.draft.group_message_mode=value;card.dirty=true;});}
      },
      loadDraft(card,op){if(card.mode)card.mode.value=op.draft.group_message_mode || "";},
      describe(card,op){
        card.heading.textContent=account ? "选择飞书账号" : "选择关注的群聊";
        for(const chat of op.chats || [])if(chat.name)card.chatNames.set(chat.chat_id,chat.name);
        card.selected.title=account ? "" : (card.draft.chat_ids || []).join("、");
        card.selected.textContent=account ? card.draft.platform_id ? `已选连接：${card.draft.name || card.draft.platform_id}` : "使用新连接，请填写名称" : `已选 ${card.draft.chat_ids?.length || 0} 个群：${(card.draft.chat_ids || []).map(id=>card.chatNames.get(id) || `群聊 · ${id}`).join("、")}`;
      },
      checked:(card,id)=>account ? card.draft.platform_id===id : (card.draft.chat_ids || []).includes(id),searchHidden:()=>account,
      pageToken:(card,append)=>append ? card.pageToken : "",nextPage:r=>r.has_more ? r.page_token : "",
      read:(_,{identity,query,pageToken})=>request("/v1/platforms/selection-interactions/candidates",{...identity,query,page_token:pageToken},undefined,35000),
      rows:r=>account ? [...accountRows(r),{id:"",name:"连接另一个飞书账号",version:0}] : r.chats,
      id:item=>account ? item.id : item.chat_id,
      label:item=>account ? accountLabel(item) : `${item.name || `群聊 · ${item.chat_id}`}${item.chat_mode==="topic" ? " · 话题群" : ""}`,
      row(card,row,item){if(!account){row.title=item.chat_id;if(item.name)card.chatNames.set(item.chat_id,item.name);}},
      clear(card){card.chatNames=new Map([...card.chatNames].filter(([id])=>(card.draft.chat_ids || []).includes(id)));},
      choose(card,item,checked){if(account)chooseAccount(card,item);else {const ids=new Set(card.draft.chat_ids || []);if(checked)ids.add(item.chat_id);else ids.delete(item.chat_id);card.draft.chat_ids=[...ids];}},
      feedback:(r,rows)=>(r.search_warnings || []).map(w=>w.code==="permission_denied" ? "部分搜索权限不足，可补充授权或清空关键词浏览" : w.code==="refine_query" ? "结果较多，请输入更完整的群名" : "部分搜索暂不可用，请重试").join("；") || (!rows.length ? account ? "没有已核验账号，请先连接指定账号。" : "暂无候选；可调整搜索，结果不代表所有群。" : ""),
      result(op){if(account)return selectionResult(op,"飞书","账号",accountChoice(op));const d=op.draft || {},chosen=(op.chats || []).map(c=>c.name || c.chat_id).join("、") || (d.chat_ids || []).join("、"),count=op.chats?.length || d.chat_ids?.length || 0;return selectionResult(op,"飞书","群",chosen,{brief:count>2 ? `${chosen.split("、").slice(0,2).join("、")}等 ${count} 个群` : chosen,evidence:d.chat_ids?.length ? `群 ID：${d.chat_ids.join("、")}` : ""});}
    };
    return createSelectionCard({...context,spec},op);
  }
  return [["lark","connect","lark_authorization",op=>createConnectionCard({...context,spec:connectionSpec},op)],...["account","groups"].map(kind=>["lark","selection",kind,selection])];
}
