import {platformGuidance} from "./platform_guidance_fixture.mjs";
import {withOnboarding} from "./web_app_harness.mjs";
export function larkSettingsFixture(){
 const members=[{agent_id:"assistant",membership_id:"member-a",runner:{profile:"p"}}];
 const connection={id:"lark-connection",name:"飞书",provider:"lark",supports_notifications:true,url:"https://open.feishu.cn",version:1,validation:{status:"valid",username:"测试用户",account:{id:{value:"ou_fixture"}}}};
 const api={epoch:"manager",guidance:platformGuidance,calls:[],fail:false,chats:[{chat_id:"oc_fixture",name:"产品讨论群",chat_mode:"group"},{chat_id:"oc_private",name:"张同学",chat_mode:"p2p"}],data:{provider:"lark",channel:"messages",available:true,subscription_id:"",subscription_version:0,status:"disabled",pending:0,config:{enabled:false,platform_id:"lark-connection",target:{mode:"inbox",agent_id:"assistant",membership_id:"member-a"},private:{enabled:true,scope:"all",chat_ids:[]},groups:{enabled:false,chat_ids:[],message_mode:"mentions",at_me:true,at_all:false},interval_seconds:60,backfill_seconds:0},lark:{cli_version:"1.0.99",chats:[]}},async request(path,body){
  api.calls.push({path,body:structuredClone(body)});
  if(path==="/v1/platform/lark/chats")return {chats:structuredClone(api.chats.filter(c=>body.chat_id ? c.chat_id===body.chat_id : !body.query || c.name.includes(body.query))),has_more:false,page_token:""};
  if(path==="/v1/ui")return {platform_guidance:api.guidance,installation_id:api.installationID || "",service_epoch:api.epoch,managed:true};
  if(path==="/v1/rooms")return {service_epoch:api.epoch,operator:"tester",rooms:[{assistant_group:false,room_id:"A",room_instance:"instance-A",name:"A",status:"ready",runtime_status:"ready",service:{room_id:"A",room_instance:"instance-A",service_epoch:"active-A"}}],teams:[]};
  if(path.startsWith("/v1/workspace?"))return {workspace:{root:"workspaces"},workspace_version:1,members:[],credential_status:"missing"};
  if(path.startsWith("/v1/platform/notifications?"))return {subscriptions:[structuredClone(api.data)]};
  if(path.startsWith("/v1/platforms?"))return {platforms:api.platforms};
  if(path==="/v1/platforms/lark/discover")return {executable:"/fixture/lark-cli",profiles:api.profiles};
  if(path==="/v1/platforms/lark/login" || path==="/v1/platforms/lark/logout" || path==="/v1/platforms/lark/authorize-targets" || path==="/v1/platforms/lark/authorize-sending")return {session_id:"auth-session",status:"starting",platforms:[]};
  if(path==="/v1/platforms/lark/permissions")return api.permissions || {capabilities:[]};
  if(path==="/v1/platforms/lark/status")return api.authView;
  if(path==="/v1/platforms/lark/cancel")return {session_id:"auth-session",status:"cancelled"};
  if(path==="/v1/platforms/save"){
   const saved={id:body.id,...body,version:1,validation:{status:"unverified"}};api.platforms.push(saved);return saved;
  }
  if(path==="/v1/platforms/verify"){
   const saved=api.platforms.find(c=>c.id===body.id),result={...saved,version:saved.version+1,validation:api.verifyError?{status:"failed",error_code:api.verifyError}:{status:"valid",username:"测试用户"}};
   api.platforms[api.platforms.indexOf(saved)]=result;return result;
  }
  if(path==="/v1/platform/notifications/configure"){
   if(api.fail)throw Object.assign(Error("conflict"),{code:"conflict"});
   api.data={...api.data,config:body.config,subscription_id:api.data.subscription_id || "subscription",subscription_version:api.data.subscription_version+1,status:"running"};return structuredClone(api.data);
  }
  if(path==="/v1/member/inbox/status")return {latest_seq:0,expired_through:0,retained_entries:0,limits:{bytes:1000},bytes:0};
    if(path==="/v1/member/inbox")return {snapshot_seq:0,entries:[],has_more:false,status:{latest_seq:0,expired_through:0,retained_entries:0,limits:{bytes:1000},bytes:0}};
  if(path==="/v1/member/activity")return {member:members[0]};
  if(path==="/v1/member/list")return {members,latest_seq:0};
  if(path==="/v1/read")return {messages:[],snapshot_seq:0,has_more:false};
  throw Error(`Unexpected ${path}`);
 }};api.platforms=[connection];api.profiles=[{name:"explicit",brand:"feishu",user:"测试用户",tokenStatus:"valid"}];api.authView={session_id:"auth-session",status:"waiting",verification_url:"https://accounts.feishu.cn/oauth?code=fixture",qrcode_url:"/v1/platforms/lark/qrcode?session_id=auth-session"};return withOnboarding(api);
}
