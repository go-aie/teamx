import {test} from 'node:test';
import assert from 'node:assert/strict';
import {launch,settle,openMemberInbox} from './web_app_harness.mjs';
import {fixture as baseFixture} from './web_member_platform_fixture.mjs';
function fixture(){
 const api=baseFixture(),original=api.request.bind(api);
 api.messages=[{seq:1,author:{kind:'human',id:'tester'},text:'连接飞书',created_at:'2026-11-11T01:00:00Z'}];
 api.op={operation_id:'a'.repeat(32),room_id:'R',room_instance:'instance-R',agent_id:'a',membership_id:'member-a',source_seq:1,source_author:{kind:'human',id:'tester'},created_at:'2026-11-11T01:00:00.000000001Z',provider:'lark',name:'工作飞书',version:1,result_version:0,status:'waiting',stage:'application',target_available:true,application:{status:'pending'},authorization:{status:'pending'},connection:{status:'pending'},interaction:{id:'a'.repeat(32),kind:'lark_authorization',authorization_url:'https://open.feishu.cn/page/cli?temporary',qrcode_url:'/v1/platforms/lark/qrcode?opaque'}};
 api.request=async(path,body,...rest)=>{
  if(path==='/v1/read')return {messages:api.messages.filter(m=>m.seq>(body.after||0)),snapshot_seq:api.messages.length,cleared_through:0,has_more:false};
  if(path.startsWith('/v1/platforms/interactions/') || path==='/v1/platforms/gitlab/connect'){
   api.calls.push({path,body:structuredClone(body)});
   if(api.interactionHook){const result=api.interactionHook(path,body);if(result!==undefined)return result;}
   if(path.endsWith('/list'))return {interactions:body.room_instance==='instance-R' ? [structuredClone(api.op)] : []};
   if(path.endsWith('/cancel')){api.op.status='cancelled';api.op.version++;api.op.result_version=1;api.op.interaction={id:api.op.operation_id,kind:'lark_authorization'};return structuredClone(api.op);}
  }
  return original(path,body,...rest);
 };
 // The base fixture's operator is tester.
 return api;
}
const card=ui=>ui.el('messages').children.find(el=>el.id?.startsWith('platform-interaction-'))?.querySelector('.message-interactions').children[0];

for(const provider of ['lark','gitlab'])test(`${provider} connection guidance shares the card reply through completion and reload`,async()=>{
 const api=fixture();
 api.op.message='请在下方卡片完成 **账号授权**，我会在完成后继续配置。';
 if(provider==='gitlab'){api.op.provider=provider;api.op.origin='https://gitlab.example';api.op.interaction={id:api.op.operation_id,kind:'gitlab_authorization'};}
 const ui=await launch(api);await settle();
 const row=ui.document.getElementById(`platform-interaction-${api.op.operation_id}`),first=card(ui);
 assert.equal(row.querySelector('.message-text').textContent,api.op.message);
 assert.equal(row.querySelector('.message-interactions').children[0]===first,true);
 assert.equal(row.querySelector('.message-text').markdownOptions.memberNames.includes('a'),true);
 assert.equal(ui.el('messages').children.filter(el=>el.id?.startsWith('message-')).length,1);
 api.op.status='completed';api.op.connection.status='connected';api.op.authorization.status='applied';api.op.result_version=1;api.op.version++;
 await ui.refresh();await settle();
 assert.equal(card(ui),first);assert.equal(row.querySelector('.message-text').textContent,api.op.message);
 assert.equal(first.children.at(-1).hidden,false);
 const restored=await launch(api,ui.saved);await settle();
 assert.equal(restored.document.getElementById(row.id).querySelector('.message-text').textContent,api.op.message);
 assert.equal(card(restored).children.at(-1).hidden,false);
 assert.equal(api.calls.some(c=>c.path==='/v1/send'),false);
});
const content=card=>card.children.filter(el=>el.className!=='gitlab-connect-form');
const link=card=>content(card)[5].children.find(el=>el.className?.includes('platform-connect-authorize'));
const cancel=card=>content(card)[5].children.find(el=>el.textContent==='取消连接');
const writes=api=>api.calls.filter(c=>c.path==='/v1/platforms/interactions/cancel');

for(const kind of ['lark_authorization','gitlab_authorization']) {
 test(`${kind} cards update without refresh or selecting their member`,async t=>{
  for(const view of ['mobile conversation','other member selected']) {
   await t.test(view,async()=>{
    const api=fixture();api.op.interaction.kind=kind;api.op.provider=kind==='gitlab_authorization' ? 'gitlab' : 'lark';
    if(kind==='gitlab_authorization') {api.op.origin='https://gitlab.example';api.op.stage='authorization';api.op.application.status='reused';}
    const mobile=view==='mobile conversation';
    if(mobile) {
     api.members.splice(1);
     const original=api.request.bind(api);
     api.request=async(...args)=>{const data=await original(...args);if(args[0]==='/v1/rooms'){data.rooms[0].is_direct=true;data.default_assistant={room_id:'R',room_instance:'instance-R'};}return data;};
    }
    api.interactionHook=path=>path.endsWith('/list') ? {interactions:[]} : undefined;
    const ui=await launch(api,new Map(),{beforeStart:({window})=>{window.innerWidth=mobile ? 390 : 1440;}});
    if(mobile)assert.equal(ui.selectedAgent(),undefined);
    else {await openMemberInbox(ui,'member-b');assert.equal(ui.selectedAgent().agent_id,'b');}
    assert.equal(card(ui),undefined);
    const reads=()=>api.calls.filter(c=>c.path==='/v1/platforms/interactions/list').length;
    const before=reads();api.interactionHook=null;
    const event={topic:'interactions',room_id:'R',room_instance:'instance-R',room_service_epoch:'runtime',agent_id:'a',membership_id:'member-a'};
    ui.sources.at(-1).emit('invalidate',{...event,room_id:'other-room'});
    ui.sources.at(-1).emit('invalidate',{...event,room_service_epoch:'old-runtime'});
    await ui.clock.advance(1000);assert.equal(reads(),before);
    ui.sources.at(-1).emit('invalidate',event);
    await ui.clock.advance(1000);
    assert.equal(reads(),before+1);assert.equal(card(ui).dataset.interactionId,api.op.operation_id);
    const first=card(ui);
    api.op.status='completed';api.op.connection.status='connected';api.op.authorization.status='applied';api.op.result_version=1;api.op.version++;
    ui.sources.at(-1).emit('invalidate',event);
    await ui.clock.advance(1000);
    assert.equal(card(ui),first);assert.equal(first.dataset.status,'completed');assert.equal(link(first).hidden,true);
    assert.equal(writes(api).length,0);assert.equal(ui.sources.length,1);
   });
  }
 });
}

