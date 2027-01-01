import { createSessionController, temporaryAuthentication, authenticationMessage } from "../assets/session.mjs";
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import vm from "node:vm";
import { webcrypto } from "node:crypto";
import { randomUUID } from "../assets/random-id.mjs";
import { parseRoomLink } from "../assets/room-links.mjs";
import {parseCollaborationLink,collaborationLink} from "../assets/collaboration-links.mjs";
import * as modelForm from "../assets/model-form.mjs";
import { enterPersonalSpace, personalSpaceError } from "../assets/space-context.mjs";
import { settle } from "./web_app_harness.mjs";

const source = (await readFile(new URL("../assets/access.mjs", import.meta.url), "utf8")).replace(/^import .*;\n/gm, "");
const html = await readFile(new URL("../assets/access.html", import.meta.url), "utf8");

test("password-manager fields cannot fall back to putting credentials in the URL",async()=>{
  assert.match(html,/<form id="login-form"[^>]*method="post"[^>]*action="\/v1\/access\/login"/);
  assert.match(html,/<input id="token"[^>]*autocomplete="current-password"/);
  const app = await readFile(new URL("../assets/index.html",import.meta.url),"utf8");
  for (const id of ["access-settings-form","access-confirm-form"]) {
    assert.match(app,new RegExp(`<form id="${id}"[^>]*method="post"[^>]*action="/v1/access/settings"`));
  }
});

test("login focuses the password field and preserves focus when returning to the page",async()=>{
  const ui=await launch(async()=>({status:401,data:{}}));
  assert.equal(ui.el("token").focused,true);
  assert.doesNotMatch(html,/<input id="token"[^>]*autofocus/);
  const focused = ui.el("token").focusCount;
  ui.el("toggle-token").focus();
  await ui.foreground();
  assert.equal(ui.el("token").focusCount,focused);
});

test("login waits for the session and method before showing or focusing either form",async()=>{
  for (const provider of ["token","opencsg"]) {
    let sessionReply,methodReply;
    const ui=await launch(async path=>{
      if(path==="/v1/access/session")return new Promise(resolve=>{sessionReply=resolve;});
      if(path==="/v1/access/method")return new Promise(resolve=>{methodReply=resolve;});
      throw Error(path);
    });
    for(const id of ["login-form","sso-login-form"]) assert.equal(ui.el(id).hidden,true);
    assert.equal(ui.el("token").focusCount,undefined);
    sessionReply({status:401,data:{}});await settle();
    for(const id of ["login-form","sso-login-form"]) assert.equal(ui.el(id).hidden,true);
    assert.equal(ui.el("token").focusCount,undefined);
    methodReply({status:200,data:provider === "opencsg" ? {method:"external",provider} : {provider}});await settle();
    assert.equal(ui.el("login-form").hidden,provider!=="token");
    assert.equal(ui.el("sso-login-form").hidden,provider==="token");
    assert.equal(ui.el("token").focusCount,provider==="token" ? 1 : undefined);
  }
});

test("local account login enters the authenticated default Space without saving the token",async()=>{
  const writes=[];
  const ui=await launch(async(path,body)=>{
    if(path==="/v1/access/method")return {status:200,data:{method:"token",provider:"local"}};
    if(path==="/v1/access/login"){writes.push(body);return {status:200,data:{deployment_managed:true}};}
    if(path==="/v1/spaces")return {status:200,data:{default_space_id:"mine",spaces:[]}};
    if(path==="/v1/access/enter-space"){writes.push(body);return {status:200,data:{space_id:"mine"}};}
    return {status:401,data:{}};
  });
  assert.equal(ui.el("login-form").hidden,false);
  assert.equal(ui.el("sso-login-form").hidden,true);
  assert.equal(ui.el("login-username").readOnly,false);
  assert.equal(ui.el("login-name-label").hidden,false);
  ui.el("token").value="user-token";
  await ui.el("login-form").emit("submit");
  assert.deepEqual(writes,[{token:"user-token"},{}]);
  assert.equal(ui.el("token").value,"");
  assert.equal(ui.saved.size,0);
  assert.deepEqual(ui.navigation,["/s/mine/"]);
});

test("named local login submits the password only with its account and clears the form secret",async()=>{
  const writes=[];
  const ui=await launch(async(path,body)=>{
    if(path==="/v1/access/method")return {status:200,data:{provider:"local"}};
    if(path==="/v1/access/login")writes.push(body);
    return {status:401,data:{}};
  });
  ui.el("login-username").value="alice";
  ui.el("token").value="fixture password";
  await ui.el("login-form").emit("submit");
  assert.deepEqual(writes,[{name:"alice",password:"fixture password"}]);
  assert.equal(ui.el("token").value,"");
  assert.match(ui.el("login-feedback").textContent,/账号名或密码/);
  assert.equal(ui.saved.size,0);
});

