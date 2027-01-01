import { test } from "node:test";
import assert from "node:assert/strict";
import {launch, settle} from "./web_app_harness.mjs";
import {fillModelParameters, readModelParameters} from "../assets/model-form.mjs";

const textOf = el => [el.textContent, ...el.children.map(textOf)].join("\n");
const descendants = el => [el, ...el.children.flatMap(descendants)];
function fixture() {
 const info = {room_id:"A",room_instance:"instance-A",service_epoch:"runtime"};
 const identity = {room_id:"A",room_instance:"instance-A",agent_id:"assistant",membership_id:"member-A"};
 const api = {calls:[], hook:null, models:{catalog:{version:1,default:"A",entries:[{id:"A",name:"日常",model_id:"model-A",protocol:"openai-completions",revision:1,compat:{supports_developer_role:false}},{id:"B",name:"视觉",model_id:"model-B",protocol:"openai-completions",revision:1}]},members:[{...identity,selection:{mode:"default"},version:1,target_entry_id:"A",target_revision:1,actual:{entry_id:"A",revision:1,model_id:"model-A",pending:false}}],operations:[]},
 async request(path,body) {
  api.calls.push({path,body:structuredClone(body)});
  if (api.hook) {const result=api.hook(path,body);if(result!==undefined)return result;}
  if (path==="/v1/ui") return {managed:true,service_epoch:"manager"};
  if (path==="/v1/rooms") return {service_epoch:"manager",operator:"tester",rooms:[{...info,name:"A",status:"ready",runtime_status:"ready",service:info}],teams:[]};
  if (path==="/v1/member/list") return {members:[{agent_id:"assistant",membership_id:"member-A",status:"idle",runner:{profile:"runtime"}}]};
  if (path==="/v1/member/activity") return {member:{agent_id:"assistant",membership_id:"member-A",status:"idle"}};
  if (path==="/v1/read") return {messages:[],snapshot_seq:0,has_more:false};
  if (path.startsWith("/v1/workspace?")) return {workspace:{root:"workspaces"},workspace_version:1,members:[]};
  if (path.startsWith("/v1/platform/notifications?")) return {subscriptions:[]};
  if (path.startsWith("/v1/platforms?")) return {platforms:[]};
  if (path.startsWith("/v1/tools/bindings?")) return {catalog:[],bindings:[]};
  if (path==="/v1/models") return structuredClone(api.models);
  if (path==="/v1/models/change") {const op={id:body.request_id,status:"validating",members:[],completed:0,waiting:0,failed:0};api.models.operations.unshift(op);return op;}
  throw Error(`Unexpected request ${path}`);
 }};
 return api;
}
async function openSettings(ui) {await ui.el("open-settings").emit("click");await ui.el("settings-tab-models").emit("click");await settle();}
async function openMember(ui) {await ui.el("members").children[0].querySelector(".member-summary").emit("click");await settle();}
const selectedMemberModel = ui => ui.el("member-model-options").children.find(option=>option.getAttribute("aria-checked")==="true")?.dataset.value;
async function chooseMemberModel(ui, value) {
 if(ui.el("member-model-popover").hidden)await ui.el("member-model-trigger").emit("click");
 if(ui.el("member-model-menu").hidden)await ui.el("member-model-open-list").emit("click");
 const option=ui.el("member-model-options").children.find(option=>option.dataset.value===value);assert.ok(option);
 await option.emit("click");await settle();
}

test("member profile opens by default and polling preserves the selected tab",async()=>{
 const api=fixture(),ui=await launch(api);await openMember(ui);
 assert.equal(ui.el("agent-controls").hidden,false);assert.equal(ui.el("agent-tab-profile").getAttribute("aria-selected"),"true");
 assert.equal(ui.el("agent-status").textContent,"空闲");assert.equal(ui.el("agent-model-alert").hidden,true);
 await ui.el("agent-tab-platforms").emit("click");assert.equal(ui.el("agent-controls").hidden,true);
 await ui.refresh();assert.equal(ui.el("agent-controls").hidden,true);
 await ui.el("close-activity").emit("click");await openMember(ui);assert.equal(ui.el("agent-controls").hidden,false);
 assert.equal(api.calls.some(c=>c.path==="/v1/models/change"),false);
});

test("profile contains pause and enable controls and failures retain diagnostics",async()=>{
 const api=fixture(),member={agent_id:"assistant",membership_id:"member-A",status:"running",runner:{profile:"runtime"},execution:{active:true,paused:false}};
 api.hook=(path,body)=>{
  if(path==="/v1/member/list")return {members:[structuredClone(member)]};
  if(path==="/v1/member/pause"){
   assert.equal(body.agent_id,"assistant");assert.equal(body.membership_id,"member-A");
   member.execution.active=false;member.execution.paused=true;member.status="paused";return {};
  }
 };
 const ui=await launch(api);await openMember(ui);
 assert.equal(ui.el("agent-actions").children[0].textContent,"暂停");
 assert.equal(ui.el("agent-status").textContent,"运行中");
 assert.equal(ui.el("agent-controls").hidden,false);
 await ui.el("agent-actions").children[0].emit("click");await settle();
 assert.equal(api.calls.filter(c=>c.path==="/v1/member/pause").length,1);
 assert.equal(ui.el("agent-controls").hidden,false);assert.equal(ui.el("agent-actions").hidden,false);
 assert.equal(ui.el("agent-actions").children[0].textContent,"启用");
 assert.equal(ui.el("agent-status").textContent,"已暂停");
 member.execution.error="服务暂不可用";member.status="backend_blocked";await ui.refresh();
 assert.equal(ui.el("agent-model-alert").textContent,"运行异常");
 await ui.el("agent-tab-profile").emit("click");assert.equal(ui.el("agent-controls").hidden,false);
 assert.match(ui.el("agent-error").textContent,/可查看诊断详情/);
 assert.equal(ui.el("agent-diagnostic-error").textContent,"服务暂不可用");
});

test("member model picker names its default and distinguishes applied, pending and unstarted sessions",async()=>{
 const api=fixture(),ui=await launch(api);await openMember(ui);
 assert.equal(ui.el("member-model-options").children[0].children[0].textContent,"跟随默认 · 日常");
 assert.equal(ui.el("member-model-summary").textContent,"日常");
 assert.equal(ui.el("member-model-status").textContent,"已生效");assert.equal(ui.el("member-model-ok").hidden,false);
 api.models.members[0].actual.pending=true;await (ui.invalidate("models"), ui.clock.advance(2000));
 assert.equal(ui.el("member-model-status").textContent,"待启动");assert.equal(ui.el("member-model-ok").hidden,true);
 delete api.models.members[0].actual;await (ui.invalidate("models"), ui.clock.advance(2000));
 assert.equal(ui.el("member-model-status").textContent,"未启动");assert.equal(ui.el("member-model-ok").hidden,true);
});