test('a page-only connection result does not promise automatic continuation',async()=>{
 const api=fixture();api.op.status='cancelled';api.op.result_version=1;api.op.continuation={mode:'inbox',state:'page_only'};
 const ui=await launch(api);await settle();
 assert.match(content(card(ui))[6].textContent,/仅在页面提示.*不会自动接续/);
 assert.doesNotMatch(content(card(ui))[6].textContent,/等待 Agent/);
 assert.equal(writes(api).length,0);
});

test('sidebar settings list and add shared platforms without a Room',async()=>{
 const api=baseFixture();api.hook=path=>path==='/v1/rooms' ? {service_epoch:api.epoch,operator:'tester',rooms:[],teams:[]} : undefined;
 const ui=await launch(api);await settle();
 assert.equal(ui.el('open-settings').disabled,false);
 const start=api.calls.length;
 await ui.el('open-settings').emit('click');await ui.el('settings-tab-platforms').emit('click');
 assert.equal(ui.el('settings-dialog').open,true);assert.equal(ui.el('platforms-list').children.length,api.platforms.length);
 const list=api.calls.slice(start).find(c=>c.path.startsWith('/v1/platforms?'));
 const query=new URL(list.path,'http://fixture').searchParams;
 assert.deepEqual([...query.keys()].sort(),['caller_id','service_epoch']);assert.equal(query.get('service_epoch'),api.epoch);
 await ui.el('connection-new').emit('click');assert.equal(ui.el('connection-form').hidden,false);assert.equal(ui.el('onboarding-only').checked,true);assert.equal(ui.el('onboarding-options').hidden,true);
 await ui.el('close-settings').emit('click');await settle();
 assert.equal(api.calls.slice(start).some(c=>c.body?.room_id || c.body?.room_instance || c.path.includes('/interactions/')),false);
});

test('subscribed completion distinguishes pending delivery, scheduler blocks, consumption and handled results',async()=>{
 const api=fixture(),ui=await launch(api);await settle();
 api.op.continuation={mode:'inbox',state:'waiting_result'};
 await ui.refresh();await settle();assert.match(content(card(ui))[6].textContent,/已订阅.*Inbox/);
 api.op.status='completed';api.op.connection.status='connected';api.op.result_version=1;
 for(const [reason,text] of [['inbox_capacity','容量不足'],['member_paused','Agent 已暂停'],['inbox_admission_blocked','来源核验受阻'],['session_rotating','切换会话'],['member_failed','上次回合失败']]) {
  api.op.continuation={mode:'inbox',state:'delivered',blocked_reason:reason};
  await ui.refresh();await settle();assert.match(card(ui).children[1].textContent,/已连接/);assert.match(content(card(ui))[6].textContent,new RegExp(`等待 Agent 接续.*${text}.*发消息`));
 }
 api.op.continuation={mode:'inbox',state:'delivered',blocked_reason:'session_recovering'};
 await ui.refresh();await settle();assert.match(content(card(ui))[6].textContent,/助理正在恢复.*恢复后将自动接续/);assert.doesNotMatch(content(card(ui))[6].textContent,/发消息/);
 api.op.continuation={mode:'inbox',state:'consumed'};await ui.refresh();await settle();assert.match(content(card(ui))[6].textContent,/已读取.*等待接续/);
 api.op.continuation={mode:'inbox',state:'handled',handled_version:1};await ui.refresh();await settle();assert.match(content(card(ui))[6].textContent,/已核对.*需求以对话/);
 api.op.continuation.mode='none';await ui.refresh();await settle();assert.match(content(card(ui))[6].textContent,/已核对.*需求以对话/);
 assert.equal(writes(api).length,0);
});