test("OpenCSG starts a same-origin POST then navigates outside the form CSP",async()=>{
  const writes=[];
  const target="https://iam.opencsg.example/login/oauth/authorize?client_id=teamx&state=per-attempt";
  const ui=await launch(async(path,body)=>{
    if(path==="/v1/access/method")return {status:200,data:{method:"external",provider:"opencsg"}};
    if(path==="/v1/access/sso/login"){writes.push(body);return {status:200,data:{login_url:target}};}
    return {status:401,data:{}};
  });
  assert.equal(ui.el("sso-login-form").hidden,false);
  assert.equal(ui.el("login-form").hidden,true);
  assert.equal(ui.el("sso-login-submit").textContent,"使用 OpenCSG 登录");
  assert.match(html,/<form id="sso-login-form"[^>]*method="post"[^>]*action="\/v1\/access\/sso\/login"/);
  await ui.el("sso-login-form").emit("submit");
  assert.equal(writes.length,1);
  assert.deepEqual(ui.navigation,[target]);
});

test("external authentication can replace the provider without changing the login transaction",async()=>{
  for (const [display_name, label] of [[undefined,"使用账号登录"],["Example Login","使用 Example Login 登录"]]) {
    const ui=await launch(async(path)=>path==="/v1/access/method" ? {status:200,data:{method:"external",provider:"fixture",display_name}} : {status:401,data:{}});
    assert.equal(ui.el("sso-login-form").hidden,false);
    assert.equal(ui.el("login-form").hidden,true);
    assert.equal(ui.el("sso-login-submit").textContent,label);
  }
});


test("share entry takes precedence over personal and recovery navigation", async () => {
  for (const marker of ["?return_to=share", "?sso=ok&return_to=share"]) {
    const saved = new Map([["teamx.personal-login", String(Date.now()+60000)], ["teamx.login-recovery",
      JSON.stringify({installation:"host", operator:"alice", path:"/s/" + "a".repeat(32) + "/"})]]);
    const calls = [];
    const ui = await launch(async path => {
      calls.push(path);
      return {status:200, data:{deployment_managed:true, operator:"alice", installation_id:"host"}};
    }, saved, "", marker);
    assert.deepEqual(calls, ["/v1/access/session"]);
    assert.deepEqual(ui.navigation, ["/share#resume"]);
    assert.equal(saved.size, 2);
  }
});

test("a reservation requires an explicit entry and reconciles lost responses without replay", async()=>{
  let writes=0;
  const ui=await launch(async path=>{
    if(path==="/v1/access/session")return {status:200,data:{deployment_managed:true,space_id:"mine"}};
    if(path==="/v1/spaces")return {status:200,data:{default_space_id:"mine",spaces:writes===2?[{id:"mine"}]:[]}};
    if(path==="/v1/access/enter-space"){
      if(++writes===1)return {status:409,data:{code:"busy"}};
      throw Error("lost receipt");
    }
    throw Error(path);
  },new Map(),"","?sso=ok");
  await ui.foreground();
  assert.equal(writes,0);
  assert.equal(ui.el("enter-space").hidden,false);
  assert.equal(ui.el("personal-space").hidden,false);
  await ui.el("enter-space").emit("click");
  assert.match(ui.el("feedback").textContent,/容量/);
  assert.equal(ui.el("login").hidden,true);
  await ui.foreground();
  assert.equal(writes,1);
  assert.deepEqual(ui.navigation,[]);
  await ui.el("enter-space").emit("click");
  assert.equal(writes,2);
  assert.deepEqual(ui.navigation,["/s/mine/"]);
});

test("Gateway failure keeps manual setup available without retrying on foreground", async()=>{
  const writes=[];
  const ui=await launch(async (path,body)=>{
    if(path==="/v1/access/session")return {status:200,data:{operator:"tester",installation_id:"instance"}};
    if(path==="/v1/setup")return {status:200,data:{...initial,runtime_epoch:"epoch",gateway_available:true}};
    writes.push({path,body});
    return {status:503,data:{code:"model_key_unavailable"}};
  });
  await ui.foreground();
  assert.deepEqual(writes,[{path:"/v1/setup/gateway",body:{caller:{kind:"human",id:"tester"},runtime_epoch:"epoch"}}]);
  assert.equal(ui.el("model").hidden,false);
  assert.equal(ui.el("save-model").disabled,false);
  assert.match(ui.el("feedback").textContent,/AI Gateway Key.*手动/);
});