test("model settings match the configured key page on add and replacement, hiding it on reuse",async()=>{
 const api=fixture(),gateway="https://models.example/v1";
 api.models.catalog.entries[0].base_url=gateway;
 api.models.model_defaults={base_url:gateway,api_key_url:"https://console.example/keys"};
 const ui=await launch(api);await openSettings(ui);
 const link=ui.el("catalog-key-link"),replace=ui.el("catalog-replace-key");
 await ui.el("model-list").children[0].children[0].emit("click");
 assert.equal(link.hidden,true);
 assert.equal(ui.el("catalog-model-route").hidden,true);
 replace.checked=true;await replace.emit("change");assert.equal(link.hidden,false);
 assert.equal(link.href,api.models.model_defaults.api_key_url);
 replace.checked=false;await replace.emit("change");assert.equal(link.hidden,true);
 api.hook=path=>{
  if(path==="/v1/models/change")throw Object.assign(Error("请填写新网关的 API Key。"),{status:400,field:"api_key",code:"request"});
 };
 ui.el("catalog-base-url").value="https://other.example/v1";await ui.el("catalog-base-url").emit("input");
 await ui.el("model-edit-form").emit("submit");await settle();
 assert.equal(ui.el("catalog-api-key").required,true);
 assert.equal(link.hidden,true);
 assert.equal(api.calls.some(call=>call.path.startsWith("/v1/models/operation?")),false);
 await ui.el("model-edit-cancel").emit("click");await ui.el("model-new").emit("click");
 assert.equal(link.hidden,true);
 const address=ui.el("catalog-base-url");
 address.value=gateway;await address.emit("input");
 assert.equal(link.hidden,false);
 address.value="https://other.example/v1";await address.emit("input");
 assert.equal(link.hidden,true);
});

test("model drafts survive reload with original version and compatibility while excluding keys",async()=>{
 const api=fixture(),saved=new Map(),ui=await launch(api,saved);await openSettings(ui);
 await ui.el("model-list").children[0].children[0].emit("click");
 ui.el("model-entry-name").value="我的模型草稿";await ui.el("model-entry-name").emit("input");
 const replace=ui.el("catalog-replace-key"),toggle=ui.el("catalog-toggle-key");
 replace.checked=true;await replace.emit("change");
 ui.el("catalog-api-key").value="private-model-key";
 await toggle.emit("click");assert.equal(ui.el("catalog-api-key").type,"text");
 assert.equal(toggle.getAttribute("aria-pressed"),"true");assert.equal(toggle.getAttribute("aria-label"),"隐藏 API Key");
 ui.el("catalog-developer-role").value="false";await ui.el("catalog-developer-role").emit("change");
 ui.el("catalog-context-window").value="128000";await ui.el("catalog-context-window").emit("input");
 await ui.window.emit("pagehide");assert.equal(ui.el("catalog-api-key").value,"");
 assert.equal(ui.el("catalog-api-key").type,"password");
 assert.equal(toggle.getAttribute("aria-pressed"),"false");assert.equal(toggle.getAttribute("aria-label"),"显示 API Key");
 assert.doesNotMatch(JSON.stringify([...saved]),/private-model-key/);
 api.models.catalog.version=2;
 const reopened=await launch(api,saved);await openSettings(reopened);
 assert.equal(reopened.el("model-entry-name").value,"我的模型草稿");
 assert.equal(reopened.el("catalog-developer-role").value,"false");
 assert.equal(reopened.el("catalog-context-window").value,"128000");
 assert.match(reopened.el("model-feedback").textContent,/未保存.*重新打开/);
 assert.equal(reopened.el("model-save").disabled,true);
 const draft=JSON.parse([...saved].find(([key])=>key.includes("teamx.model-draft"))[1]).draft;
 assert.equal(draft.expected_version,1);
 await reopened.el("model-edit-form").emit("submit");await settle();
 assert.equal(api.calls.some(c=>c.path==="/v1/models/change"),false);
});

test("model recovery reads the original uncertain operation after reload without resubmitting",async()=>{
 const api=fixture(),saved=new Map();let operation,online=false;
 api.hook=(path,body)=>{
  if(path==="/v1/models/change") {operation={id:body.request_id,status:"applying",members:[],completed:0,waiting:1,failed:0};throw Error("lost receipt");}
  if(path.startsWith("/v1/models/operation?")) {if(!online)throw Error("offline");assert.equal(new URL(path,"http://fixture").searchParams.get("id"),operation.id);return operation;}
 };
 const ui=await launch(api,saved);await openSettings(ui);await ui.el("model-new").emit("click");
 ui.el("model-entry-name").value="草稿";await ui.el("model-entry-name").emit("input");
 ui.el("catalog-model-id").value="candidate";ui.el("catalog-api-key").value="do-not-save";
 await ui.el("model-edit-form").emit("submit");await settle();await ui.window.emit("pagehide");
 assert.doesNotMatch(JSON.stringify([...saved]),/do-not-save/);
 online=true;const reopened=await launch(api,saved);await openSettings(reopened);
 assert.match(textOf(reopened.el("model-operations")),/正在应用/);
 assert.equal(reopened.el("model-edit-form").hidden,true);
 assert.equal(api.calls.filter(c=>c.path==="/v1/models/change").length,1);
 assert.ok(api.calls.filter(c=>c.path.includes("operation?id=")).length>=2);
});

test("model list polls retain button focus and stop display reads while hidden",async()=>{
 const api=fixture(),ui=await launch(api);await openSettings(ui);
 const row=ui.el("model-list").children[0],edit=row.children[0];edit.focus();
 await (ui.invalidate("models"), ui.clock.advance(2000));assert.equal(ui.el("model-list").children[0],row);assert.equal(ui.document.activeElement,edit);
 ui.document.hidden=true;await ui.document.emit("visibilitychange");const calls=api.calls.length;
 await ui.clock.advance(5000);assert.equal(api.calls.length,calls);
});

