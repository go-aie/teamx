import {gmailFixture,labels} from "./gmail_label_filter_fixture.mjs";
export function gmailSelectionFixture(){
 const api=gmailFixture(),original=api.request.bind(api),cfg=structuredClone(api.recordsList[0].config);cfg.label_filter={include_any:[],exclude_any:[]};
 api.selection={schema:2,operation_id:"b".repeat(32),room_id:"R",room_instance:"instance-R",agent_id:"a",membership_id:"member-a",source_seq:1,source_author:{kind:"human",id:"tester"},created_at:"2026-12-08T10:00:01Z",source:{seq:1},input:{provider:"gmail",kind:"gmail_notification_labels",platform_id:"gmail",platform_version:2,context:{version:1,source_id:{provider:"gmail",channel:"messages"},subscription_id:"sub",subscription_version:3,base_config:{...cfg,enabled:false}}},draft:{native:{version:1,label_filter:{include_any:["work"],exclude_any:["CATEGORY_SOCIAL"]}}},version:1,result_version:0,status:"waiting",target_available:true,interaction:{id:"b".repeat(32),kind:"platform_gmail_notification_labels"},continuation:{mode:"inbox",state:"waiting_result"},application:{operation_id:"c".repeat(32),state:"waiting_selection",result:{}}};
 api.selectionHook=null;
 api.request=async(path,body,...rest)=>{
  const result=api.selectionHook?.(path,body);if(result!==undefined)return result;
  if(path==="/v1/read")return {messages:[{seq:1,author:{kind:"human",id:"tester"},text:"帮我选择 Gmail 通知标签，保持暂停。",created_at:"2026-12-08T10:00:00Z"}],snapshot_seq:1,cleared_through:0,has_more:false};
  if(path==="/v1/platforms/interactions/list")return {interactions:[],selections:[structuredClone(api.selection)]};
  if(path.startsWith("/v1/platforms/selection-interactions/")){
   api.calls.push({path,body:structuredClone(body)});
   if(path.endsWith("/candidates"))return {platform_id:"gmail",platform_version:2,complete:true,labels:structuredClone(labels)};
   if(body.version!==api.selection.version)throw Object.assign(Error("stale"),{code:"conflict"});
   if(path.endsWith("/update")){api.selection.draft=structuredClone(body.draft);api.selection.version++;return structuredClone(api.selection);}
   if(path.endsWith("/submit") || path.endsWith("/cancel")){api.selection.submitted_version=api.selection.version;api.selection.version++;api.selection.status=path.endsWith("/submit") ? "completed" : "cancelled";api.selection.result_version=1;api.selection.continuation={mode:"inbox",state:"pending_delivery",blocked_reason:"member_paused"};api.selection.application.state="pending";return structuredClone(api.selection);}
  }
  return original(path,body,...rest);
 };
 return api;
}