async function launch(api, saved = new Map(), hash = "", search = "") {
  const elements = new Map([...html.matchAll(/id="([^"]+)"/g)].map(([,id])=>[id, {
    value:"",hidden:false,disabled:false,listeners:{},attributes:{},
    replaceChildren(...options){ this.options = options; },
    addEventListener(name,fn){(this.listeners[name] ||= []).push(fn);},
    setAttribute(name,value){this.attributes[name]=value;},removeAttribute(name){delete this.attributes[name];},focus(){this.focused=true;this.focusCount=(this.focusCount || 0)+1;document.activeElement=this;},scrollIntoView(){this.scrolled=true;},
    async emit(name){for(const fn of this.listeners[name] || []) await fn({preventDefault(){}});}
  }]));
  const el = id=>elements.get(id);
  for (const [tag,id] of html.matchAll(/<[^>]+\bid="([^"]+)"[^>]*>/g)) el(id).hidden=/\shidden(?:\s|>)/.test(tag);
  for (const [,id,options] of html.matchAll(/<select\b[^>]*id="([^"]+)"[^>]*>([\s\S]*?)<\/select>/g)) el(id).options=[...options.matchAll(/<option value="([^"]*)"/g)].map(([,value])=>({value,disabled:false}));
  el("reload-model-draft").hidden=true;
  el("setup-progress").hidden=true;
  el("model-form").elements=[...html.matchAll(/<(?:input|select|button) id="([^"]+)"/g)].map(([,id])=>el(id)).filter(field=>![el("login-submit"),el("logout"),el("retry-migration"),el("check-setup-operation"),el("reload-model-draft"),el("toggle-token"),el("token")].includes(field));
  const timers=[],navigation=[],documentEvents=new Map();
  const document={hidden:false,body:{},activeElement:null,getElementById:el,addEventListener:(name,fn)=>{const previous=documentEvents.get(name);documentEvents.set(name,()=>{previous?.();fn();});}};
  let controller;
  vm.runInNewContext(source, {enterPersonalSpace,personalSpaceError,createSessionController,temporaryAuthentication,authenticationMessage,parseRoomLink,parseCollaborationLink,
    installSessionController: options => { controller = createSessionController({...options,setTimer:fn=>timers.push(fn),clearTimer:()=>{}}); controller.start(false); return controller; },
    observeAuthentication:(...args)=>controller?.observe(...args),beforeAuthenticatedRequest:(...args)=>controller?.beforeRequest(...args),...modelForm,randomUUID,URL,crypto:webcrypto, spaceURL:path=>path,spaceStorage:storage=>storage,mountSpacePicker:()=>{},mountSpaceReset:()=>{},
    document,Option:function(text,value){this.textContent=text;this.value=value;},navigator:{onLine:true},
    location:{origin:"http://fixture",pathname:"/access",hash,search,replace:path=>navigation.push(path),assign:path=>navigation.push(path)},addEventListener(){},
    sessionStorage:{getItem:key=>saved.get(key),setItem:(key,value)=>saved.set(key,value),removeItem:key=>saved.delete(key)},
    setTimeout:fn=>timers.push(fn),
    fetch:async(path,options)=>{
      const result=await api(path,options.body ? JSON.parse(options.body) : undefined);
      return {ok:result.status<400,status:result.status,json:async()=>result.data};
    }
  });
  await settle();
  return {el,saved,navigation,async foreground(){documentEvents.get("visibilitychange")();await settle();},async tick(){timers.shift()?.();await settle();}};
}
const initial = {setup_required:true,writable:true,version:0,model:{protocol:"openai-completions",model_id:"fixture-model"}};

test("external first use submits only the authenticated choice and waits for readiness", async()=>{
  const writes=[];
  const ui=await launch(async(path,body)=>{
    if(path==="/v1/access/session")return {status:200,data:{operator:"tester",installation_id:"instance"}};
    if(path==="/v1/setup")return {status:200,data:{...initial,runtime_epoch:"epoch",external_available:true,setup_required:!writes.length}};
    writes.push({path,body});
    return {status:200,data:{status:"saved"}};
  });
  assert.equal(ui.el("external-setup").hidden,false);
  ui.el("api-key").value="private-key";
  await ui.el("setup-external").emit("click");
  assert.deepEqual(writes,[{path:"/v1/setup/external",body:{caller:{kind:"human",id:"tester"},runtime_epoch:"epoch",expected_version:0}}]);
  assert.equal(ui.el("api-key").value,"");
  await ui.tick();
  assert.deepEqual(ui.navigation,["/"]);
});