test('connection is available immediately, progress and new messages retain component and focus, reload restores the same reference',async()=>{
 const api=fixture(),saved=new Map(),ui=await launch(api,saved);await settle();
 const first=card(ui),authorize=link(first);assert.equal(first.dataset.interactionId,api.op.operation_id);assert.equal(authorize.hidden,false);assert.equal(content(first)[4].hidden,false);
 authorize.focus();api.messages.push({seq:2,author:{kind:'agent',id:'a'},text:'请完成授权',created_at:'2026-11-11T01:01:00Z'});api.op.stage='authorization';api.op.version++;api.op.application.status='applied';api.op.interaction.authorization_url='https://accounts.feishu.cn/oauth?second';
 await ui.refresh();await settle();assert.equal(card(ui),first);assert.equal(link(card(ui)),authorize);assert.equal(ui.document.activeElement,authorize);assert.match(authorize.href,/second/);assert.match(content(first)[4].src,/stage=authorization$/);assert.match(first.children[2].textContent,/应用已完成.*连接待完成/);
 const reloaded=await launch(api,saved);await settle();assert.equal(card(reloaded).dataset.interactionId,api.op.operation_id);assert.match(link(card(reloaded)).href,/second/);
 api.op.status='completed';api.op.connection.status='connected';api.op.authorization.status='applied';api.op.result_version=1;api.op.version++;api.op.account_id='ou_verified';
 await reloaded.refresh();await settle();assert.equal(link(card(reloaded)).hidden,true);assert.equal(content(card(reloaded))[4].hidden,true);assert.match(card(reloaded).children[1].textContent,/已连接/);assert.match(card(reloaded).children[3].textContent,/ou_verified/);assert.equal(writes(api).length,0);
 assert.equal([...saved.values()].some(v=>v.includes('temporary')||v.includes('second')),false);
});

test('global settings exclude conversation operations and closing settings or the page does not cancel them',async()=>{
 const api=fixture(),ui=await launch(api);await settle();
 const original=card(ui),reads=api.calls.filter(c=>c.path.endsWith('/interactions/list')).length;
 await ui.el('open-settings').emit('click');await ui.el('settings-tab-platforms').emit('click');
 assert.equal(ui.el('conversation-connections-section'),undefined);assert.equal(ui.el('conversation-connections'),undefined);
 assert.equal(ui.el('platforms-list-view').hidden,false);assert.equal(api.calls.filter(c=>c.path.endsWith('/interactions/list')).length,reads);assert.equal(card(ui),original);
 await ui.el('close-settings').emit('click');await ui.window.emit('pagehide');assert.equal(writes(api).length,0);assert.equal(api.op.status,'waiting');
 await cancel(card(ui)).emit('click');await settle();assert.equal(writes(api).length,1);assert.equal(writes(api)[0].body.room_instance,'instance-R');assert.equal(writes(api)[0].body.version,1);assert.equal(cancel(card(ui)).hidden,true);
});

test('duplicate clicks share one request; an unknown cancel is read back without mutation replay',async()=>{
 const api=fixture(),ui=await launch(api);await settle();let reject;
 api.interactionHook=path=>path.endsWith('/cancel') ? new Promise((_,r)=>reject=r) : undefined;
 const first=cancel(card(ui)),pending=first.emit('click');await settle();await first.emit('click');assert.equal(writes(api).length,1);
 api.op.status='cancelled';api.op.version++;api.op.result_version=1;reject(Error('lost receipt'));await pending;await settle();assert.equal(cancel(card(ui)).hidden,true);assert.equal(writes(api).length,1);assert.match(card(ui).children[1].textContent,/已取消/);assert.equal(content(card(ui))[7].textContent,'');
});

test('failed status observations disable old authorization material and retry read-only',async()=>{
 const api=fixture(),ui=await launch(api);await settle();api.interactionHook=path=>{if(path.endsWith('/list'))throw Error('offline');};
 await ui.refresh();await settle();assert.equal(link(card(ui)).hidden,true);assert.equal(content(card(ui))[4].hidden,true);assert.equal(ui.el('platform-interaction-error').hidden,true);
 const hint=ui.el('platform-interaction-error');
 await ui.clock.advance(59999);assert.equal(hint.hidden,true);
 await ui.clock.advance(1);assert.match(hint.textContent,/操作进度暂未同步/);assert.ok(hint.classList.contains('notice-retrying'));
 api.interactionHook=null;await ui.refresh();await settle();assert.equal(link(card(ui)).hidden,false);assert.equal(writes(api).length,0);
 assert.equal(hint.hidden,true);assert.equal(hint.classList.contains('notice-retrying'),false);
 api.op.interaction.authorization_url='javascript:alert(1)';api.op.interaction.qrcode_url='https://foreign.invalid/pixel';await ui.refresh();await settle();assert.equal(link(card(ui)).hidden,true);assert.equal(content(card(ui))[4].hidden,true);
});

test('a late cancel or list response cannot mount the old Room interaction in a new Room',async()=>{
 const api=fixture(),original=api.request.bind(api),other={room_id:'B',room_instance:'instance-B',name:'Other',status:'ready',service:{room_id:'B',room_instance:'instance-B',service_epoch:'runtime-B'}};
 api.request=async(path,body,...args)=>{
  if(path==='/v1/rooms'){const catalog=await original(path,body,...args);return {...catalog,rooms:[...catalog.rooms,other].map(r=>({...r,runtime_status:"ready"}))};}
  if(path==='/v1/read' && body.room_instance==='instance-B')return {messages:[],snapshot_seq:0,has_more:false,cleared_through:0};
  return original(path,body,...args);
 };
 const ui=await launch(api);await settle();let resolve;
 api.interactionHook=path=>path.endsWith('/cancel') ? new Promise(r=>resolve=r) : undefined;
 const pending=cancel(card(ui)).emit('click');await settle();await ui.select('Other');await ui.refresh();await settle();
 resolve({...structuredClone(api.op),status:'cancelled',version:2,result_version:1});await pending;await settle();
 assert.equal(ui.el('messages').children.length,0);assert.equal(writes(api).length,1);assert.equal(writes(api)[0].body.room_instance,'instance-R');
 await ui.el('open-settings').emit('click');await ui.el('settings-tab-platforms').emit('click');assert.equal(ui.el('platforms-list-view').hidden,false);assert.equal(ui.el('platforms-list').children.length,api.platforms.length);await ui.el('close-settings').emit('click');
 await ui.select('Review');await ui.refresh();await settle();assert.equal(card(ui).dataset.interactionId,api.op.operation_id);
 const pendingReads=[];api.interactionHook=(path,body)=>path.endsWith('/list') ? new Promise(resolve=>pendingReads.push({resolve,body})) : undefined;
 await ui.refresh();await settle();await ui.select('Other');await ui.refresh();await settle();
 pendingReads.find(r=>r.body.room_instance==='instance-R').resolve({interactions:[structuredClone(api.op)]});await settle();
 assert.equal(ui.el('messages').children.length,0);
 pendingReads.find(r=>r.body.room_instance==='instance-B').resolve({interactions:[]});await settle();
});