test("online editor reuses credentials and shared three-state parameters without replacing an external draft",async()=>{
 const api=fixture(),ui=await launch(api);
 await openSettings(ui);const row=ui.el("model-list").children[0];await row.children[0].emit("click");
 assert.equal(ui.el("catalog-api-key").hidden,true);assert.equal(ui.el("catalog-developer-role").value,"false");
 assert.equal(ui.el("catalog-key-input").hidden,true);
 ui.el("model-entry-name").value="我的名称";
 // A concurrent save wins the race. Keep the refresh outstanding while
 // checking that the rejected draft cannot be submitted again.
 let finishRead;
 api.hook=path=>{
  if(path==="/v1/models")return new Promise(resolve=>{finishRead=()=>resolve(structuredClone(api.models));});
  if(path!=="/v1/models/change")return;
  api.models.catalog.version=2;
  throw Object.assign(Error("conflict"),{code:"conflict",field:"expected_version",status:409});
 };
 assert.equal(ui.el("model-entry-name").value,"我的名称");
 await ui.el("model-edit-form").emit("submit");await settle();
 const sent=api.calls.find(call=>call.path==="/v1/models/change").body;
 assert.equal(sent.expected_version,1);assert.equal(sent.entry.name,"我的名称");
 assert.equal(sent.entry.compat.supports_developer_role,false);assert.equal("api_key" in sent,false);assert.equal("api_key_env" in sent.entry,false);
 assert.equal(ui.el("catalog-api-key").value,"");
 assert.equal(ui.el("model-entry-name").value,"我的名称");
 assert.equal(ui.el("model-save").disabled,true);
 assert.match(ui.el("model-feedback").textContent,/未保存.*重新打开/);
 await ui.el("model-edit-form").emit("submit");await settle();
 assert.equal(api.calls.filter(c=>c.path==="/v1/models/change").length,1);
 api.hook=null;finishRead();await settle();
 assert.equal(ui.el("model-save").disabled,true);
 assert.equal(api.calls.some(c=>c.path.startsWith("/v1/models/operation?")),false);
 await ui.el("model-edit-cancel").emit("click");
 await ui.el("model-list").children[0].children[0].emit("click");
 assert.equal(ui.el("model-save").disabled,false);
 assert.equal(ui.el("model-feedback").textContent,"");
});

test("compact member picker applies immediately with the captured versions and retains the choice while validating",async()=>{
 const api=fixture(),ui=await launch(api);await openMember(ui);
 const selector=ui.el("member-model-trigger"), options=ui.el("member-model-options");assert.equal(options.children.length,3);assert.equal(options.children[0].dataset.value,"default");assert.equal(options.children[1].dataset.value,"A");
 assert.match(ui.el("member-model-progress").title,/model-A/);
 await chooseMemberModel(ui,"A");
 api.models.members[0].version=2;api.models.members[0].selection={mode:"explicit",entry_id:"B"};api.models.catalog.version=2;
 await openSettings(ui);assert.equal(selectedMemberModel(ui),"A");
 const sent=api.calls.find(call=>call.path==="/v1/models/change").body;
 assert.deepEqual(sent.selection,{mode:"explicit",entry_id:"A"});assert.equal(sent.expected_selection_version,1);assert.equal(sent.expected_version,1);assert.equal(sent.membership_id,"member-A");
 assert.equal(selector.disabled,true);assert.equal(ui.el("member-model-progress").dataset.state,"busy");
 assert.equal(ui.el("member-model-save"),undefined);
 api.models.operations[0].status="completed";api.models.members[0].selection={mode:"explicit",entry_id:"A"};
 await (ui.invalidate("models"), ui.clock.advance(1000));assert.equal(selector.disabled,false);assert.equal(selectedMemberModel(ui),"A");assert.equal(ui.el("member-model-progress").dataset.state,"ready");
});

test("member picker restores the published choice and exposes validation failures through its status icon",async()=>{
 const api=fixture(),ui=await launch(api);await openMember(ui);
 const selector=ui.el("member-model-trigger");await chooseMemberModel(ui,"B");
 api.models.operations[0].status="failed";api.models.operations[0].message="模型验证失败";
 await (ui.invalidate("models"), ui.clock.advance(1000));
 assert.equal(selectedMemberModel(ui),"default");assert.equal(selector.disabled,false);
 assert.equal(ui.el("member-model-progress").dataset.state,"error");assert.match(ui.el("member-model-progress").title,/模型验证失败/);assert.equal(ui.el("member-model-error-icon").hidden,false);
 await ui.el("member-model-progress").emit("click");assert.equal(ui.el("member-model-details").hidden,false);
 assert.match(ui.el("member-model-feedback").textContent,/模型验证失败/);
 assert.match(ui.el("member-model-actual").textContent,/model-A/);
 await ui.el("member-model-settings").emit("click");await settle();assert.equal(ui.el("model-settings").hidden,false);
});