test("deployment presets leave only missing inputs and match the key page after draft recovery",async()=>{
  const calls=[],defaults={base_url:"https://models.example/v1",model_id:"company-model",api_key_url:"https://console.example/keys"};
  const api=async path=>{
    calls.push(path);
    if(path==="/v1/access/session")return {status:200,data:{operator:"tester"}};
    return {status:200,data:{...initial,model_defaults:defaults,model:{protocol:"openai-completions",base_url:defaults.base_url,model_id:defaults.model_id,input_modalities:["text","image"],max_tokens:32768}}};
  };
  const ui=await launch(api);
  const link=ui.el("key-link"),address=ui.el("base-url");
  assert.equal(ui.el("setup-title").textContent,"设置默认模型");
  assert.equal(ui.el("model-route").hidden,true);
  assert.equal(ui.el("setup-intro").hidden,true);
  assert.equal(ui.el("key-state").textContent,"密钥保存在运行 TeamX 的设备上，下次登录免填。");
  assert.equal(ui.el("base-url-field").hidden,true);
  assert.equal(ui.el("model-id-field").hidden,true);
  assert.equal(ui.el("edit-preset").hidden,false);
  assert.equal(ui.el("edit-preset").attributes["aria-label"],"修改模型和接口地址");
  assert.equal(ui.el("preset-address").textContent,defaults.base_url);
  assert.equal(ui.el("preset-model").textContent,defaults.model_id);
  assert.equal(link.hidden,false);
  assert.equal(link.href,defaults.api_key_url);
  await ui.el("edit-preset").emit("click");
  assert.equal(ui.el("edit-preset").hidden,true);
  assert.equal(ui.el("setup-intro").hidden,false);
  assert.match(ui.el("setup-intro").textContent,/连接信息/);
  assert.equal(ui.el("base-url-field").hidden,false);
  assert.equal(ui.el("model-id-field").hidden,false);
  assert.equal(address.focused,true);
  ui.el("max-tokens").value="8192";await ui.el("max-tokens").emit("input");
  address.value=defaults.base_url+".other";await address.emit("input");
  assert.equal(link.hidden,true);
  assert.equal(ui.el("input-modalities").value,"");
  assert.equal(ui.el("max-tokens").value,"8192");
  const restored=await launch(api,ui.saved);
  assert.equal(restored.el("key-link").hidden,true);
  assert.equal(restored.el("base-url-field").hidden,false);
  restored.el("base-url").value=defaults.base_url+"/";await restored.el("base-url").emit("change");
  assert.equal(restored.el("key-link").hidden,false);
  assert.equal(restored.el("input-modalities").value,"text,image");
  assert.equal(restored.el("max-tokens").value,"8192");
  assert.equal(calls.includes("/v1/access/method"),false);
  delete defaults.model_id;
  delete defaults.api_key_url;
  const partial=await launch(api);
  assert.equal(partial.el("edit-preset").attributes["aria-label"],"修改接口地址");
  assert.equal(partial.el("key-link").hidden,true);
  assert.equal(partial.el("base-url-field").hidden,true);
  assert.equal(partial.el("model-id-field").hidden,false);
});

test("setup reveals rejected preset fields and requires a new key when the gateway changes",async()=>{
  const model={...initial.model,base_url:"https://models.example/v1"};
  const state={...initial,model,model_defaults:model,credential_configured:true,operation:{status:"failed",field:"base_url",message:"检查地址"}};
  const api=async path=>({status:200,data:path==="/v1/access/session"?{operator:"tester"}:state});
  const ui=await launch(api);
  assert.equal(ui.el("base-url-field").hidden,false);
  assert.equal(ui.el("base-url").focused,true);
  assert.equal(ui.el("key-input").hidden,true);
  ui.el("base-url").value="https://other.example/v1";await ui.el("base-url").emit("input");
  assert.equal(ui.el("api-key").required,true);
  assert.equal(ui.el("key-input").hidden,false);
  state.operation.field="protocol";
  const protocol=await launch(api);
  assert.equal(protocol.el("model-advanced").open,true);
  assert.equal(protocol.el("protocol").focused,true);
  assert.equal(protocol.el("setup-intro").hidden,false);
  assert.match(protocol.el("key-state").textContent,/密钥已配置/);
});

test("accepted first-use validation replaces the form with one summary and follows confirmed stages to the app",async()=>{
  let accept,operation,complete=false;const writes=[];
  const ui=await launch(async(path,body)=>{
    if(path==="/v1/access/session")return {status:200,data:{operator:"tester",installation_id:"instance"}};
    if(path==="/v1/setup/model"){writes.push(body);return new Promise(resolve=>{accept=()=>{operation={operation_id:body.request_id,status:"validating",message:"technical validation details"};resolve({status:202,data:operation});};});}
    return {status:200,data:{...initial,setup_required:!complete,operation}};
  });
  ui.el("model-id").value="my-model";ui.el("base-url").value="https://model.invalid/v1";ui.el("api-key").value="private-key";
  ui.el("model-advanced").open=true;
  const submitting=ui.el("model-form").emit("submit");await settle();
  assert.equal(ui.el("setup-editor").hidden,false);assert.equal(ui.el("save-model").textContent,"正在提交…");assert.equal(ui.el("check-setup-operation").hidden,true);
  accept();await submitting;
  assert.equal(ui.el("setup-editor").hidden,true);assert.equal(ui.el("setup-progress").hidden,false);
  assert.equal(ui.el("setup-title").hidden,true);assert.equal(ui.el("model").attributes["aria-labelledby"],"setup-progress-title");assert.equal(ui.el("setup-help").hidden,true);
  assert.equal(ui.el("setup-summary-model").textContent,"my-model");assert.equal(ui.el("setup-summary-address").textContent,"https://model.invalid/v1");
  assert.equal(ui.el("setup-progress-title").textContent,"正在验证模型…");assert.equal(ui.el("feedback").textContent,"");assert.equal(ui.el("check-setup-operation").hidden,true);
  operation.status="saved";await ui.tick();assert.equal(ui.el("setup-progress-title").textContent,"正在准备助理…");assert.equal(ui.el("check-setup-operation").hidden,true);
  complete=true;await ui.tick();assert.deepEqual(ui.navigation,["/"]);assert.equal(writes.length,1);
});