test('GitLab fixed authorization bridges the original browser, retains nodes and hides the button on completion',async()=>{
 const api=fixture();api.op.interaction={id:api.op.operation_id,kind:'gitlab_authorization'};api.op.provider='gitlab';api.op.origin='https://gitlab.example';api.op.account_username='tester';api.op.stage='authorization';api.op.application.status='reused';api.op.continuation={mode:'inbox',state:'waiting_result'};
 const ui=await launch(api);await settle();const first=card(ui),authorize=link(first);assert.equal(authorize.hidden,false);assert.match(first.children[0].textContent,/GitLab/);assert.match(content(first)[6].textContent,/gitlab.example.*tester.*助理/);assert.equal(content(first)[4].hidden,true);
 const navigated=[];ui.window.open=()=>({opener:{},location:{replace:url=>navigated.push(url)},close(){}});
 let resolve;api.interactionHook=path=>path.endsWith('/gitlab/connect') ? new Promise(r=>resolve=r) : undefined;
 await authorize.emit('click');await settle();await authorize.emit('click');await settle();
 const writes=api.calls.filter(c=>c.path.endsWith('/gitlab/connect'));assert.equal(writes.length,1);assert.equal(writes[0].body.version,1);assert.equal(writes[0].body.caller.kind,'human');
 resolve({authorization_url:'https://gitlab.example/oauth/authorize?state=temporary'});await settle();assert.equal(navigated.length,1);assert.equal(card(ui),first);
 api.op.status='completed';api.op.result_version=1;api.op.version++;api.op.connection.status='connected';api.op.account_id='13';api.op.continuation={mode:'inbox',state:'delivered',blocked_reason:'member_paused'};
 await ui.refresh();await settle();assert.equal(link(card(ui)).hidden,true);assert.match(content(first)[6].textContent,/已连接|连接已保存/);assert.match(content(first)[6].textContent,/暂停/);
});

test('GitLab authorization rejects other origins and never falls back to a Feishu selection form',async()=>{
 const api=fixture();api.op.interaction={id:api.op.operation_id,kind:'gitlab_authorization'};api.op.provider='gitlab';api.op.origin='https://gitlab.example';api.op.stage='authorization';
 const ui=await launch(api);await settle();const navigated=[];let closed=0;ui.window.open=()=>({location:{replace:url=>navigated.push(url)},close(){closed++;}});
 api.interactionHook=path=>path.endsWith('/gitlab/connect') ? {authorization_url:'https://attacker.invalid/oauth/authorize'} : undefined;
 await link(card(ui)).emit('click');await settle();assert.equal(navigated.length,0);assert.equal(closed,1);assert.match(content(card(ui))[7].textContent,/授权入口暂不可用/);
 await ui.el('open-settings').emit('click');await ui.el('settings-tab-platforms').emit('click');await ui.el('close-settings').emit('click');assert.equal(api.op.status,'waiting');
});

test('GitLab identity failures distinguish a browser binding from stale page identity',async()=>{
 const api=fixture();api.op.interaction={id:api.op.operation_id,kind:'gitlab_authorization'};api.op.provider='gitlab';api.op.origin='https://gitlab.example';api.op.stage='authorization';
 const ui=await launch(api);await settle();
 for(const [field,text] of [['service_epoch',/页面或请求身份.*刷新/],['browser_session',/最初发起授权的浏览器/]]){
  api.interactionHook=path=>{if(path.endsWith('/gitlab/connect'))throw Object.assign(new Error('identity failed'),{code:'identity',field});};
  await link(card(ui)).emit('click');await settle();assert.match(content(card(ui))[7].textContent,text);
 }
});

const inlineForm=ui=>card(ui).children.find(el=>el.className==='gitlab-connect-form');
const inlineField=(ui,name)=>ui.el(`gitlab-${'a'.repeat(32)}-${name}`);
function gitlabSetupFixture(initial='https://gitlab.example',managed=false) {
 const api=fixture();Object.assign(api.op,{provider:'gitlab',origin:initial,name:'GitLab',setup:{managed_application:managed,origin:initial,applications_url:initial ? initial+'/-/user_settings/applications' : '',redirect_uri:'http://localhost:8088/v1/platforms/gitlab/callback',scopes:['api'],applications:[]},interaction:{id:api.op.operation_id,kind:'gitlab_authorization'}});
 const original=api.request.bind(api);
 api.request=async(path,body,...rest)=>{
  if(['/v1/platforms/gitlab/prepare','/v1/platforms/gitlab/initialize'].includes(path)) {
   api.calls.push({path,body:structuredClone(body)});
   if(api.applicationHook){const result=api.applicationHook(path,body);if(result!==undefined)return result;}
   if(path.endsWith('/prepare'))return {status:managed ? 'ready' : 'configuration_required',application_id:managed ? 'service-app' : '',managed_application:managed,redirect_uri:api.op.setup.redirect_uri,scopes:body.scopes,applications_url:api.op.setup.applications_url};
   return {status:'owner_verification_required',client_import_id:'b'.repeat(32),client_id:body.client.client_id,scopes:body.scopes};
  }
  return original(path,body,...rest);
 };
 return api;
}

