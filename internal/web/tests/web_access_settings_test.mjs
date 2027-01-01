import {test} from "node:test";
import assert from "node:assert/strict";
import {readFile} from "node:fs/promises";
import {createAccessSettings} from "../assets/features/access-settings.mjs";

const html = await readFile(new URL("../assets/index.html",import.meta.url),"utf8");
const passwordPolicy = JSON.parse(await readFile(new URL("../../room/access_password_policy.json",import.meta.url),"utf8"));
async function launch(api,localAccount="") {
  const fields=new Map([...html.matchAll(/id="([^"]+)"/g)].map(([,id])=>[id,{value:"",checked:false,hidden:false,type:"password",open:false,dataset:{},attributes:{},setAttribute(name,value){this.attributes[name]=value;},listeners:{},addEventListener(name,fn){this.listeners[name]=fn;},async emit(name,data){await this.listeners[name]?.({preventDefault(){},target:this,...data});},focus(){},select(){},showModal(){this.open=true;},close(){this.open=false;this.listeners.close?.();}}]));
  const events={},writes=[],copied=[],navigation=[],timers=new Map();
  const ui=createAccessSettings({env:{setTimeout:(fn)=>{timers.set(fn,fn);return fn;},clearTimeout:id=>timers.delete(id),document:{activeElement:fields.get("access-settings-save")},request:async(path,body)=>{if(body)writes.push({path,body:structuredClone(body)});return api(path,body);},window:{navigator:{clipboard:{writeText:async value=>copied.push(value)}},location:{assign:path=>navigation.push(path),replace:path=>navigation.push(path)},addEventListener:(name,fn)=>events[name]=fn}},runtime:{$:id=>fields.get(id),state:{operator:"owner",localAccount}}});
  ui.mount();await ui.load();
  return {ui,el:id=>fields.get(id),events,writes,copied,navigation};
}
const initial={version:1,login_enabled:false,remote_enabled:false,public_base_url:"",remote_active:false,writable:true,password_policy:passwordPolicy};
const active={...initial,login_enabled:true};
const settle=async()=>{for(let i=0;i<5;i++)await new Promise(resolve=>setImmediate(resolve));};
async function clickBackdrop(view) {
  const dialog=view.el("access-confirm-dialog"),outside={button:0,clientX:0,clientY:0};
  dialog.getBoundingClientRect=()=>({left:10,top:10,right:400,bottom:300});
  await dialog.emit("pointerdown",outside);await dialog.emit("click",outside);
}

test("managed background service explains its required login boundary",async()=>{
  const view=await launch(async()=>({...active,login_required:true}));
  assert.equal(view.el("access-login-enabled").disabled,true);
  assert.match(view.el("access-login-hint").textContent,/后台服务需要登录验证/);
  assert.equal(view.writes.length,0);
});

test("managed restart guidance survives reopening and copying until settings take effect",async()=>{
  const command="sudo teamx service restart";
  let data={...active,login_required:true};
  const view=await launch(async(_,body)=>{
    if(body) data={...data,access_mode:"lan",port:body.port,restart_required:true,restart_command:command};
    return data;
  });
  assert.equal(view.el("access-restart").hidden,true);
  await view.el("access-mode-lan").emit("change");
  await view.el("access-settings-form").emit("submit");
  view.el("access-current-token").value="current-token";
  await view.el("access-confirm-form").emit("submit");
  assert.equal(view.el("access-restart").hidden,false);
  assert.equal(view.el("access-restart-actions").hidden,false);
  assert.equal(view.el("access-restart-command").textContent,command);
  await view.el("access-restart-copy").emit("click");
  assert.deepEqual(view.copied,[command]);
  assert.match(view.el("access-settings-feedback").textContent,/重新登录/);
  await view.ui.load();
  assert.equal(view.el("access-restart").hidden,false);
  assert.equal(view.el("access-restart-command").textContent,command);
  assert.equal(view.el("access-restart-result").textContent,"");
  data={...data,restart_required:false,restart_command:undefined};
  await view.ui.load();
  assert.equal(view.el("access-restart").hidden,true);
  assert.equal(view.writes.length,1);
});

test("first-use generates a copyable candidate and saves without an old-token confirmation",async()=>{
  const token="random-token-with-enough-length";
  const view=await launch(async(path,body)=>path.endsWith("generate")?{token}:body?{...active,version:2}:initial);
  assert.equal(view.el("access-settings-save").disabled,true);
  view.el("access-login-enabled").checked=true;await view.el("access-login-enabled").emit("change");await settle();
  assert.deepEqual(view.writes.map(v=>v.path),["/v1/access/settings/generate"]);
  assert.equal(view.el("access-new-token").value,token);
  await view.el("access-token-copy").emit("click");assert.deepEqual(view.copied,[token]);
  await view.el("access-settings-form").emit("submit");
  assert.equal(view.writes[1].body.token,token);assert.equal(view.writes[1].body.expected_version,1);
  assert.equal(view.writes[1].body.current_token,undefined);
  assert.equal(view.el("access-confirm-dialog").open,false);
  assert.equal(view.el("access-new-token").value,"");assert.equal(view.el("access-current-token").value,"");
  assert.equal(view.el("access-token-summary").hidden,false);assert.equal(view.el("access-token-fields").hidden,true);
  assert.equal(view.el("access-draft-hint").hidden,true);
});

test("unchecking login only marks a draft; save opens a cancellable verification without a write",async()=>{
  const view=await launch(async()=>active);
  assert.equal(view.el("access-token-summary").hidden,false);assert.equal(view.el("access-token-fields").hidden,true);
  assert.equal(view.el("access-confirm-dialog").open,false);
  view.el("access-login-enabled").checked=false;await view.el("access-login-enabled").emit("change");
  assert.equal(view.el("access-draft-hint").hidden,false);assert.equal(view.el("access-token-fields").hidden,true);
  assert.equal(view.writes.length,0);
  for (const dismiss of [()=>view.el("access-confirm-cancel").emit("click"),()=>clickBackdrop(view)]) {
    await view.el("access-settings-form").emit("submit");
    assert.equal(view.el("access-confirm-dialog").open,true);assert.equal(view.el("access-confirm-title").textContent,"关闭登录验证");
    assert.equal(view.writes.length,0);
    view.el("access-current-token").value="private-proof";await dismiss();
    assert.equal(view.el("access-confirm-dialog").open,false);assert.equal(view.el("access-current-token").value,"");
    assert.equal(view.el("access-draft-hint").hidden,false);assert.equal(view.writes.length,0);
  }
});

test("failed proof stays inside confirmation and a corrected proof applies the original draft",async()=>{
  const view=await launch(async(path,body)=>{
    if(!body)return active;
    if(body.current_token!=="correct-current-token"){const e=new Error("wrong proof");e.code="current_token_required";throw e;}
    return {...initial,version:2};
  });
  view.el("access-login-enabled").checked=false;await view.el("access-login-enabled").emit("change");
  await view.el("access-settings-form").emit("submit");
  view.el("access-current-token").value="wrong";await view.el("access-confirm-form").emit("submit");
  assert.equal(view.writes[0].body.current_token,"wrong");assert.equal(view.writes[0].body.login_enabled,false);
  assert.match(view.el("access-confirm-feedback").textContent,/当前密码不正确/);
  assert.equal(view.el("access-confirm-dialog").open,true);assert.equal(view.el("access-current-token").value,"");
  view.el("access-current-token").value="correct-current-token";await view.el("access-confirm-form").emit("submit");
  assert.equal(view.el("access-confirm-dialog").open,false);assert.equal(view.el("access-current-token").value,"");
  assert.equal(view.el("access-draft-hint").hidden,true);assert.match(view.el("access-settings-feedback").textContent,/免登录/);
});

test("replacing a token prepares a candidate with the session and verifies once at final save",async()=>{
  const candidate="new-memorable-access-token";
  const view=await launch(async(path,body)=>path.endsWith("generate")?{token:candidate}:body?{...active,version:2}:active);
  await view.el("access-token-change").emit("click");await settle();
  assert.equal(view.writes.length,1);assert.equal(view.writes[0].body.current_token,undefined);
  assert.equal(view.el("access-token-summary").hidden,true);assert.equal(view.el("access-new-token").value,candidate);
  await view.el("access-settings-form").emit("submit");
  assert.equal(view.writes.length,1);assert.equal(view.el("access-confirm-title").textContent,"修改密码");
  await view.el("access-confirm-dialog").emit("cancel");
  assert.equal(view.el("access-confirm-dialog").open,false);assert.equal(view.el("access-new-token").value,candidate);
  await view.el("access-settings-form").emit("submit");
  view.el("access-current-token").value="original-current-token";await view.el("access-confirm-form").emit("submit");
  assert.equal(view.writes[1].body.token,candidate);assert.equal(view.writes[1].body.current_token,"original-current-token");
  assert.equal(view.el("access-token-summary").hidden,false);assert.equal(view.el("access-new-token").value,"");
});

test("remote access forces login and its initial save does not request a nonexistent old token",async()=>{
  const view=await launch(async(path,body)=>path.endsWith("generate")?{token:"sufficiently-long-random-token"}:body?{...active,version:2,remote_enabled:true,public_base_url:body.public_base_url,restart_required:true}:initial);
  view.el("access-mode-proxy").checked=true;await view.el("access-mode-proxy").emit("change");await settle();
  assert.equal(view.el("access-login-enabled").checked,true);assert.equal(view.el("access-login-enabled").disabled,true);
  view.el("access-public-url").value="https://assistant.example.com";
  await view.el("access-settings-form").emit("submit");
  assert.equal(view.writes.at(-1).body.public_base_url,"https://assistant.example.com");assert.equal(view.el("access-confirm-dialog").open,false);
  assert.equal(view.el("access-restart").hidden,false);
  assert.match(view.el("access-restart-hint").textContent,/手动重启/);
  assert.equal(view.el("access-restart-actions").hidden,true);
  assert.match(view.el("access-settings-feedback").textContent,/重新登录/);
});

test("LAN draft locks login, shows pending addresses and never submits hidden proxy settings",async()=>{
  const view=await launch(async(path,body)=>path.endsWith("generate")?{token:"sufficiently-long-random-token"}:body?{...active,version:2,access_mode:"lan",active_mode:"local",port:body.port,lan_hosts:["192.168.1.10"],remote_enabled:true,restart_required:true}:{...initial,port:"8088",lan_hosts:["192.168.1.10"]});
  assert.equal(view.el("access-mode-local").checked,true);
  assert.equal(view.el("access-connection-fields").hidden,true);
  view.el("access-public-url").value="https://old-proxy.invalid";
  view.el("access-mode-lan").checked=true;await view.el("access-mode-lan").emit("change");await settle();
  assert.equal(view.el("access-mode-local").checked,false);
  assert.equal(view.el("access-login-enabled").checked,true);
  assert.equal(view.el("access-login-enabled").disabled,true);
  assert.equal(view.el("access-lan-fields").hidden,false);
  assert.equal(view.el("access-proxy-fields").hidden,true);
  assert.equal(view.el("access-public-url").required,false);
  view.el("access-port").value="8090";await view.el("access-port").emit("input");
  assert.equal(view.el("access-lan-addresses").value,"http://192.168.1.10:8090");
  assert.match(view.el("access-lan-address-label").textContent,/待生效/);
  await view.el("access-lan-copy").emit("click");
  assert.deepEqual(view.copied,["http://192.168.1.10:8090"]);
  await view.el("access-settings-form").emit("submit");
  assert.equal(view.writes.at(-1).body.access_mode,"lan");
  assert.equal(view.writes.at(-1).body.port,"8090");
  assert.equal(view.writes.at(-1).body.public_base_url,"");
  assert.match(view.el("access-lan-address-label").textContent,/待生效/);
});

test("unsaved remote mode switches restore the local login choice without a save",async()=>{
  const view=await launch(async(path)=>path.endsWith("generate")?{token:"temporary-remote-access-token"}:initial);
  for (const mode of ["lan","proxy"]) {
    view.el(`access-mode-${mode}`).checked=true;await view.el(`access-mode-${mode}`).emit("change");await settle();
    assert.equal(view.el("access-login-enabled").checked,true);
    assert.equal(view.el("access-login-enabled").disabled,true);
    view.el("access-mode-local").checked=true;await view.el("access-mode-local").emit("change");
    assert.equal(view.el("access-login-enabled").checked,false);
    assert.equal(view.el("access-login-enabled").disabled,false);
    assert.equal(view.el("access-token-fields").hidden,true);
    assert.equal(view.el("access-settings-save").disabled,true);
    assert.equal(view.el("access-draft-hint").hidden,true);
    await view.el("access-settings-form").emit("submit");
  }
  assert.deepEqual(view.writes.map(write=>write.path),["/v1/access/settings/generate"]);
  view.el("access-login-enabled").checked=true;await view.el("access-login-enabled").emit("change");
  view.el("access-mode-lan").checked=true;await view.el("access-mode-lan").emit("change");
  view.el("access-mode-local").checked=true;await view.el("access-mode-local").emit("change");
  assert.equal(view.el("access-login-enabled").checked,true,"explicit local login choice survives switching");
});

test("saved login remains enabled after switching away and back to local",async()=>{
  const view=await launch(async()=>active);
  view.el("access-mode-proxy").checked=true;await view.el("access-mode-proxy").emit("change");
  view.el("access-mode-local").checked=true;await view.el("access-mode-local").emit("change");
  assert.equal(view.el("access-login-enabled").checked,true);
  assert.equal(view.el("access-settings-save").disabled,true);
  assert.equal(view.writes.length,0);
});

test("weak candidates show one inline reason and cannot reach save until corrected",async()=>{
  const view=await launch(async(path,body)=>path.endsWith("generate")?{token:"generated-strong-candidate-token"}:body?{...active,version:2}:initial);
  view.el("access-login-enabled").checked=true;await view.el("access-login-enabled").emit("change");await settle();
  for (const [candidate,reason] of [["Password2026!",/常见密码/],["abcdabcdabcd",/重复/],["abcdefghijkl",/连续/],["short-value",/12/]]) {
    view.el("access-new-token").value=candidate;await view.el("access-new-token").emit("input");
    assert.match(view.el("access-token-hint").textContent,reason);
    assert.equal(view.el("access-new-token").attributes["aria-invalid"],"true");
    assert.equal(view.el("access-settings-save").disabled,true);
    await view.el("access-settings-form").emit("submit");
    assert.equal(view.el("access-confirm-dialog").open,false);
  }
  assert.equal(view.writes.filter(write=>write.path==="/v1/access/settings").length,0);
  view.el("access-new-token").value="orchidtrails";await view.el("access-new-token").emit("change");
  assert.match(view.el("access-token-hint").textContent,/一般/);
  assert.equal(view.el("access-new-token").attributes["aria-invalid"],"false");
  assert.equal(view.el("access-settings-save").disabled,false);
  await view.el("access-settings-form").emit("submit");
  assert.equal(view.writes.at(-1).body.token,"orchidtrails");
});

test("active LAN distinguishes ready, unsaved port and pending local shutdown",async()=>{
  const view=await launch(async()=>({...active,access_mode:"lan",active_mode:"lan",port:"8088",lan_hosts:["192.168.1.10"],remote_active:true}));
  assert.equal(view.el("access-lan-address-label").textContent,"访问地址");
  view.el("access-port").value="8090";await view.el("access-port").emit("input");
  assert.match(view.el("access-lan-address-label").textContent,/待生效/);
  view.el("access-mode-local").checked=true;await view.el("access-mode-local").emit("change");
  assert.equal(view.el("access-connection-fields").hidden,true);
  assert.equal(view.el("access-port").disabled,true);
  assert.equal(view.el("access-port").required,false);
  assert.equal(view.el("access-login-enabled").disabled,true);
  assert.match(view.el("access-login-hint").textContent,/重启后/);
});

test("legacy proxy settings select HTTPS mode and temporary toggles preserve its address",async()=>{
  const view=await launch(async()=>({...active,remote_enabled:true,remote_active:true,public_base_url:"https://assistant.example.com"}));
  assert.equal(view.el("access-mode-proxy").checked,true);
  assert.equal(view.el("access-proxy-fields").hidden,false);
  view.el("access-mode-local").checked=true;await view.el("access-mode-local").emit("change");
  assert.equal(view.el("access-public-url").disabled,true);
  view.el("access-mode-proxy").checked=true;await view.el("access-mode-proxy").emit("change");
  assert.equal(view.el("access-public-url").value,"https://assistant.example.com");
  assert.equal(view.el("access-settings-save").disabled,true);
});

test("cancelling a token edit removes its candidate and returns to the configured-token summary",async()=>{
  const view=await launch(async(path)=>path.endsWith("generate")?{token:"private-candidate-token"}:active);
  await view.el("access-token-change").emit("click");await settle();
  await view.el("access-token-edit-cancel").emit("click");
  assert.equal(view.el("access-token-fields").hidden,true);assert.equal(view.el("access-token-summary").hidden,false);
  assert.equal(view.el("access-new-token").value,"");assert.equal(view.el("access-settings-save").disabled,true);
});

test("closing while generation is pending prevents a late token from repopulating the form",async()=>{
  let release;
  const view=await launch(async(path)=>path.endsWith("generate")?new Promise(resolve=>release=resolve):initial);
  const pending=view.el("access-token-generate").emit("click");view.ui.clear();release({token:"late-private-credential"});await pending;
  assert.equal(view.el("access-new-token").value,"");
});

test("an in-flight confirmation cannot submit twice and pagehide clears both credential inputs",async()=>{
  let release;
  const view=await launch(async(path,body)=>body?new Promise(resolve=>release=resolve):active);
  view.el("access-login-enabled").checked=false;await view.el("access-login-enabled").emit("change");
  await view.el("access-settings-form").emit("submit");view.el("access-current-token").value="current-proof-token";
  const first=view.el("access-confirm-form").emit("submit");await settle();
  await clickBackdrop(view);assert.equal(view.el("access-confirm-dialog").open,true);
  await view.el("access-confirm-form").emit("submit");assert.equal(view.writes.length,1);
  view.events.pagehide();assert.equal(view.el("access-confirm-dialog").open,false);
  assert.equal(view.el("access-current-token").value,"");assert.equal(view.el("access-new-token").value,"");
  release({...initial,version:2});await first;
  assert.equal(view.el("access-settings-feedback").textContent,"");
});

test("local accounts edit a generated or custom password without accessing deployment settings", async()=>{
  const calls=[], candidate="Blue Garden 2049!";
  const view=await launch(async(path,body)=>{
    calls.push(path);
    if (path==="/v1/access/password/generate") return {token:candidate,password_policy:passwordPolicy};
    if (body.current_password==="incorrect") throw Object.assign(new Error(),{code:"incorrect_password"});
    return {changed:true};
  },"alice");
  const {el}=view;
  assert.deepEqual(calls,[]);
  assert.equal(el("login-account-name").textContent,"alice");
  for (const id of ["access-username","access-confirm-username"]) assert.equal(el(id).value,"alice");
  for (const id of ["access-settings-form","access-confirm-form"]) assert.equal(el(id).action,"/v1/access/password");
  for (const id of ["access-modes","access-login-control","access-connection-fields","access-settings-footer","access-token-fields"]) assert.equal(el(id).hidden,true);
  assert.equal(el("access-token-summary").hidden,false);
  await el("access-token-change").emit("click");await settle();
  assert.equal(el("access-new-token").value,candidate);
  assert.equal(el("access-password-impact").hidden,false);
  assert.equal(el("access-settings-footer").hidden,false);
  el("access-new-token").value="Password2026!";await el("access-new-token").emit("input");
  assert.match(el("access-token-hint").textContent,/常见密码/);
  await el("access-settings-form").emit("submit");
  assert.equal(el("access-confirm-dialog").open,false);
  el("access-new-token").value="New Night Garden!";await el("access-new-token").emit("input");
  await el("access-settings-form").emit("submit");
  assert.deepEqual(calls,["/v1/access/password/generate"]);
  assert.match(el("access-confirm-message").textContent,/空间将重启/);
  el("access-current-token").value="incorrect";await el("access-confirm-form").emit("submit");
  assert.equal(el("access-current-token").value,"");
  assert.equal(el("access-confirm-dialog").open,true);
  assert.match(el("access-confirm-feedback").textContent,/当前密码不正确/);
  el("access-current-token").value="initial";await el("access-confirm-form").emit("submit");
  assert.deepEqual(calls,["/v1/access/password/generate","/v1/access/password","/v1/access/password"]);
  assert.deepEqual(view.writes.at(-1).body,{user_id:"owner",current_password:"initial",new_password:"New Night Garden!"});
  assert.deepEqual(view.navigation,["/access"]);
  for (const id of ["access-current-token","access-new-token"]) assert.equal(el(id).value,"");
});

test("local accounts can enter a password when generation fails without showing an unverified strength", async()=>{
  const {el,writes}=await launch(async()=>{throw new Error("offline");},"alice");
  await el("access-token-change").emit("click");await settle();
  assert.match(el("access-settings-feedback").textContent,/手动填写/);
  assert.equal(el("access-settings-save").disabled,true);
  el("access-new-token").value="New Night Garden!";await el("access-new-token").emit("input");
  assert.equal(el("access-token-hint").dataset.strength,"");
  assert.equal(el("access-settings-save").disabled,false);
  await el("access-settings-form").emit("submit");
  assert.equal(el("access-confirm-dialog").open,true);
  assert.equal(writes.length,1);
});

test("local password errors distinguish editable drafts from changes that require signing in again", async()=>{
  for (const [code,message] of [["password_unchanged",/不能与当前密码相同/],["credential_changed_settlement_pending",/密码已修改/],["request_timeout",/无法确认修改结果/]]) {
    const candidate="Blue Garden 2049!";
    const {el,writes}=await launch(async path=>{
      if (path.endsWith("/generate")) return {token:candidate,password_policy:passwordPolicy};
      throw Object.assign(new Error(),{code});
    },"alice");
    await el("access-token-change").emit("click");await settle();
    await el("access-settings-form").emit("submit");
    el("access-current-token").value="initial";await el("access-confirm-form").emit("submit");
    assert.equal(el("access-confirm-dialog").open,false);
    assert.equal(el("access-current-token").value,"");
    assert.match(el("access-settings-feedback").textContent,message);
    const editable=code==="password_unchanged";
    assert.equal(el("access-new-token").value,editable?candidate:"");
    assert.equal(el("access-settings-login").hidden,editable);
    assert.equal(el("access-settings-save").disabled,!editable);
    assert.equal(writes.length,2);
  }
});