test("only uncertain progress exposes a state check and a confirmed failure restores the original fields",async()=>{
  let operation,offline=false;const writes=[];
  const ui=await launch(async(path,body)=>{
    if(path==="/v1/access/session")return {status:200,data:{operator:"tester",installation_id:"instance"}};
    if(path==="/v1/setup/model"){writes.push(body);operation={operation_id:body.request_id,status:"validating"};return {status:202,data:operation};}
    if(offline)throw Error("network unavailable");
    return {status:200,data:{...initial,operation}};
  });
  ui.el("model-id").value="my-model";ui.el("context-window").value="128000";ui.el("api-key").value="private-key";
  await ui.el("model-form").emit("submit");offline=true;await ui.tick();
  assert.equal(ui.el("setup-editor").hidden,true);assert.equal(ui.el("setup-progress").attributes["data-state"],"unknown");assert.equal(ui.el("check-setup-operation").hidden,false);
  assert.equal(ui.el("setup-help").hidden,false);
  await ui.el("check-setup-operation").emit("click");assert.equal(writes.length,1);assert.equal(ui.el("save-model").disabled,true);
  offline=false;operation={...operation,status:"failed",field:"reasoning_effort",message:"请调整推理强度后重试。"};await ui.tick();
  assert.equal(ui.el("setup-editor").hidden,false);assert.equal(ui.el("setup-progress").hidden,true);assert.equal(ui.el("check-setup-operation").hidden,true);
  assert.equal(ui.el("setup-title").hidden,false);assert.equal(ui.el("model").attributes["aria-labelledby"],"setup-title");assert.equal(ui.el("setup-help").hidden,false);
  assert.equal(ui.el("model-id").value,"my-model");assert.equal(ui.el("context-window").value,"128000");assert.equal(ui.el("api-key").value,"");
  assert.equal(ui.el("model-advanced").open,true);assert.equal(ui.el("reasoning-effort").focused,true);
});

test("first-use field rejection opens advanced settings, keeps the reason visible and permits a corrected explicit retry",async()=>{
  const writes=[];let operation;
  const message="DeepSeek 模型不支持 minimal 推理强度，请选择默认或 low。";
  const ui=await launch(async(path,body)=>{
    if(path==="/v1/access/session") return {status:200,data:{operator:"tester",installation_id:"instance"}};
    if(path==="/v1/setup/model") {
      writes.push(body);
      if(writes.length===1) return {status:400,data:{code:"request",field:"reasoning_effort",message}};
      operation={operation_id:body.request_id,status:"validating"};return {status:202,data:operation};
    }
    return {status:200,data:{...initial,operation}};
  });
  ui.el("model-id").value="deepseek-v4.1-flash-1017";await ui.el("model-id").emit("input");
  assert.equal(ui.el("reasoning-effort").options.find(o=>o.value==="minimal").disabled,true);
  // A restored older draft keeps its incompatible choice visible for correction.
  ui.el("reasoning-effort").value="minimal";ui.el("api-key").value="private-rejected-key";
  await ui.el("model-form").emit("submit");
  assert.equal(ui.el("model-advanced").open,true);assert.equal(ui.el("reasoning-effort").attributes["aria-invalid"],"true");
  assert.equal(ui.el("reasoning-effort-error").textContent,message);assert.equal(ui.el("reasoning-effort-error").hidden,false);
  assert.equal(ui.el("reasoning-effort").focused,true);assert.equal(ui.el("reasoning-effort").scrolled,true);
  assert.equal(ui.el("feedback").attributes["data-state"],"error");assert.equal(ui.el("save-model").disabled,false);
  await ui.foreground();assert.equal(ui.el("feedback").textContent,message);
  assert.doesNotMatch(JSON.stringify([...ui.saved]),/private-rejected-key/);
  ui.el("reasoning-effort").value="low";await ui.el("reasoning-effort").emit("change");
  assert.equal(ui.el("reasoning-effort-error").hidden,true);assert.equal(ui.el("reasoning-effort").attributes["aria-invalid"],undefined);
  ui.el("api-key").value="private-retry-key";await ui.el("model-form").emit("submit");
  assert.equal(writes.length,2);assert.notEqual(writes[0].request_id,writes[1].request_id);assert.equal(writes[1].reasoning_effort,"low");
});