test('GitLab application setup stays in the conversation and shares the platform application controls',async()=>{
 const api=gitlabSetupFixture(),ui=await launch(api);await settle();const original=card(ui);
 assert.equal(ui.el('settings-dialog').open,false);assert.equal(link(original).hidden,true);assert.equal(content(original)[5].children.find(el=>el.textContent==='完整设置').hidden,true);
 assert.equal(content(original)[1].hidden,true);assert.equal(content(original)[2].hidden,true);assert.equal(inlineField(ui,'origin').parentElement.hidden,true);
 assert.equal(inlineField(ui,'redirect-uri').value,api.op.setup.redirect_uri);assert.equal(inlineField(ui,'applications-link').href,api.op.setup.applications_url);assert.equal(inlineField(ui,'scope-write-repository').checked,false);
 inlineField(ui,'client-id').value='private-id';inlineField(ui,'client-secret').value='private-secret';
 // Opening platform settings neither moves nor discards the inline editor.
 await ui.el('open-settings').emit('click');await ui.el('settings-tab-platforms').emit('click');await ui.el('close-settings').emit('click');await settle();
 assert.equal(card(ui),original);assert.equal(inlineField(ui,'client-secret').value,'private-secret');
 const navigated=[];ui.window.open=()=>({location:{replace:url=>navigated.push(url)},close(){}});
 api.interactionHook=path=>path.endsWith('/gitlab/connect') ? {authorization_url:'https://gitlab.example/oauth/authorize?state=fixture'} : undefined;
 await inlineField(ui,'import').emit('click');await settle();
 const bind=api.calls.filter(c=>c.path.endsWith('/gitlab/connect'));assert.equal(bind.length,1);assert.equal(bind[0].body.operation_id,api.op.operation_id);assert.equal(bind[0].body.version,1);assert.equal(bind[0].body.client_import_id,'b'.repeat(32));assert.equal(navigated.length,1);
 assert.equal(inlineField(ui,'client-secret').value,'');assert.equal(card(ui),original);assert.equal(ui.el('settings-dialog').open,false);
 assert.equal(api.calls.some(c=>c.path.endsWith('/gitlab/login') || c.path.endsWith('/gitlab/cancel') || c.path.endsWith('/onboarding/prepare')),false);
});

for(const initial of ['', 'https://gitlab.com'])test(`inline GitLab setup confirms a user instance from ${initial || 'an empty address'} and preserves drafts across observations`,async()=>{
 const api=gitlabSetupFixture(initial);let resolve;
 api.interactionHook=(path,body)=>path.endsWith('/configure') ? new Promise(r=>resolve=()=>{api.op.origin=body.origin;api.op.setup.origin=body.origin;api.op.setup.applications_url=body.origin+'/-/user_settings/applications';api.op.version++;r(structuredClone(api.op));}) : undefined;
 const ui=await launch(api);await settle();const original=card(ui),panel=inlineForm(ui),input=inlineField(ui,'origin'),save=inlineField(ui,'confirm-instance');
 assert.equal(panel.hidden,false);assert.equal(input.value,initial);if(initial){assert.equal(input.parentElement.hidden,true);await inlineField(ui,'edit-instance').emit('click');assert.equal(input.parentElement.hidden,false);}
 input.value='https://company.example';await input.emit('input');await ui.refresh();await settle();assert.equal(input.value,'https://company.example');assert.equal(save.hidden,false);assert.equal(inlineField(ui,'setup-heading').parentElement.hidden,true);
 const pending=save.emit('click');await settle();await save.emit('click');await settle();assert.equal(api.calls.filter(c=>c.path.endsWith('/configure')).length,1);assert.equal(input.disabled,true);
 const call=api.calls.find(c=>c.path.endsWith('/configure'));assert.equal(call.body.origin,'https://company.example');assert.equal(call.body.version,1);assert.equal(call.body.caller.kind,'human');
 resolve();await pending;await settle();assert.equal(card(ui),original);assert.equal(input.disabled,false);assert.equal(save.hidden,true);assert.equal(inlineField(ui,'applications-link').href,'https://company.example/-/user_settings/applications');
 const restored=await launch(api,ui.saved);await settle();assert.equal(inlineField(restored,'origin').value,'https://company.example');
 api.op.setup=undefined;api.op.stage='authorization';api.op.version++;await ui.refresh();await settle();assert.equal(panel.hidden,true);
});

test('managed GitLab conversation setup uses the fixed application without credentials',async()=>{
 const api=gitlabSetupFixture('https://company.example',true),ui=await launch(api);await settle();const panel=inlineForm(ui);
 assert.equal(inlineField(ui,'origin').readOnly,true);assert.equal(inlineField(ui,'confirm-instance').hidden,true);assert.equal(inlineField(ui,'client-fields').hidden,true);assert.equal(inlineField(ui,'import').disabled,false);
 assert.equal(api.calls.some(c=>c.path.endsWith('/configure')),false);
});