test("shared model form updates protocol guidance and clears OpenAI compatibility for Messages",()=>{
 const fields=new Map();const $=id=>{if(!fields.has(id))fields.set(id,{value:"",hidden:false});return fields.get(id);};
 for(const value of [undefined,false,true]){fillModelParameters($,{protocol:"openai-completions",model_id:"A",compat:value===undefined?{}:{supports_developer_role:value},reasoning_effort:"low"});assert.equal(readModelParameters($).compat?.supports_developer_role,value);assert.equal(readModelParameters($).reasoning_effort,"low");}
 assert.match($("protocol-help").textContent,/服务商要求/);
 assert.match($("base-url").placeholder,/https:\/\//);
 fillModelParameters($,{protocol:"deepseek-messages",model_id:"B",compat:{supports_developer_role:false}});assert.equal(readModelParameters($).compat,undefined);assert.equal($("developer-role").value,"");
 assert.match($("protocol-help").textContent,/DeepSeek Messages/);
 assert.match($("base-url").placeholder,/留空/);
});

test("deletion previews default and fixed references, keeps the expected version, and excludes pending targets",async()=>{
 const api=fixture(),ui=await launch(api);await openSettings(ui);
 const row=ui.el("model-list").children[0];await row.children[0].emit("click");await ui.el("model-delete").emit("click");
 const review=ui.el("model-action-review").children.find(el=>el.id==="model-delete-confirm");assert.match(textOf(review),/使用默认者保持默认/);assert.match(textOf(review),/含未打开/);
 assert.equal(ui.el("model-save-actions").hidden,true);
 await ui.el("model-edit-form").emit("submit");assert.equal(api.calls.filter(c=>c.path==="/v1/models/change").length,0);
 const selector=review.children.find(el=>el.id==="model-delete-replacement");assert.equal(selector.children.length,1);assert.equal(selector.value,"B");
 api.models.catalog.version=2;
 await review.children.find(el=>el.textContent==="验证并删除、替换引用").emit("click");await settle();
 const sent=api.calls.find(c=>c.path==="/v1/models/change").body;
 assert.equal(sent.kind,"delete");assert.equal(sent.entry_id,"A");assert.equal(sent.replacement_id,"B");assert.equal(sent.expected_version,1);
 api.models.catalog.entries[0].pending_deletion=true;await openSettings(ui);
 assert.match(textOf(ui.el("model-list").children[0]),/待删除/);assert.equal(ui.el("model-list").children[0].children[0].disabled,true);
 await openMember(ui);assert(!ui.el("member-model-options").children.some(el=>el.dataset.value==="A"));
});

test("unverified missing-key imports request only the key and template references block deletion",async()=>{
 const api=fixture();api.models.catalog.entries[0].unverified=true;api.models.entry_states={A:{validated:false,credential_configured:false,templates:["team / worker"]}};
 const ui=await launch(api);await openSettings(ui);let row=ui.el("model-list").children[0];assert.match(textOf(row),/请补填 API Key/);
 await row.children[0].emit("click");assert.equal(ui.el("catalog-api-key").hidden,false);assert.equal(ui.el("catalog-replace-key").checked,true);
 await ui.el("model-delete").emit("click");const review=ui.el("model-action-review").children.find(el=>el.id==="model-delete-confirm");assert.match(textOf(review),/请先修正模板引用/);assert(!review.children.some(el=>el.textContent==="验证并删除、替换引用"));
});

test("completed model operations stay out of the list and failures remain actionable",async()=>{
 const api=fixture();
 const completed={id:"latest",status:"completed",committed:true,message:"模型配置已保存，相关成员已完成应用。",members:[],completed:2,waiting:0,failed:0};
 api.models.operations=[{id:"stale",status:"failed",committed:false,superseded:true,message:"已过期的提交",members:[]},completed,{id:"old",status:"failed",committed:false,message:"unsupported_installation",members:[],completed:0,waiting:0,failed:0}];
 const ui=await launch(api);await openSettings(ui);
 const list=ui.el("model-operations"),row=list.children[0];
 assert.equal(list.children.length,0);assert.doesNotMatch(textOf(list),/已完成|unsupported_installation|需处理|历史记录/);
 await (ui.invalidate("models"), ui.clock.advance(2000));assert.equal(list.children[0],row);
 api.models.operations.unshift({id:"new",status:"failed",committed:true,message:"部分成员未完成",members:[{agent_id:"assistant",status:"failed",error:"应用失败"}],completed:0,waiting:0,failed:1});
 await (ui.invalidate("models"), ui.clock.advance(2000));
 assert.equal(list.children.length,1);assert.match(textOf(list),/部分成员未完成/);assert(list.children[0].children.some(el=>el.textContent==="重试未完成成员"));
 const failed=list.children[0];await (ui.invalidate("models"), ui.clock.advance(2000));assert.equal(list.children[0],failed);
});

test("validation keeps the editor closed until the new catalog and its result arrive",async()=>{
 const api=fixture(),ui=await launch(api);await openSettings(ui);
 const edit=()=>ui.el("model-list").children[0].children[0];
 await edit().emit("click");await ui.el("model-edit-form").emit("submit");await settle();
 assert.equal(edit().disabled,true);assert.equal(ui.el("model-new").disabled,true);
 await edit().emit("click");assert.equal(ui.el("model-edit-form").hidden,true);
 const saved="模型已保存。检测到网关支持联网搜索和网页抓取。";
 Object.assign(api.models.operations[0],{committed:true,status:"completed",message:saved});
 api.models.catalog.version=2;ui.invalidate("models");await ui.clock.advance(1000);
 assert.equal(ui.el("model-feedback").textContent,saved);
 assert.equal(edit().disabled,false);assert.equal(ui.el("model-new").disabled,false);
 await edit().emit("click");await ui.el("model-edit-form").emit("submit");await settle();
 assert.deepEqual(api.calls.filter(c=>c.path==="/v1/models/change").map(c=>c.body.expected_version),[1,2]);
});

test("submission feedback clears when validation finishes and a new failure stays visible",async()=>{
 const api=fixture(),ui=await launch(api);await openSettings(ui);
 await ui.el("model-list").children[0].children[0].emit("click");
 await ui.el("model-edit-form").emit("submit");await settle();
 assert.equal(ui.el("model-feedback").textContent,"");assert.match(textOf(ui.el("model-operations")),/正在验证/);
 api.models.operations[0].status="failed";api.models.operations[0].message="验证失败，请检查模型地址。";
 await (ui.invalidate("models"), ui.clock.advance(1000));
 assert.equal(ui.el("model-feedback").textContent,"");assert.match(textOf(ui.el("model-operations")),/验证失败，请检查模型地址/);
 assert.doesNotMatch(textOf(ui.el("model-operations")),/完成 0 \/ 等待 0 \/ 失败 0/);
});

test("models have an independent settings tab that remains hidden during background polling",async()=>{
 const api=fixture(),ui=await launch(api);
 await ui.el("open-settings").emit("click");await settle();
 assert.equal(ui.el("general-settings").hidden,false);assert.equal(ui.el("model-settings").hidden,true);
 await ui.el("settings-tab-general").emit("keydown",{key:"ArrowDown"});await settle();
 assert.equal(ui.el("settings-tab-models").getAttribute("aria-selected"),"true");assert.equal(ui.el("model-settings").hidden,false);assert.equal(ui.el("general-settings").hidden,true);
 await ui.el("settings-tab-models").emit("keydown",{key:"ArrowDown"});await settle();
 assert.equal(ui.el("platform-settings").hidden,false);assert.equal(ui.el("model-settings").hidden,true);
 await (ui.invalidate("models"), ui.clock.advance(2000));assert.equal(ui.el("model-settings").hidden,true);
 await ui.el("settings-tab-platforms").emit("keydown",{key:"Home"});assert.equal(ui.el("general-settings").hidden,false);
 await openMember(ui);await ui.el("member-model-progress").emit("click");await ui.el("member-model-settings").emit("click");await settle();
 assert.equal(ui.el("model-settings").hidden,false);assert.equal(ui.el("settings-tab-models").getAttribute("aria-selected"),"true");
});

test("newer completed operations cannot hide older failed or applying changes and retries keep the original ID",async()=>{
 const api=fixture();
 const failed={id:"old-failed",status:"failed",committed:true,message:"旧成员切换失败",members:[{agent_id:"assistant",status:"failed",error:"应用失败"}],completed:0,waiting:0,failed:1};
 api.models.operations=[{id:"latest",status:"completed",members:[]},failed,{id:"waiting",status:"applying",committed:true,members:[],completed:0,waiting:1,failed:0}];
 api.hook=(path,body)=>path==="/v1/models/operation" ? (assert.equal(body.id,failed.id),{...failed,status:"applying"}) : undefined;
 const ui=await launch(api);await openSettings(ui);
 const list=ui.el("model-operations"),row=list.children[0],retry=row.children.find(el=>el.textContent==="重试未完成成员");
 assert.equal(list.children.length,2);assert.match(textOf(row),/旧成员切换失败/);
 retry.focus();api.models.operations[2].waiting=2;await (ui.invalidate("models"), ui.clock.advance(1000));
 assert.equal(list.children[0],row);assert.equal(ui.document.activeElement,retry);
 await retry.emit("click");await settle();
 assert.equal(api.calls.filter(c=>c.path==="/v1/models/change").length,0);
 assert.deepEqual(api.calls.find(c=>c.path==="/v1/models/operation").body.action,"retry");
});

test("touch member details expose target, actual model and a retry bound to the failed operation",async()=>{
 const api=fixture(),member=api.models.members[0];
 member.target_entry_id="B";member.selection={mode:"explicit",entry_id:"B"};member.operation_id="failed-selection";
 api.models.operations=[{id:"failed-selection",status:"failed",committed:true,message:"切换未完成，请重试",members:[{...member,status:"failed",error:"应用失败"}],completed:0,waiting:0,failed:1}];
 api.hook=(path,body)=>path==="/v1/models/operation" ? (assert.equal(body.id,"failed-selection"),api.models.operations[0]) : undefined;
 const ui=await launch(api);await openMember(ui);
 assert.equal(ui.el("agent-controls").hidden,false);assert.equal(ui.el("agent-model-alert").textContent,"模型异常");
 assert.equal(ui.el("member-model-details").hidden,true);
 await ui.el("member-model-progress").emit("click");assert.equal(ui.el("agent-controls").hidden,false);
 assert.equal(ui.el("member-model-progress").getAttribute("aria-expanded"),"true");
 assert.match(ui.el("member-model-target").textContent,/model-B/);assert.match(ui.el("member-model-actual").textContent,/model-A/);
 assert.match(ui.el("member-model-feedback").textContent,/切换未完成/);assert.equal(ui.el("member-model-retry").hidden,false);
 await ui.el("member-model-retry").emit("click");assert.equal(api.calls.find(c=>c.path==="/v1/models/operation").body.action,"retry");
 await ui.el("member-model-progress").emit("click");assert.equal(ui.el("member-model-details").hidden,true);
 await ui.el("agent-tab-platforms").emit("click");assert.equal(ui.el("agent-controls").hidden,true);
 assert.equal(ui.el("agent-tab-profile").getAttribute("aria-selected"),"false");
 assert.equal(api.calls.filter(c=>c.path==="/v1/models/change").length,0);
});

test("model list opens one editor and returning discards its secret without submitting",async()=>{
 const api=fixture(),ui=await launch(api);await openSettings(ui);
 const row=ui.el("model-list").children[0];
 assert.doesNotMatch(textOf(row),/revision|已验证/);
 await row.children[0].emit("click");
 assert.equal(ui.el("model-list-view").hidden,true);assert.equal(ui.el("model-edit-form").hidden,false);
 ui.el("catalog-api-key").value="discard-this-key";
 await ui.el("model-edit-back").emit("click");
 assert.equal(ui.el("catalog-api-key").value,"");assert.equal(ui.el("model-list-view").hidden,false);
 assert.equal(ui.el("model-edit-form").hidden,true);assert.equal(ui.document.activeElement,ui.el("model-new"));
 assert.equal(api.calls.filter(c=>c.path==="/v1/models/change").length,0);
 await ui.el("model-new").emit("click");
 assert.equal(ui.el("model-list-view").hidden,true);assert.equal(ui.el("model-entry-name").value,"");
 assert.equal(ui.el("model-impact").textContent,"");
});

test("model rows use readable conversation names and keep usage separate from editing",async()=>{
 const api=fixture();
 api.hook=path=>path==="/v1/rooms" ? {service_epoch:"manager",operator:"tester",rooms:[{room_id:"A",room_instance:"instance-A",name:"软件开发",members:[{id:"assistant",name:"角色说明",agent_name:"开发助理"}],status:"ready",runtime_status:"ready",service:{room_id:"A",room_instance:"instance-A",service_epoch:"runtime"}}],teams:[]} : undefined;
 api.models.members.push({...api.models.members[0],room_instance:"previous-instance"});
 const ui=await launch(api);await openSettings(ui);
 const row=ui.el("model-list").children[0],usage=row.children.find(el=>el.className==="model-users");
 assert.equal(descendants(row).filter(el=>el.tag==="button").length,1);
 assert.match(textOf(usage),/软件开发 \/ 开发助理 · 跟随默认/);
 assert.match(textOf(usage),/未命名会话 \/ assistant/);
 assert.doesNotMatch(textOf(usage),/instance-A|previous-instance/);
 await usage.emit("click");assert.equal(ui.el("model-edit-form").hidden,true);
 await row.children[0].emit("click");
 assert.equal(ui.el("model-management-actions").hidden,false);
 assert.equal(ui.el("model-default-state").hidden,false);assert.equal(ui.el("model-set-default").hidden,true);
 await ui.el("model-edit-back").emit("click");await ui.el("model-new").emit("click");
 assert.equal(ui.el("model-management-actions").hidden,true);
});

test("automatic model names use the model ID without duplicating it or changing stored aliases",async()=>{
 const api=fixture(),entry=api.models.catalog.entries[0];
 entry.id="daily";entry.name="原默认模型";entry.model_id="deepseek-flash";
 api.models.catalog.default="daily";api.models.members[0].target_entry_id="daily";
 const ui=await launch(api);await openSettings(ui);
 let row=ui.el("model-list").children[0];
 assert.equal(textOf(row).match(/deepseek-flash/g).length,1);assert.doesNotMatch(textOf(row),/原默认模型/);
 assert.equal(entry.name,"原默认模型");
 await row.children[0].emit("click");assert.equal(ui.el("model-entry-name").value,"");
 assert.equal(ui.el("model-entry-name").placeholder,"deepseek-flash");
 await ui.el("model-edit-back").emit("click");entry.name="快速模型";await (ui.invalidate("models"), ui.clock.advance(2000));
 row=ui.el("model-list").children[0];assert.match(textOf(row),/快速模型/);assert.match(textOf(row),/deepseek-flash/);
});

test("blank model display names save the model ID and custom names remain editable",async()=>{
 const api=fixture(),ui=await launch(api);await openSettings(ui);await ui.el("model-new").emit("click");
 ui.el("catalog-model-id").value="deepseek-flash";await ui.el("catalog-model-id").emit("input");
 assert.equal(ui.el("model-entry-name").placeholder,"deepseek-flash");
 ui.el("catalog-api-key").value="private-key";await ui.el("model-edit-form").emit("submit");await settle();
 assert.equal(api.calls.find(c=>c.path==="/v1/models/change").body.entry.name,"deepseek-flash");
});

test("default model changes stay in the editor and keep its captured catalog version",async()=>{
 const api=fixture(),ui=await launch(api);await openSettings(ui);await ui.el("model-list").children[1].children[0].emit("click");
 assert.equal(ui.el("model-default-state").hidden,true);assert.equal(ui.el("model-set-default").hidden,false);
 await ui.el("model-set-default").emit("click");
 const review=()=>ui.el("model-action-review").children.find(el=>el.id==="model-default-confirm");
 assert.ok(review());assert.equal(ui.el("model-list-view").hidden,true);
 api.models.catalog.version=2;ui.invalidate("models");await ui.clock.advance(2000);
 assert.equal(review(),undefined);assert.equal(ui.el("model-set-default").disabled,true);
 assert.equal(api.calls.some(c=>c.path==="/v1/models/change"),false);
 await ui.el("model-edit-back").emit("click");await ui.el("model-list").children[1].children[0].emit("click");
 await ui.el("model-set-default").emit("click");
 api.models.catalog.version=3; // Not yet observed. Never silently rebase a confirmation.
 await review().children.find(el=>el.textContent==="验证并设为默认").emit("click");await settle();
 const sent=api.calls.find(c=>c.path==="/v1/models/change").body;
 assert.equal(sent.kind,"default");assert.equal(sent.entry_id,"B");assert.equal(sent.expected_version,2);assert.equal("api_key" in sent,false);
});

test("a visible model operation only observes invalidations and recovery, with no display poll",async()=>{
 const api=fixture(),ui=await launch(api);await openSettings(ui);
 api.models.operations=[{id:"original",status:"validating",members:[],waiting:0,failed:0,completed:0}];
 ui.invalidate("models");await ui.clock.advance(1000);
 const before=api.calls.filter(c=>c.path==="/v1/models").length;
 for(let i=0;i<4;i++){ui.sources.at(-1).emit("heartbeat");await ui.clock.advance(15000);}
 assert.equal(api.calls.filter(c=>c.path==="/v1/models").length,before);
 assert.equal(api.calls.filter(c=>c.path==="/v1/models/change").length,0);
 api.models.operations[0].status="completed";ui.invalidate("models");await ui.clock.advance(1000);
 assert.equal(ui.el("model-operations").children.length,0);
});

test("member reasoning persists across reopening without changing the catalog or current session", async () => {
 const api=fixture();api.models.catalog.entries[0].reasoning_effort="low";
 api.models.members[0].actual.reasoning_effort="low";
 const catalog=structuredClone(api.models.catalog), actual=structuredClone(api.models.members[0].actual);
 api.hook=(path,body)=>{
  if(path!=="/v1/models/member-reasoning")return;
  assert.equal(body.service_epoch,"manager");assert.equal(body.expected_version,1);
  assert.equal(body.expected_selection_version,api.models.members[0].version);
  assert.equal(body.membership_id,"member-A");assert.equal(body.agent_id,"assistant");
  api.models.members[0].selection.reasoning_effort=body.reasoning_effort;api.models.members[0].version++;
  return structuredClone(api.models.members[0]);
 };
 const ui=await launch(api);await openMember(ui);
 assert.equal(ui.el("member-model").hidden,false);
 assert.equal(ui.el("member-reasoning-summary").textContent,"推理强度低");
 await ui.el("member-model-trigger").emit("click");
 ui.el("member-reasoning-effort").value="4";await ui.el("member-reasoning-effort").emit("change");await settle();
 assert.equal(ui.el("member-reasoning-summary").textContent,"推理强度高");
 assert.equal(ui.el("member-reasoning-feedback").textContent,"已保存");
 assert.deepEqual(api.models.catalog,catalog);assert.deepEqual(api.models.members[0].actual,actual);
 assert.equal(api.calls.some(c=>c.path==="/v1/models/change"),false);
 await ui.el("close-activity").emit("click");await openMember(ui);
 assert.equal(ui.el("member-reasoning-summary").textContent,"推理强度高");
 assert.match(ui.el("member-model-actual").textContent,/推理强度：low/);
 const reopened=await launch(api);await openMember(reopened);
 assert.equal(reopened.el("member-reasoning-summary").textContent,"推理强度高");
 await chooseMemberModel(reopened,"B");
 const changed=api.calls.findLast(c=>c.path==="/v1/models/change");
 assert.equal(changed.body.selection.reasoning_effort,"high");
});

test("member reasoning offers protocol levels and rejects stale edits without replacing the saved choice", async () => {
 const api=fixture();api.models.catalog.entries[0].model_id="deepseek-v4-flash";
 api.models.members[0].selection.reasoning_effort="low";
 api.hook=(path)=>{if(path==="/v1/models/member-reasoning")throw Object.assign(Error("changed"),{code:"conflict"});};
 const ui=await launch(api);await openMember(ui);
 assert.equal(ui.el("member-reasoning-effort").max,"3");
 ui.el("member-reasoning-effort").value="2";await ui.el("member-reasoning-effort").emit("change");await settle();
 assert.equal(ui.el("member-reasoning-summary").textContent,"推理强度低");assert.equal(ui.el("member-reasoning-effort").disabled,false);
 assert.match(ui.el("member-reasoning-feedback").textContent,/刷新后重新选择/);
});

test("member reasoning selection stays visible while saving and returning to default uses an empty override", async () => {
 const api=fixture();let release;
 api.hook=(path,body)=>{if(path!=="/v1/models/member-reasoning")return;return new Promise(resolve=>{release=()=>{
  api.models.members[0].selection.reasoning_effort=body.reasoning_effort;api.models.members[0].version++;resolve({});
 };});};
 const ui=await launch(api);await openMember(ui);
 ui.el("member-reasoning-effort").value="0";const save=ui.el("member-reasoning-effort").emit("change");await settle();
 assert.equal(ui.el("member-reasoning-summary").textContent,"推理关闭");assert.equal(ui.el("member-reasoning-effort").disabled,true);
 assert.equal(ui.el("member-model-trigger").disabled,true);
 release();await save;await settle();
 const reset=ui.el("member-reasoning-default").emit("click");await settle();
 assert.equal(api.calls.findLast(c=>c.path==="/v1/models/member-reasoning").body.reasoning_effort,"");
 release();await reset;await settle();assert.equal(ui.el("member-reasoning-summary").textContent,"推理默认");
});

test("reasoning slider previews without saving, commits on release, and Escape cancels a preview", async () => {
 const api=fixture();api.models.members[0].selection.reasoning_effort="low";
 api.hook=(path,body)=>{if(path!=="/v1/models/member-reasoning")return;
  api.models.members[0].selection.reasoning_effort=body.reasoning_effort;api.models.members[0].version++;return {};
 };
 const ui=await launch(api);await openMember(ui);await ui.el("member-model-trigger").emit("click");
 assert.equal(ui.el("member-model-popover").hidden,false);
 ui.el("member-reasoning-effort").value="4";await ui.el("member-reasoning-effort").emit("input");
 assert.equal(ui.el("member-reasoning-value").textContent,"高");
 assert.equal(api.calls.some(c=>c.path==="/v1/models/member-reasoning"),false);
 ui.invalidate("models");await ui.clock.advance(1000);
 assert.equal(ui.el("member-reasoning-value").textContent,"高");
 await ui.window.emit("keydown",{key:"Escape"});
 assert.equal(ui.el("member-model-popover").hidden,true);
 assert.equal(ui.el("member-reasoning-summary").textContent,"推理强度低");
 assert.equal(ui.el("activity-dialog").open,true);
 await ui.el("member-model-trigger").emit("click");
 ui.el("member-reasoning-effort").value="4";await ui.el("member-reasoning-effort").emit("change");await settle();
 assert.equal(api.calls.filter(c=>c.path==="/v1/models/member-reasoning").length,1);
 assert.equal(api.models.members[0].selection.reasoning_effort,"high");
 await ui.document.emit("pointerdown",{target:ui.el("activity-title")});
 assert.equal(ui.el("member-model-popover").hidden,true);
});

test("combined picker opens a separate model menu, dismisses one layer at a time and exposes Session details", async () => {
 const api=fixture(),ui=await launch(api);await openMember(ui);
 assert.equal(ui.el("member-model-progress").hidden,true);
 await ui.el("member-model-trigger").emit("click");await ui.el("member-model-open-list").emit("click");
 assert.equal(ui.el("member-model-popover").hidden,false);assert.equal(ui.el("member-model-menu").hidden,false);
 assert.equal(selectedMemberModel(ui),"default");
 await ui.el("member-model-menu").emit("keydown",{key:"End"});
 assert.equal(ui.document.activeElement,ui.el("member-model-options").children.at(-1));
 await ui.window.emit("keydown",{key:"Escape"});
 assert.equal(ui.el("member-model-menu").hidden,true);assert.equal(ui.el("member-model-popover").hidden,false);
 assert.equal(ui.document.activeElement,ui.el("member-model-open-list"));
 await ui.window.emit("keydown",{key:"Escape"});
 assert.equal(ui.el("member-model-popover").hidden,true);assert.equal(ui.el("activity-dialog").open,true);
 await ui.el("member-model-trigger").emit("click");await ui.el("member-model-open-list").emit("click");
 await ui.el("member-model-info").emit("click");
 assert.equal(ui.el("member-model-menu").hidden,true);assert.equal(ui.el("member-model-popover").hidden,true);
 assert.equal(ui.el("member-model-details").hidden,false);assert.match(ui.el("member-model-actual").textContent,/model-A/);
 assert.equal(api.calls.some(c=>["/v1/models/change","/v1/models/member-reasoning"].includes(c.path)),false);
});

test("member Computer switch binds identity/version, reconciles a lost receipt and preserves global preference",async()=>{
 const api=fixture();let computer={computer_enabled:false,computer_settings_version:0,global_enabled:false,status:"completed"};
 api.hook=(path,body)=>{
  if(path.startsWith("/v1/members/computer?"))return structuredClone(computer);
  if(path==="/v1/members/computer"){
   assert.equal(body.room_id,"A");assert.equal(body.room_instance,"instance-A");assert.equal(body.agent_id,"assistant");assert.equal(body.membership_id,"member-A");assert.equal(body.service_epoch,"manager");assert.deepEqual(body.caller,{kind:"human",id:"tester"});assert.equal(body.expected_version,0);assert.match(body.operation_id,/^[a-f0-9]{32}$/);
   computer={...computer,computer_enabled:true,computer_settings_version:1,operation_id:body.operation_id,status:"applying"};throw Error("receipt lost");
  }
 };
 const ui=await launch(api);await openMember(ui);
 assert.equal(ui.el("member-computer").hidden,false);assert.equal(ui.el("member-target-summary").textContent,"未启用");
 await ui.el("member-target").emit("click");await ui.el("member-aio-option").emit("click");
 assert.equal(ui.el("member-target-actions").hidden,false);
 assert.equal(api.calls.some(c=>c.path==="/v1/members/computer"),false);
 await ui.el("member-target-save").emit("click");await settle();
 assert.equal(ui.el("member-target-summary").textContent,"Agent 的电脑");assert.equal(ui.el("member-target").disabled,true);assert.match(ui.el("member-computer-status").textContent,/正在应用/);
 computer={...computer,status:"completed",operation_id:undefined};await ui.refresh();await settle();
 assert.equal(ui.el("member-target").disabled,false);assert.equal(ui.el("member-target-summary").textContent,"Agent 的电脑");assert.match(ui.el("member-computer-status").textContent,/等待全局/);
 assert.equal(api.calls.filter(c=>c.path==="/v1/members/computer").length,1);assert.equal(api.calls.some(c=>c.path==="/v1/models/change"),false);
});

test("enabling this Mac refreshes the open member profile without a target write",async()=>{
 const api=fixture();
 let local={name:"Test Mac",enabled:false,version:0,reason:"disabled"};
 api.hook=(path,body)=>{
  if(path.startsWith("/v1/members/computer?"))return {target:"off",status:"completed",computer_settings_version:0,local};
  if(path==="/v1/computer")return {service_epoch:"manager",installation_id:"install",enabled:false,provider:"aio",endpoint:"",max_screens:2,version:1,status:"disabled",operations:[],local};
  if(path==="/v1/computer/local"){
   if(body.action==="permissions")return {accessibility:true,screen_recording:true};
   assert.equal(body.action,"enable");assert.equal(body.expected_version,0);
   local={name:"Test Mac",enabled:true,available:true,version:1};return local;
  }
 };
 const ui=await launch(api);await openMember(ui);
 assert.equal(ui.el("member-local-enable").hidden,false);
 await ui.el("open-settings").emit("click");await ui.el("settings-tab-computer").emit("click");await settle();
 await ui.el("mac-manage").emit("click");await settle();
 await ui.el("mac-enable").emit("click");await settle();
 await ui.el("mac-auth-confirm").emit("click");await settle();
 assert.equal(ui.el("member-local-enable").hidden,true);
 assert.equal(ui.el("member-target-summary").textContent,"未启用");
 assert.equal(api.calls.some(c=>c.path==="/v1/members/computer"),false);
});

const routing={protocol:"openai-completions",model_id:"auto",base_url:"https://models.example/v1",
 profiles:[{value:"economy",label:"经济"},{value:"balanced",label:"均衡"},{value:"quality",label:"高质量"}]};

test("only new models offer the routing preset and switching endpoints clears typed keys",async()=>{
 const api=fixture(),saved=new Map();
 api.models.model_routing={...routing,display_name:"智能选模",initial_profile:"quality"};
 const ui=await launch(api,saved);await openSettings(ui);
 await ui.el("model-list").children[0].children[0].emit("click");
 assert.equal(ui.el("catalog-model-route").hidden,true);
 await ui.el("model-edit-back").emit("click");await ui.el("model-new").emit("click");
 assert.equal(ui.el("catalog-model-route").hidden,false);
 const field=id=>ui.el("catalog-"+id);
 field("base-url").value="https://custom.example/v1";field("model-id").value="custom";
 field("api-key").value="custom-secret";
 await field("model-route").emit("click");
 assert.equal(field("api-key").value,"");
 assert.equal(field("api-key").required,true);
 assert.equal(field("auto-profile").value,"quality");
 assert.equal(field("model-route").hidden,true);
 field("api-key").value="routing-secret";
 field("model-id").value="custom";await field("model-id").emit("input");
 assert.equal(field("base-url").value,routing.base_url);
 assert.equal(field("auto-profile").value,"");
 assert.equal(field("auto-profile-field").hidden,true);
 assert.equal(field("model-route").hidden,false);
 assert.doesNotMatch(JSON.stringify([...saved]),/custom-secret|routing-secret/);
 await field("model-route").emit("click");
 assert.equal(field("api-key").value,"routing-secret");
 field("api-key").value="fixture";
 await ui.el("model-edit-form").emit("submit");await settle();
 const sent=api.calls.find(c=>c.path==="/v1/models/change").body;
 assert.equal(sent.api_key,"fixture");
 assert.equal(sent.entry.model_id,routing.model_id);
 assert.equal(sent.entry.base_url,routing.base_url);
 assert.equal(sent.entry.protocol,routing.protocol);
 assert.equal(sent.entry.auto_profile,"quality");
});

test("online routing uses the server target and drops invalidated choices before persisting the draft",async()=>{
 const api=fixture(),saved=new Map();
 api.models.model_routing=routing;
 const ui=await launch(api,saved);await openSettings(ui);await ui.el("model-new").emit("click");
 const select=ui.el("catalog-auto-profile"),field=ui.el("catalog-auto-profile-field");
 const edit=async(id,value)=>{const input=ui.el("catalog-"+id);input.value=value;await input.emit("input");};
 await edit("model-id","auto");await edit("base-url",routing.base_url+"//");
 assert.equal(field.hidden,true);
 await edit("base-url",routing.base_url+"/");assert.equal(field.hidden,false);assert.equal(select.value,"");
 for(const [id,value] of [["model-id","Auto"],["base-url","https://other.example/v1"]]){
  select.value="economy";await select.emit("change");await edit(id,value);
  assert.equal(field.hidden,true);assert.equal(select.value,"");
  await edit(id,id==="model-id"?"auto":routing.base_url);assert.equal(select.value,"");
 }
 await edit("auto-profile","quality");
 const restored=await launch(api,saved);await openSettings(restored);
 assert.equal(restored.el("catalog-auto-profile").value,"quality");
 api.hook=path=>{if(path==="/v1/models/change")throw Object.assign(Error("请核对档位"),{status:400,code:"request",field:"auto_profile"});};
 restored.el("catalog-api-key").value="test-key";await restored.el("model-edit-form").emit("submit");await settle();
 const sent=api.calls.find(c=>c.path==="/v1/models/change").body;
 assert.equal(sent.entry.auto_profile,"quality");assert.equal(sent.expected_version,1);
 assert.equal(restored.document.activeElement,restored.el("catalog-auto-profile"));
 assert.equal(restored.el("catalog-auto-profile-error").textContent,"请核对档位");
 assert.equal(api.calls.some(c=>c.path.startsWith("/v1/models/operation?")),false);
});

test("an unavailable saved profile survives ordinary edits until explicitly cleared",async()=>{
 const api=fixture(),saved=new Map();
 Object.assign(api.models.catalog.entries[0],{model_id:"auto",base_url:routing.base_url,auto_profile:"balanced"});
 const ui=await launch(api,saved);await openSettings(ui);
 assert.match(textOf(ui.el("model-list")),/balanced.*不可用/);
 await ui.el("model-list").children[0].children[0].emit("click");
 await ui.el("model-entry-name").emit("input");
 const restored=await launch(api,saved);await openSettings(restored);
 const select=restored.el("catalog-auto-profile");
 assert.equal(select.value,"balanced");assert.equal(restored.el("catalog-auto-profile-field").hidden,false);
 assert.match(restored.el("catalog-auto-profile-help").textContent,/清除/);
 await restored.el("model-edit-form").emit("submit");await settle();
 assert.equal(api.calls.some(c=>c.path==="/v1/models/change"),false);
 select.value="";await select.emit("change");assert.equal(restored.el("catalog-auto-profile-field").hidden,true);
 await restored.el("model-edit-form").emit("submit");await settle();
 const sent=api.calls.find(c=>c.path==="/v1/models/change").body;
 assert.equal("auto_profile" in sent.entry,false);assert.equal("api_key" in sent,false);
});

test("model usage and member details distinguish target and frozen routing during rotation",async()=>{
 const api=fixture(),member=api.models.members[0];
 api.models.model_routing=routing;
 Object.assign(api.models.catalog.entries[0],{model_id:"auto",base_url:routing.base_url,auto_profile:"quality"});
 Object.assign(member.actual,{model_id:"auto",auto_profile:"balanced"});
 member.operation_id="changing";
 const ui=await launch(api);await openMember(ui);
 assert.match(ui.el("member-model-target").textContent,/路由档位 高质量/);
 assert.match(ui.el("member-model-actual").textContent,/路由档位 均衡/);
 assert.equal(ui.el("member-model-status").textContent,"应用中");
 await ui.el("close-activity").emit("click");await openSettings(ui);
 const list=()=>textOf(ui.el("model-list"));
 assert.match(list(),/目标路由档位 高质量/);assert.match(list(),/当前 Session auto · 路由档位 均衡 · 等待应用/);
 member.actual.auto_profile="quality";ui.invalidate("models");await ui.clock.advance(2000);
 assert.match(list(),/当前 Session auto · 路由档位 高质量/);
});