test("first-use asynchronous authentication failure exposes key replacement and visible field guidance",async()=>{
  const ui=await launch(async path=>({status:200,data:path==="/v1/access/session" ? {operator:"tester",installation_id:"instance"} : {...initial,credential_configured:true,operation:{operation_id:"old-operation",status:"failed",field:"api_key",message:"模型服务拒绝了身份验证，请检查 API Key。"}}}));
  assert.equal(ui.el("key-input").hidden,false);assert.equal(ui.el("api-key").required,true);
  assert.equal(ui.el("api-key").attributes["aria-invalid"],"true");assert.equal(ui.el("api-key-error").hidden,false);
  assert.equal(ui.el("feedback").attributes.role,"alert");assert.match(ui.el("feedback").textContent,/API Key/);
});

test("an explicit field rejection stays visible even when subsequent setup reads are offline",async()=>{
  let offline=false;
  const ui=await launch(async(path)=>{
    if(path==="/v1/access/session")return {status:200,data:{operator:"tester",installation_id:"instance"}};
    if(path==="/v1/setup/model"){offline=true;return {status:400,data:{code:"request",field:"base_url",message:"请填写完整的接口地址。"}};}
    if(offline)throw Error("offline after rejection");
    return {status:200,data:initial};
  });
  ui.el("api-key").value="private-key";await ui.el("model-form").emit("submit");
  assert.equal(ui.el("save-model").disabled,false);assert.equal(ui.el("check-setup-operation").hidden,true);
  assert.equal(ui.el("base-url-error").hidden,false);assert.match(ui.el("feedback").textContent,/接口地址/);
  assert.equal(ui.el("feedback").attributes["data-state"],"error");
});

test("first-use unknown submission survives failed reconciliation and reload without a second write",async()=>{
  const writes=[];let offline=false,operation;
  const api=async(path,body)=>{
    if(path==="/v1/access/session") return {status:200,data:{operator:"tester",installation_id:"instance"}};
    if(path==="/v1/setup/model") {writes.push(body);offline=true;operation={operation_id:body.request_id,status:"validating"};throw Error("lost receipt");}
    if(offline) throw Error("offline");
    return {status:200,data:{...initial,operation}};
  };
  const ui=await launch(api);
  assert.equal(ui.el("feedback").textContent,"");
  ui.el("api-key").value="private-fixture-key";await ui.el("toggle-key").emit("click");
  assert.equal(ui.el("api-key").type,"text");assert.equal(ui.el("api-key").value,"private-fixture-key");
  await ui.el("model-form").emit("submit");
  assert.equal(ui.el("api-key").type,"password");assert.equal(ui.el("api-key").value,"");
  assert.equal(ui.el("save-model").disabled,true);assert.equal(ui.el("reload-model-draft").disabled,true);
  assert.equal(ui.el("setup-editor").hidden,true);assert.equal(ui.el("check-setup-operation").hidden,false);
  await ui.el("model-form").emit("submit");await ui.el("reload-model-draft").emit("click");await ui.tick();
  assert.equal(writes.length,1);assert.doesNotMatch(JSON.stringify([...ui.saved]),/private-fixture-key/);
  assert.match(JSON.stringify([...ui.saved]),new RegExp(writes[0].request_id));
  const disconnected=await launch(api,ui.saved);
  assert.equal(disconnected.el("setup-editor").hidden,true);assert.equal(disconnected.el("setup-progress").attributes["data-state"],"unknown");assert.equal(disconnected.el("save-model").disabled,true);
  assert.equal(writes.length,1);
  offline=false;
  const reopened=await launch(api,ui.saved);
  assert.equal(reopened.el("save-model").disabled,true);assert.equal(writes.length,1);
  operation={...operation,status:"saved"};await reopened.tick();assert.equal(reopened.el("save-model").disabled,true);
  assert.equal(reopened.el("setup-progress-title").textContent,"正在准备助理…");assert.equal(reopened.el("check-setup-operation").hidden,true);
  operation={...operation,status:"failed",message:"服务重启中断，请重新验证"};await reopened.tick();
  assert.equal(reopened.el("save-model").disabled,false);assert.match(reopened.el("feedback").textContent,/服务重启/);
  assert.equal(reopened.el("setup-editor").hidden,false);assert.equal(reopened.el("setup-progress").hidden,true);
  assert.doesNotMatch(JSON.stringify([...ui.saved]),new RegExp(writes[0].request_id));
});

test("first-use authoritative absence releases the draft only for a new explicit submission",async()=>{
  const writes=[];let offline=false;
  const api=async(path,body)=>{
    if(path==="/v1/access/session")return {status:200,data:{operator:"tester",installation_id:"instance"}};
    if(path==="/v1/setup/model"){writes.push(body);offline=true;throw Error("connection lost before admission");}
    if(offline)throw Error("offline");
    return {status:200,data:initial};
  };
  const ui=await launch(api);ui.el("api-key").value="key";await ui.el("model-form").emit("submit");
  offline=false;await ui.tick();
  assert.equal(ui.el("save-model").disabled,false);assert.equal(writes.length,1);
  ui.el("api-key").value="key";await ui.el("model-form").emit("submit");
  assert.equal(writes.length,2);assert.notEqual(writes[0].request_id,writes[1].request_id);
});