test('GitLab inline secrets clear on page hide and completion',async()=>{
 const api=gitlabSetupFixture(),ui=await launch(api);await settle();const secret=inlineField(ui,'client-secret');
 secret.value='private-secret';await ui.window.emit('pagehide');assert.equal(secret.value,'');await ui.window.emit('pageshow');await settle();
 secret.value='another-secret';api.op.setup=undefined;api.op.stage='authorization';api.op.version++;await ui.refresh();await settle();assert.equal(secret.value,'');
});

test('GitLab inline late application reads cannot overwrite a changed instance or Room',async()=>{
 const api=gitlabSetupFixture();let resolve;api.applicationHook=path=>path.endsWith('/prepare') ? new Promise(r=>resolve=r) : undefined;
 const ui=await launch(api);await settle();api.op.origin='https://other.example';api.op.setup.origin=api.op.origin;api.op.version++;
 const oldResolve=resolve;await ui.refresh();await settle();oldResolve({status:'configuration_required',redirect_uri:'https://old.invalid/callback',scopes:['api']});await settle();
 assert.notEqual(inlineField(ui,'redirect-uri').value,'https://old.invalid/callback');
});

test('existing Feishu authorization shows shared impact and exact app repair in the original message',async()=>{
 const api=fixture();api.op.intent='authorize';api.op.stage='authorization';api.op.affected=[{id:'original',referenced_rooms:[{room_id:'R',room_instance:'instance-R'}]},{id:'shared',referenced_rooms:[]}];
 api.op.permissions={account:{id:{namespace:'lark:open_id:cli_fixture'}},capabilities:[{name:'message.send',state:'blocked',next_action:'configure_application'}]};
 const ui=await launch(api);await settle();
 assert.match(card(ui).children[0].textContent,/补全授权/);assert.equal(link(card(ui)).textContent,'补全授权 ↗');
 assert.match(content(card(ui))[6].textContent,/2 个共享连接、1 个会话/);
 const app=card(ui).children.find(c=>c.textContent==='前往飞书应用权限管理 ↗');assert.equal(app.href,'https://open.feishu.cn/app/cli_fixture/auth');
 await content(card(ui))[5].children[2].emit('click');await settle();await ui.el('close-settings').emit('click');
 assert.equal(writes(api).length,0);assert.equal(ui.document.getElementById('message-1').querySelector('.message-interactions').children.length,0);assert.equal(ui.document.getElementById(`platform-interaction-${api.op.operation_id}`).querySelector('.message-interactions').children[0],card(ui));
});

test('blocked GitLab popup navigates in the same browser and persists only the exact nonsecret reference',async()=>{
 const api=fixture(),saved=new Map();api.op.interaction={id:api.op.operation_id,kind:'gitlab_authorization'};api.op.provider='gitlab';api.op.origin='https://gitlab.example';api.op.stage='authorization';
 const navigated=[],ui=await launch(api,saved);await settle();ui.window.location={assign:url=>navigated.push(url)};
 api.interactionHook=path=>path.endsWith('/gitlab/connect') ? {authorization_url:'https://gitlab.example/oauth/authorize?state=temporary'} : undefined;
 await link(card(ui)).emit('click');await settle();
 assert.deepEqual(navigated,['https://gitlab.example/oauth/authorize?state=temporary']);
 assert.equal(api.calls.filter(c=>c.path.endsWith('/gitlab/connect')).length,1);
 assert.equal([...saved.values()].some(v=>v.includes('temporary') || v.includes('authorization_url')),false);
});

test('Feishu blocked popup uses the official link without issuing another connection or exposing device codes',async()=>{
 const api=fixture(),saved=new Map(),ui=await launch(api,saved);await settle();const navigated=[];ui.window.location={assign:url=>navigated.push(url)};
 await link(card(ui)).emit('click');await settle();
 assert.deepEqual(navigated,[api.op.interaction.authorization_url]);assert.equal(writes(api).length,0);
 const ref=JSON.parse(saved.get('teamx.platform-return'));assert.equal(ref.operation_id,api.op.operation_id);assert.equal(ref.membership_id,api.op.membership_id);
 assert.equal([...saved.values()].some(v=>v.includes('temporary') || v.includes('device_code')),false);
});

test('completion reference selects and reveals only the original authenticated operation, never authorizes again',async()=>{
 const api=fixture(),ref={...Object.fromEntries(['room_id','room_instance','agent_id','membership_id','operation_id','source_seq'].map(k=>[k,api.op[k]])),installation_id:'',operator:'tester'};
 const navigated=[],location={hash:'#platform-connection='+encodeURIComponent(JSON.stringify(ref)),pathname:'/',search:''};
 const history={replaceState:(_s,_t,path)=>{navigated.push(path);location.hash='';}};
 const ui=await launch(api,new Map(),{get window(){return this.testWindow;},testWindow:{innerWidth:390,innerHeight:844,location,history,addEventListener(){},navigator:{onLine:true},getComputedStyle(){return {getPropertyValue:()=>''};}}});await settle();
 assert.equal(card(ui).scrollIntoViewCount,1);assert.equal(location.hash,'');assert.deepEqual(navigated,['/']);assert.equal(writes(api).length,0);
});

test('an authorization return cannot attach an old membership to a replacement or a different installation',async()=>{
 for(const change of [{membership_id:'replacement'},{installation_id:'another-installation'}]){
  const api=fixture(),ref={...Object.fromEntries(['room_id','room_instance','agent_id','membership_id','operation_id','source_seq'].map(k=>[k,api.op[k]])),installation_id:'',operator:'tester',...change};
  const saved=new Map([['teamx.platform-return',JSON.stringify(ref)]]),ui=await launch(api,saved);await settle();
  assert.equal(card(ui).scrollIntoViewCount,undefined);assert.equal(saved.has('teamx.platform-return'),false);assert.equal(writes(api).length,0);
 }
});