test("a setup read started before submission cannot settle the newer uncertain write",async()=>{
  let delayRead=false,offline=false,release;const writes=[];
  const api=async(path,body)=>{
    if(path==="/v1/access/session")return {status:200,data:{operator:"tester",installation_id:"instance"}};
    if(path==="/v1/setup/model"){writes.push(body);offline=true;throw Error("unknown receipt");}
    if(offline)throw Error("offline");
    if(delayRead)return new Promise(resolve=>{release=()=>resolve({status:200,data:initial});});
    return {status:200,data:initial};
  };
  const ui=await launch(api);delayRead=true;await ui.foreground();assert.equal(typeof release,"function");
  ui.el("api-key").value="key";await ui.el("model-form").emit("submit");
  release();await settle();
  assert.equal(ui.el("save-model").disabled,true);
  assert.match(JSON.stringify([...ui.saved]),new RegExp(writes[0].request_id));
  await ui.el("model-form").emit("submit");assert.equal(writes.length,1);
});


test("login preserves fixed platform and Room return fragments and performs no authorization write",async()=>{
  for(const hash of ["#platform-connection="+encodeURIComponent(JSON.stringify({operation_id:"original"})),"#platform-settings","#room/saved/"+"a".repeat(32),collaborationLink({installation_id:"installation",room_id:"original",room_instance:"original-instance",assignment_id:"assignment",kind:"review",object_id:"original-review"}),"#collaboration/%broken","#https://attacker.invalid"]){
    let logged=false;const writes=[];
    const ui=await launch(async(path,body)=>{
      if(body)writes.push({path,body});
      if(path==="/v1/access/login"){logged=true;return {status:200,data:{}};}
      if(path==="/v1/access/session")return {status:logged?200:401,data:{operator:"tester",installation_id:"instance"}};
      if(path==="/v1/setup")return {status:200,data:{setup_required:false}};
      throw Error(path);
    },new Map(),hash);
    ui.el("token").value="management-token";await ui.el("login-form").emit("submit");await settle();
    assert.deepEqual(ui.navigation,["/"+(hash.startsWith("#platform-") || parseRoomLink(hash) || parseCollaborationLink(hash)?hash:"")]);
    assert.deepEqual(writes.map(v=>v.path),["/v1/access/login"]);
  }
});

test("share login accepts only a canonical time-limited fragment and clears it on return", async t => {
  const {rememberShare, resumeShare} = await import("../assets/share-links.mjs");
  const values = new Map();
  const previous = Object.getOwnPropertyDescriptor(globalThis, "sessionStorage");
  t.after(() => {
    if (previous) Object.defineProperty(globalThis, "sessionStorage", previous);
    else delete globalThis.sessionStorage;
  });
  Object.defineProperty(globalThis,"sessionStorage",{configurable:true,value:{
    setItem:(key,value)=>values.set(key,value),getItem:key=>values.get(key),removeItem:key=>values.delete(key)
  }});
  const fragment = "v1." + "a".repeat(32) + "." + "A".repeat(43);
  for (const value of [fragment.slice(0,-1)+"B",fragment+"?next=home",fragment.replace("v1","v2"),"https://other.test"]) {
    assert.equal(rememberShare(value),false);
    assert.equal(values.size,0);
  }
  assert.ok(rememberShare(fragment));
  assert.equal(resumeShare(),fragment);
  assert.equal(resumeShare(),"");
  assert.ok(rememberShare(fragment));
  t.mock.method(Date,"now",() => Number.MAX_SAFE_INTEGER);
  assert.equal(resumeShare(),"");
  assert.equal(values.size,0);
  Object.defineProperty(globalThis,"sessionStorage",{get(){throw Error("blocked")}});
  assert.equal(rememberShare(fragment),false);
  assert.equal(resumeShare(),"");
});

test("first use offers routing without changing the deployment preset or its credential scope", async()=>{
  const model={...initial.model,base_url:"https://gateway.example/v1",input_modalities:["text","image"],max_tokens:8192};
  const routing={protocol:model.protocol,base_url:model.base_url,model_id:"router",display_name:"智能选模",
    description:"自动选择模型",initial_profile:"normal",profiles:[{value:"small",label:"轻量"},{value:"normal",label:"常规",description:"适合日常任务"}]};
  const state={...initial,model,model_defaults:model,model_routing:routing,credential_configured:true};
  const writes=[];
  const api=async(path,body)=>{
    if(path==="/v1/access/session")return {status:200,data:{operator:"tester"}};
    if(path==="/v1/setup/model"){
      writes.push(body);
      return {status:400,data:{code:"request",field:"auto_profile",message:"档位不可用"}};
    }
    return {status:200,data:state};
  };
  const ui=await launch(api);
  assert.equal(ui.el("model-route").hidden,false);
  assert.equal(ui.el("model-route").textContent,"使用 "+routing.display_name);
  assert.equal(ui.el("model-id-field").hidden,false);
  assert.equal(ui.el("model-id").value,model.model_id);
  assert.equal(ui.el("auto-profile").value,"");
  await ui.el("model-route").emit("click");
  assert.equal(ui.el("preset-address").textContent,model.base_url);
  assert.equal(ui.el("model-id").value,routing.model_id);
  assert.equal(ui.el("model-id-field").hidden,false);
  assert.equal(ui.el("key-input").hidden,true);
  assert.equal(ui.el("auto-profile").value,"normal");
  assert.deepEqual(ui.el("auto-profile").options.map(p=>p.textContent),["不指定","轻量","常规 · 适合日常任务"]);
  assert.match(ui.el("auto-profile-help").textContent,/自动选择模型/);
  ui.el("auto-profile").value="small";await ui.el("auto-profile").emit("change");
  const restored=await launch(api,ui.saved);
  assert.equal(restored.el("auto-profile").value,"small");
  assert.equal(restored.el("model-id-field").hidden,false);
  assert.equal(restored.el("model-route").textContent,"恢复默认模型");
  await restored.el("model-route").emit("click");
  assert.equal(restored.el("model-id").value,model.model_id);
  assert.equal(Number(restored.el("max-tokens").value),model.max_tokens);
  assert.equal(restored.el("input-modalities").value,"text,image");
  assert.equal(restored.el("auto-profile-field").hidden,true);
  assert.equal(writes.length,0);
  await ui.el("model-form").emit("submit");
  assert.equal(writes[0].model_id,"router");
  assert.equal(writes[0].auto_profile,"small");
  for(const key of ["api_key","max_tokens","input_modalities"])assert.equal(key in writes[0],false);
});

test("first use waits for routing options, preserves the preset and restores an explicit draft without its key", async()=>{
  const model={...initial.model,base_url:"https://gateway.example/v1"};
  const routing={...model,model_id:"auto",profiles:[{value:"balanced",label:"均衡"},{value:"quality",label:"高质量"}]};
  const state={...initial,model,model_defaults:model,model_routing:routing};
  const writes=[];
  const api=async(path,body)=>{
    if(path==="/v1/access/session")return {status:200,data:{operator:"tester"}};
    if(path==="/v1/setup/model"){
      writes.push(body);
      return {status:400,data:{code:"request",field:"auto_profile",message:"档位不可用"}};
    }
    return {status:200,data:state};
  };
  const ui=await launch(api);
  assert.equal(ui.el("preset-model").textContent,model.model_id);
  assert.equal(ui.el("auto-profile-field").hidden,true);
  await ui.el("edit-preset").emit("click");
  ui.el("model-id").value="auto";await ui.el("model-id").emit("input");
  assert.equal(ui.el("auto-profile-field").hidden,false);
  assert.deepEqual(ui.el("auto-profile").options.map(p=>p.textContent),["不指定","均衡","高质量"]);
  assert.equal(ui.el("auto-profile").value,"");
  ui.el("api-key").value="private-draft-key";
  ui.el("auto-profile").value="balanced";await ui.el("auto-profile").emit("change");
  assert.doesNotMatch(JSON.stringify([...ui.saved]),/private-draft-key/);
  let finish;
  const restored=await launch(path=>path==="/v1/setup" ? new Promise(resolve=>{finish=resolve;}) : api(path),ui.saved);
  assert.equal(restored.el("auto-profile-field").hidden,true);
  finish({status:200,data:state});await settle();
  assert.equal(restored.el("auto-profile").value,"balanced");
  assert.equal(restored.el("api-key").value,"");
  const stale=await launch(path=>path==="/v1/setup" ? {status:200,data:{...state,version:1}} : api(path),new Map(ui.saved));
  assert.equal(stale.el("auto-profile").value,"balanced");
  assert.equal(stale.el("save-model").disabled,true);
  await stale.el("reload-model-draft").emit("click");
  assert.equal(stale.el("auto-profile-field").hidden,true);
  assert.equal(stale.el("save-model").disabled,false);
  ui.el("api-key").value="local-key";await ui.el("model-form").emit("submit");
  assert.equal(writes[0].auto_profile,"balanced");
  assert.equal(ui.el("auto-profile").focused,true);
  assert.equal(ui.el("auto-profile-error").textContent,"档位不可用");
  ui.el("protocol").value="deepseek-messages";await ui.el("protocol").emit("change");
  assert.equal(ui.el("auto-profile-field").hidden,true);
  assert.equal(ui.el("auto-profile-error").hidden,true);
  ui.el("protocol").value=model.protocol;await ui.el("protocol").emit("change");
  assert.equal(ui.el("auto-profile").value,"");
  await ui.el("model-form").emit("submit");
  assert.equal("auto_profile" in writes[1],false);
});