test('authorization return restores its Room from another selection and fetches an older original message without replay',async()=>{
 const api=fixture(),original=api.request.bind(api),other={room_id:'B',room_instance:'instance-B',name:'Other',status:'ready',service:{room_id:'B',room_instance:'instance-B',service_epoch:'runtime-B'}};
 let originalReads=0;
 api.request=async(path,body,...args)=>{
  if(path==='/v1/rooms'){const catalog=await original(path,body,...args);return {...catalog,rooms:[...catalog.rooms,other]};}
  if(path==='/v1/read'){
   if(body.room_instance==='instance-B')return {messages:[],snapshot_seq:0,has_more:false,cleared_through:0};
   if(body.snapshot_seq===69){originalReads++;return {messages:[...api.messages,...Array.from({length:68},(_,i)=>({seq:i+2,author:{kind:'agent',id:'a'},text:'history',created_at:'2026-11-11T01:30:00Z'}))],snapshot_seq:69,has_more:false,cleared_through:0};}
   return {messages:[{seq:70,author:{kind:'agent',id:'a'},text:'later message',created_at:'2026-11-11T02:00:00Z'}],snapshot_seq:70,has_more:false,cleared_through:0};
  }
  return original(path,body,...args);
 };
 const ref={...Object.fromEntries(['room_id','room_instance','agent_id','membership_id','operation_id','source_seq'].map(k=>[k,api.op[k]])),installation_id:'',operator:'tester'};
 const saved=new Map([['teamx.platform-return',JSON.stringify(ref)],['teamx.selected-room',JSON.stringify(other)]]),ui=await launch(api,saved);await settle();
 assert.equal(originalReads,1);assert.ok(ui.document.getElementById('message-69'));assert.equal(card(ui).dataset.interactionId,api.op.operation_id);assert.equal(card(ui).scrollIntoViewCount,1);
 assert.equal(JSON.parse(saved.get('teamx.selected-room')).room_instance,'instance-R');assert.equal(writes(api).length,0);
});

test('an image-only authorization gap reports optional resource repair without claiming text or image sends are enabled',async()=>{
 const api=fixture();
 api.op.permissions={account:{id:{namespace:'lark:open_id:cli_fixture'}},capabilities:[{name:'image.upload',state:'blocked',reason_code:'application_scopes_missing',next_action:'configure_application'}]};
 const ui=await launch(api);await settle();
 assert.match(content(card(ui))[6].textContent,/图片上传需管理员开通 im:resource/);
 assert.match(content(card(ui))[6].textContent,/不代表图文发送已开放.*不影响文字能力/);
 assert.equal(writes(api).length,0);
});

test('all connection cards use server metadata for independent Agent rows and reject incomplete or unknown views',async()=>{
 for(const kind of ['lark_authorization','gitlab_authorization']) {
  const api=fixture();api.op.interaction.kind=kind;api.op.provider=kind==='gitlab_authorization' ? 'gitlab' : 'lark';
  api.op.created_at='2026-11-12T01:00:00.000000001Z';
  api.messages=[{seq:2,author:{kind:'agent',id:'a'},text:'较早消息',created_at:'2026-11-11T15:59:59Z'},
   {seq:3,author:{kind:'agent',id:'a'},text:'操作说明',created_at:'2026-11-12T01:00:00.000000002Z'}];
  const ui=await launch(api);await settle();
  const row=ui.document.getElementById(`platform-interaction-${api.op.operation_id}`);
  assert.equal(row.classList.contains('own'),false);
  assert.deepEqual(ui.el('messages').children.map(el=>el.id).filter(Boolean),['message-2',row.id,'message-3']);
  assert.equal(ui.el('messages').children.filter(el=>el.className==='day-divider').length,2);
  const first=card(ui);api.op.version++;api.op.status='completed';api.op.connection.status='connected';api.op.result_version=1;api.op.account_id='verified-account';
  await ui.refresh();await settle();
  assert.equal(card(ui),first);assert.equal(first.classList.contains('is-terminal'),true);
  const result=first.children.at(-1);assert.equal(result.hidden,false);assert.equal(result.open,false);
  assert.match(result.children[0].children[0].textContent,/已连接.*verified-account/);
  result.open=true;await result.emit('toggle');await ui.refresh();await settle();assert.equal(result.open,true);
  api.op.interaction.kind='unknown_authorization';api.op.operation_id='f'.repeat(32);
  await ui.refresh();await settle();assert.match(card(ui).textContent,/不支持此交互/);
  delete api.op.source_author;await ui.refresh();await settle();assert.equal(card(ui),undefined);assert.match(ui.el('platform-interaction-error').textContent,/原操作人/);
 }
});

test('a failed GitLab observation withdraws authorization while retaining the confirmed card and draft context',async()=>{
 const api=fixture();api.op.provider='gitlab';api.op.origin='https://gitlab.example';api.op.interaction.kind='gitlab_authorization';
 const ui=await launch(api);await settle();const original=card(ui);assert.equal(link(original).hidden,false);
 api.interactionHook=path=>{if(path.endsWith('/list'))throw Error('offline');};
 await ui.refresh();await settle();assert.equal(card(ui),original);assert.equal(link(original).hidden,true);assert.equal(ui.el('platform-interaction-error').hidden,true);
 api.interactionHook=null;await ui.refresh();await settle();assert.equal(card(ui),original);assert.equal(link(original).hidden,false);assert.equal(writes(api).length,0);
});

test('post-command observation fences a list started before cancellation',async()=>{
 const api=fixture(),ui=await launch(api);await settle();const old=structuredClone(api.op);let resolveOld,reads=0;
 api.interactionHook=path=>path.endsWith('/list') && ++reads===1 ? new Promise(resolve=>resolveOld=resolve) : undefined;
 await ui.refresh();await settle();assert.ok(resolveOld);
 await cancel(card(ui)).emit('click');await settle();assert.equal(card(ui).dataset.status,'cancelled');
 resolveOld({interactions:[old]});await settle();await ui.clock.advance(1000);await settle();
 assert.ok(reads>=2);assert.equal(card(ui).dataset.status,'cancelled');assert.equal(link(card(ui)).hidden,true);assert.equal(writes(api).length,1);
});

function scionFixture(){
 const api=fixture();
 Object.assign(api.op,{provider:"scion",name:"Scion",stage:"authorization",application:{status:"not_applicable"},interaction:{id:api.op.operation_id,kind:"scion_login"},continuation:{mode:"inbox"}});
 return api;
}
const loginPath="/v1/platforms/interactions/login";
test("Scion connect retains live edits, clears credentials on navigation and reconciles a lost submission",async()=>{
 const api=scionFixture(),ui=await launch(api);await settle();
 const panel=card(ui).children.find(c=>c.className==="scion-card-login"),origin=panel.children[0].children[1],pat=panel.children[2],link=panel.children[1].children[1];
 origin.value="https://user:secret@example.org";await origin.emit("input");assert.equal(link.hidden,true);
 origin.value="https://scion.example";await origin.emit("input");assert.equal(link.href,"https://scion.example/profile?tab=tokens");
 pat.value="draft";await ui.refresh();await settle();
 ui.sources.at(-1).emit("invalidate",{topic:"interactions",room_id:"R",room_instance:"instance-R",room_service_epoch:"runtime"});
 await ui.clock.advance(1000);
 assert.equal(card(ui).children.find(c=>c.className==="scion-card-login"),panel);assert.equal(pat.value,"draft");
 await openMemberInbox(ui,"member-b");assert.equal(ui.selectedAgent().agent_id,"b");assert.equal(pat.value,"");
 const login=card(ui).children.find(c=>c.className==="platform-connect-actions").children.find(b=>b.textContent==="登录并继续");
 let lose;
 api.interactionHook=path=>path===loginPath ? new Promise((_,reject)=>{lose=reject;}) : undefined;
 pat.value="test-pat";await pat.emit("keydown",{key:"Enter"});assert.equal(pat.value,"");assert.equal(login.disabled,true);
 await login.emit("click");
 Object.assign(api.op,{status:"running",version:2,origin:"https://scion.example"});lose(Error("lost"));await settle();
 assert.equal(panel.hidden,true);
 Object.assign(api.op,{status:"waiting",version:3,error_code:"credential_rejected"});await ui.refresh();await settle();
 assert.equal(panel.hidden,false);assert.equal(pat.value,"");assert.equal(panel.children[0].hidden,true);
 assert.ok(card(ui).children.some(c=>c.textContent.includes("登录失败")));
 Object.assign(api.op,{status:"completed",version:5,result_version:1,connection:{status:"connected"},error_code:""});await ui.refresh();await settle();
 assert.equal(card(ui).children.at(-1).hidden,false);
 const calls=api.calls.filter(c=>c.path===loginPath);
 assert.equal(calls.length,1);assert.equal(calls[0].body.pat,"test-pat");assert.equal(calls[0].body.version,1);
 assert.equal(calls[0].body.operation_id,api.op.operation_id);assert.equal(calls[0].body.origin,api.op.origin);
 assert.equal(api.calls.some(c=>/\/(save|verify|submit|scion\/login)$/.test(c.path)),false);
 assert.ok(!JSON.stringify([...ui.saved]).includes("test-pat"));
});
test("Scion connect sends one login and shows unresolved effects without application setup",async()=>{
 const api=scionFixture(),ui=await launch(api);await settle();
 const panel=card(ui).children.find(c=>c.className==="scion-card-login"),pat=panel.children[2];
 api.interactionHook=path=>path===loginPath ? structuredClone(Object.assign(api.op,{status:"running",version:2})) : undefined;
 pat.value="secret";await card(ui).children.find(c=>c.className==="platform-connect-actions").children.find(b=>b.textContent==="登录并继续").emit("click");
 assert.equal(pat.value,"");assert.equal(panel.hidden,true);
 Object.assign(api.op,{status:"unknown",result_version:1,version:3,connection:{status:"applied"}});await ui.refresh();await settle();
 const copy=card(ui).children.map(c=>c.textContent).join("");
 assert.match(copy,/连接已保存，账号核验未确认/);assert.match(copy,/核对账号/);assert.doesNotMatch(copy,/应用配置/);
 assert.equal(api.calls.filter(c=>c.path===loginPath).length,1);
});

test("Scion connect clears a draft on disposal and pagehide without a login",async()=>{
 const api=scionFixture(),ui=await launch(api);await settle();
 const password=()=>card(ui).children.find(c=>c.className==="scion-card-login").children[2];
 const original=password();original.value="draft";
 api.interactionHook=path=>path.endsWith("/list") ? {interactions:[]} : undefined;
 await ui.refresh();await settle();assert.equal(original.value,"");
 api.interactionHook=null;await ui.refresh();await settle();
 const restored=password();restored.value="draft";await ui.window.emit("pagehide");
 assert.equal(restored.value,"");assert.equal(api.calls.some(c=>c.path===loginPath),false);
});
