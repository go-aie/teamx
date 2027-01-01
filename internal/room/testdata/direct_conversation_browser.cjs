const {toggleConversationDetails}=require('./conversation_details.cjs');
const {chromium}=require('playwright'),assert=require('node:assert/strict');
(async()=>{
 const endpoint=process.argv[2],browser=await chromium.launch({headless:true});
 try {
  const context=await browser.newContext({viewport:{width:1440,height:1000}}),page=await context.newPage(),errors=[];
  // This fixture hosts one manager directly. Normalize the default Space URL
  // alias to that manager; all requests still use its real access middleware.
  const managerURL=value=>{const url=new URL(value);url.pathname=url.pathname.replace(/^\/s\/[a-f0-9]{32}/,'');return url.href;};
  await context.route(/\/s\/[a-f0-9]{32}\//,route=>route.continue({url:managerURL(route.request().url())}));
  page.on('pageerror',e=>errors.push(e.message));page.setDefaultTimeout(15000);
  await page.addInitScript(()=>{
   window.directMemberListFrames=0;
   const sample=()=>{const workspace=document.querySelector('#workspace'),rail=document.querySelector('#member-rail'),members=document.querySelector('#members');
    if(workspace?.classList.contains('direct-conversation') && rail && !rail.inert && members?.getClientRects().length && getComputedStyle(members).visibility!=='hidden')window.directMemberListFrames++;
    requestAnimationFrame(sample);
   };requestAnimationFrame(sample);
  });
  await page.goto(endpoint);
  const openMemberDetails=async()=>{
   if(await page.locator('#member-sidebar').getAttribute('aria-hidden')==='true')await toggleConversationDetails(page);
   await page.locator('#agent-controls').waitFor();
  };
  if(process.argv[3]==='restore'){
   const before=await(await fetch(endpoint+'/v1/rooms')).json();assert.equal(before.default_assistant.status,'deleted');
   await page.getByRole('button',{name:'恢复默认助理（新建会话）',exact:true}).waitFor();
   assert.match(await page.locator('#default-assistant-notice').textContent(),/原消息、规则和订阅不会恢复/);
   await page.reload();assert.equal(await page.locator('#room-list [data-direct="true"] .room-choice').count(),0);
   await page.getByRole('button',{name:'恢复默认助理（新建会话）',exact:true}).click();
   await page.locator('#room-list [data-default-assistant="true"] .room-choice[aria-current="true"]').waitFor();
   await openMemberDetails();
   const after=await(await fetch(endpoint+'/v1/rooms')).json();assert.equal(after.default_assistant.status,'completed');assert.notEqual(after.default_assistant.room_instance,before.default_assistant.room_instance);
   assert.equal(after.rooms.length,1);assert.equal(await page.locator('#messages .message').count(),0);
   assert.equal(await page.locator('#room-list [data-default-assistant="true"] .room-more').count(),0);
   await page.reload();await page.locator('#room-list [data-default-assistant="true"]').waitFor();
   const final=await(await fetch(endpoint+'/v1/rooms')).json();assert.equal(final.default_assistant.room_instance,after.default_assistant.room_instance);
   assert.deepEqual(errors,[]);console.log('Chromium passed: legacy deletion stays absent until explicit restore, fresh default selected once, no fake task or delete affordance.');return;
  }
  assert.equal(await page.locator('#direct-notifications').count(),0);
  await page.locator('#room-list [data-direct="true"] .room-choice[aria-current="true"]').waitFor();
  assert.equal(await page.locator('#room-list [data-direct="true"]').count(),1);
  assert.equal(await page.locator('#member-rail').getAttribute('aria-hidden'),'true');
  assert.deepEqual(await page.locator('.conversation-shortcut:visible').evaluateAll(nodes=>nodes.map(n=>n.id)),['conversation-files','conversation-details']);
  await openMemberDetails();
  // A cold page holds member readiness while the private settings stay open.
  const cold=await context.newPage();let releaseMembers;
  await cold.emulateMedia({colorScheme:'light'});
  const membersReady=new Promise(resolve=>{releaseMembers=resolve;});
  await cold.route('**/v1/member/list',async route=>{await membersReady;await route.fallback();});
  await cold.addInitScript(()=>sessionStorage.setItem('teamx.room-panels',JSON.stringify({members:true})));
  await cold.goto(endpoint,{waitUntil:'commit'});
  // Cold entry keeps the workspace behind the loading screen until members arrive.
  await cold.locator('#direct-settings-loading:not([hidden])').waitFor({state:'attached'});
  await cold.locator('#app-loading').waitFor();
  assert.equal(await cold.locator('#member-rail').getAttribute('aria-hidden'),'false');
  assert.equal(await cold.locator('#members').isVisible(),false);
  assert.equal(await cold.locator('#activity-dialog').evaluate(el=>el.open),false);
  releaseMembers();await cold.locator('#agent-controls').waitFor();
  assert.equal(await cold.locator('#direct-settings-loading').isVisible(),false);
  assert.equal(await cold.locator('#activity-title').innerText(),'设置');
  await page.locator('#user-menu-toggle').click();await page.locator('#open-settings').click();await page.locator('#settings-tab-general').click();
  // A manual choice applies across tabs. Following the system uses each window's own preference.
  const theme=page.getByRole('group',{name:'主题',exact:true});
  const choice=name=>theme.getByRole('radio',{name,exact:true});
  const expectScheme=(tab,scheme)=>tab.waitForFunction(value=>getComputedStyle(document.documentElement).colorScheme===value,scheme);
  assert.equal(await choice('跟随系统').isChecked(),true);
  await page.emulateMedia({colorScheme:'dark'});await expectScheme(page,'dark');
  // Sample the first frame, before a slow assertion could mask a color transition.
  await theme.evaluate(group=>{
   group.addEventListener('change',()=>{
    window.themeTransitions=new Promise(resolve=>requestAnimationFrame(()=>{
     resolve(document.getAnimations().filter(a=>a.playState==='running' && a.transitionProperty?.endsWith('color')).map(a=>a.transitionProperty));
    }));
   },{once:true});
  });
  await choice('浅色').check();await expectScheme(page,'light');
  assert.deepEqual(await page.evaluate(()=>window.themeTransitions),[]);
  await choice('浅色').press('ArrowRight');await expectScheme(cold,'dark');
  assert.equal(await choice('深色').isChecked(),true);
  await choice('跟随系统').check();await expectScheme(cold,'light');await expectScheme(page,'dark');
  await cold.close();
  // Escape dismisses a nested picker before its parent settings dialog.
  await page.locator('#timezone-picker-toggle').click();await page.keyboard.press('Escape');
  assert.equal(await page.locator('#settings-dialog').evaluate(el=>el.open),true);
  assert.equal(await page.locator('#timezone-options').isVisible(),false);
  await page.keyboard.press('Escape');
  assert.equal(await page.locator('#settings-dialog').evaluate(el=>el.open),false);
  assert.equal(await page.locator('#close-activity').isVisible(),true);
  assert.equal(await page.locator('#member-list-view').isVisible(),false);
  assert.equal(await page.locator('#agent-tab-profile').getAttribute('aria-selected'),'true');
  assert.deepEqual(await page.locator('#agent-tabs button').allTextContents(),['档案','平台','通知','规则','活动']);
  assert.equal(await page.locator('#activity-title').innerText(),'设置');
  assert.equal(await page.locator('#activity-dialog > header #activity-avatar').count(),0);
  assert.equal(await page.locator('#agent-controls #activity-avatar').isVisible(),true);
  await page.locator('#agent-actions').getByRole('button',{name:/暂停/}).waitFor();
  await page.locator('#agent-actions').getByRole('button',{name:/暂停/}).click();
  await page.locator('#agent-actions').getByRole('button',{name:/启用/}).waitFor();
  await page.locator('#close-activity').click();
  const paused=page.locator('#execution-text .execution-member').filter({hasText:'已暂停'});
  await paused.click();
  await page.locator('#agent-controls').waitFor();
  await page.locator('#agent-actions').getByRole('button',{name:/启用/}).waitFor();
  const layouts=[];
  for(const viewport of [{width:1440,height:1000},{width:390,height:844},{width:320,height:568},{width:844,height:390}]) {
   await page.setViewportSize(viewport);
   await page.evaluate(()=>new Promise(resolve=>requestAnimationFrame(()=>requestAnimationFrame(resolve))));
   if(!await page.locator('#member-rail').isVisible())await toggleConversationDetails(page);
   if(!await page.locator('#activity-dialog').evaluate(el=>el.open))await openMemberDetails();
   await page.locator('#agent-tab-profile').click();
   const before=await page.locator('#agent-tabs').boundingBox();
   await page.locator('#agent-controls').evaluate(el=>{el.scrollTop=el.scrollHeight;});
   const metrics=await page.evaluate(()=>{
    const header=document.querySelector('#activity-dialog .activity-header').getBoundingClientRect(),tabs=document.querySelector('#agent-tabs').getBoundingClientRect();
    return {headerBottom:header.bottom,tabTop:tabs.top,tabBottom:tabs.bottom,overflow:document.documentElement.scrollWidth-innerWidth,
     allTabsVisible:[...document.querySelectorAll('#agent-tabs button')].every(button=>{const r=button.getBoundingClientRect();return r.left>=0 && r.right<=innerWidth && r.bottom<=innerHeight;})};
   });
   assert(Math.abs(metrics.tabTop-before.y)<1,JSON.stringify(metrics));
   assert(metrics.tabTop-metrics.headerBottom<2 && metrics.allTabsVisible && metrics.overflow<=1,JSON.stringify({viewport,metrics}));
   assert.equal(await page.locator('#agent-actions').isVisible(),true);
   if(process.env.TEAMX_DM_BROWSER_ARTIFACTS){const fs=require('node:fs/promises'),path=require('node:path');await fs.mkdir(process.env.TEAMX_DM_BROWSER_ARTIFACTS,{recursive:true});await page.locator('#member-rail').screenshot({path:path.join(process.env.TEAMX_DM_BROWSER_ARTIFACTS,`profile-${viewport.width}x${viewport.height}.png`)});}
   await page.locator('#agent-tab-platforms').click();assert.equal(await page.locator('#agent-controls').isVisible(),false);
   assert.equal(await page.locator('#activity-avatar').isVisible(),false);assert.equal(await page.locator('#agent-actions').isVisible(),false);
   await page.locator('#agent-tab-platforms').press('End');assert.equal(await page.locator('#agent-tab-activity').getAttribute('aria-selected'),'true');
   await page.locator('#agent-tab-activity').press('Home');assert.equal(await page.locator('#agent-tab-profile').getAttribute('aria-selected'),'true');
   layouts.push({viewport,...metrics});
  }
  await page.setViewportSize({width:1440,height:1000});
  await page.locator('#message-input').fill('DM draft');
  // Polling preserves selected tab, mounted node and focus.
  await page.locator('#agent-tab-inbox').click();await page.locator('#message-input').focus();
  await page.evaluate(()=>window.savedInbox=document.querySelector('#inbox-member-view'));
  await page.waitForTimeout(2300);
  assert.equal(await page.locator('#agent-tab-inbox').getAttribute('aria-selected'),'true');
  assert.equal(await page.evaluate(()=>document.activeElement===document.querySelector('#message-input')&&window.savedInbox===document.querySelector('#inbox-member-view')),true);
  await page.locator('#room-list [data-direct="false"] .room-choice').first().click();
  await page.waitForFunction(()=>document.querySelector('#message-input').placeholder==='发送给 '+document.querySelector('#room-name').textContent.trim());
  await page.locator('#member-list-view').waitFor();
  assert.match(await page.locator('#message-input').getAttribute('placeholder'),/^发送给 /);
  assert.equal(await page.locator('#notification-sources').count(),0);
  await page.locator('#message-input').fill('Room draft');await page.reload();
  await page.locator('#room-list .room-choice[aria-current="true"]').waitFor();
  assert.equal(await page.locator('#message-input').inputValue(),'Room draft');
  await page.locator('#room-list [data-direct="true"] .room-choice').first().click();
  await openMemberDetails();
  assert.equal(await page.locator('#message-input').inputValue(),'DM draft');
  // Narrow view starts with chat; the conversation menu opens full-height details.
  await page.setViewportSize({width:390,height:844});
  await page.locator('#member-rail').waitFor({state:'hidden'});
  assert.equal(await page.locator('#member-rail').isVisible(),false);
  assert.equal(await page.locator('#compose').evaluate(el=>el.getBoundingClientRect().bottom<=innerHeight),true);
  await toggleConversationDetails(page);
  await openMemberDetails();
  await page.locator('#close-activity').click();
  await page.locator('#member-rail').waitFor({state:'hidden'});
  await page.locator('#room-menu-label').focus();await page.keyboard.press('Enter');await page.locator('#conversation-open-details').click();
  await openMemberDetails();await page.keyboard.press('Escape');
  await page.locator('#member-rail').waitFor({state:'hidden'});
  await page.waitForFunction(()=>document.activeElement.id==='room-menu-label');
  assert.equal(await page.evaluate(()=>document.activeElement.id),'room-menu-label');
  assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);
  await page.setViewportSize({width:1440,height:1000});
  const createRoom=async()=>{
   await page.locator('#new-room').click();
   await page.getByRole('menuitem',{name:'新建房间',exact:true}).click();
  };
  // With just the default assistant, try a preset without adding any DMs.
  const dinner=async()=>{
   await createRoom();
   await page.locator('#assistant-list input').first().waitFor();
   await page.getByRole('button',{name:/使用预设团队/}).click();
   assert.ok(await page.locator('#create-room').isDisabled());
   await page.locator('#team').selectOption('takeout-dinner');
   assert.match(await page.locator('#team-description').innerText(),/模拟菜单/);
   assert.match(await page.locator('#team-members').innerText(),/选菜搭配/);
   assert.doesNotMatch(await page.locator('#team-members').innerText(),/xiaolin/);
   assert.match(await page.locator('#create-team-fields').innerText(),/不会新增私信/);
  };
  await createRoom();
  await page.getByRole('button',{name:/体验多人协作/}).click();
  await page.keyboard.press('Escape');
  await page.waitForFunction(()=>document.activeElement.id==='choose-team');
  await page.locator('#close-create').click();
  await page.waitForFunction(()=>document.activeElement.id==='new-room');
  const original=(await(await fetch(endpoint+'/v1/rooms')).json()).rooms;
  assert.equal(original.length,2);
  await dinner();
  if(process.env.TEAMX_DM_BROWSER_ARTIFACTS)await page.locator('#create-dialog').screenshot({path:require('node:path').join(process.env.TEAMX_DM_BROWSER_ARTIFACTS,'preset.png')});
  await page.locator('#create-room').click();
  await page.locator('#room-name').getByText(/朋友聚餐/).waitFor();
  await page.waitForFunction(()=>document.querySelector('#message-input').value.includes('模拟菜单'));
  await page.locator('#message-input').fill('改成六个人');
  assert.ok(await page.locator('#toggle-add').isHidden());
  const trial=(await(await fetch(endpoint+'/v1/rooms')).json()).rooms;
  assert.equal(trial.length,original.length+1);
  assert.equal(trial.filter(r=>r.is_direct).length,1);
  assert.equal(trial.find(r=>r.team_id==='takeout-dinner').members.length,3);
  assert.equal(await page.locator('#messages .message').count(),0);
  await page.locator('#room-list [data-direct="true"] .room-choice').first().click();
  await page.waitForFunction(()=>document.querySelector('#message-input').value==='DM draft');
  // Explicit DM creation has no team picker and does not post a fake task.
  await page.locator('#new-room').click();await page.getByRole('menuitem',{name:'新建助理',exact:true}).click();
  assert.equal(await page.locator('#team').isVisible(),false);
  const nameInput=page.getByRole('textbox',{name:'助理名称',exact:true});
  assert.equal(await nameInput.evaluate(el=>getComputedStyle(el).textAlign),'center');
  assert.ok(await page.locator('#create-name-heading').evaluate(el=>el.offsetHeight<=1));
  assert.ok(await page.locator('#create-room').isDisabled());
  await nameInput.fill('另一位助理');
  assert.ok(await page.locator('#create-room').isEnabled());
  await nameInput.fill('　 ');
  assert.ok(await page.locator('#create-room').isDisabled());
  await nameInput.fill('另一位助理');
  const avatar=selector=>page.locator(selector).evaluate(el=>[el.dataset.avatarTone,el.querySelector('path').getAttribute('d')]);
  const initial=await avatar('#avatar-preview');
  const editAvatar=page.getByRole('button',{name:'修改头像',exact:true});
  assert.equal(await editAvatar.getAttribute('aria-expanded'),'false');
  await editAvatar.click();
  await page.keyboard.press('ArrowRight');
  assert.ok(await page.getByRole('radio',{name:'圆角方形'}).isChecked());
  await page.getByRole('radio',{name:'金黄'}).check();
  const chosen=await avatar('#avatar-preview');
  assert.equal(chosen[0],'gold');assert.notEqual(chosen[1],initial[1]);
  await page.locator('#avatar-picker').evaluate(el=>Promise.all(el.getAnimations({subtree:true}).map(animation=>animation.finished)));
  for(const viewport of [{width:390,height:844},{width:320,height:568},{width:1440,height:1000}]) {
   await page.setViewportSize(viewport);
   assert.ok(await page.locator('#create-dialog').evaluate(el=>el.scrollWidth<=el.clientWidth));
   const swatches=await page.locator('#avatar-colors .avatar').evaluateAll(nodes=>nodes.map(el=>[el.parentElement.offsetTop,getComputedStyle(el).backgroundColor]));
   assert.equal(new Set(swatches.map(([,color])=>color)).size,12);
   assert.equal(swatches.length,12);
   assert.equal(swatches.filter(([top])=>top===swatches[0][0]).length,6);
   assert.equal(new Set(swatches.map(([top])=>top)).size,2);
   if(process.env.TEAMX_DM_BROWSER_ARTIFACTS)await page.locator('#create-dialog').screenshot({path:require('node:path').join(process.env.TEAMX_DM_BROWSER_ARTIFACTS,`create-${viewport.width}.png`)});
  }
  await page.locator('#avatar-picker').getByRole('button',{name:'收起',exact:true}).click();
  assert.equal(await page.locator('#avatar-picker').isVisible(),false);
  await editAvatar.click();
  await page.keyboard.press('Escape');
  assert.equal(await editAvatar.getAttribute('aria-expanded'),'false');
  assert.deepEqual(await avatar('#avatar-preview'),chosen);
  await page.getByRole('button',{name:'创建并进入',exact:true}).click();
  await page.locator('#room-name').getByText('另一位助理',{exact:true}).waitFor();
  await openMemberDetails();
  assert.deepEqual(await avatar('#activity-avatar'),chosen);
  await page.locator('#agent-actions').getByRole('button',{name:/暂停/}).waitFor();
  await page.locator('#close-activity').click();
  assert.equal(await page.locator('#messages .message').count(),0);
  assert.equal(await page.locator('#message-input').inputValue(),'');
  assert.equal(await page.locator('#empty > p').textContent(),'告诉我你想处理的事，也可以粘贴一段内容。');
  assert.deepEqual(await page.locator('#direct-suggestions button').allTextContents(),['整理待办','总结内容','起草消息']);
  assert.deepEqual((await page.locator('#platform-suggestions button').allTextContents()).sort(),['接入飞书','接入 GitLab','接入 Gmail','接入 Scion'].sort());
  await page.locator('#direct-suggestions button').first().click();
  const todoDraft='请把下面的内容整理成待办清单，列出事项、负责人和截止时间：\n\n';
  assert.equal(await page.locator('#message-input').inputValue(),todoDraft);
  assert.equal(await page.locator('#messages .message').count(),0);
  await page.locator('#direct-suggestions button').last().click();
  assert.match(await page.locator('#message-input').inputValue(),/收件人/);
  await page.locator('#direct-suggestions button').first().click();
  assert.equal(await page.locator('#messages .message').count(),0);
  // A shared account does not imply this new assistant has notifications/tools.
  let larkValidation='valid';
  await page.route('**/v1/platforms?*',async route=>{
   const response=await route.fetch({url:managerURL(route.request().url())}),data=await response.json();
   data.platforms.push({id:'suggestion-lark',provider:'lark',name:'工作飞书',validation:{status:larkValidation}});
   try {
    await route.fulfill({response,json:data});
   } catch(error) {
    if(!String(error).includes('Route is already handled'))throw error;
   }
  });
  await page.reload();
  await page.locator('#platform-suggestions').waitFor();
  assert.deepEqual(await avatar('#room-list [aria-current="true"] .room-avatar-image'),chosen);
  assert.deepEqual(await page.locator('#direct-suggestions button').allTextContents(),['整理待办','总结内容','起草消息']);
  assert.deepEqual((await page.locator('#platform-suggestions button').allTextContents()).sort(),['接入飞书','接入 GitLab','接入 Gmail','接入 Scion'].sort());
  assert.equal(await page.locator('#message-input').inputValue(),todoDraft);
  // Suggestions can render before the restored conversation is connected.
  await page.locator('#send:enabled').waitFor();
  await page.locator('#onboard-lark').click();
  assert.equal(await page.locator('#message-input').inputValue(),todoDraft);
  assert.match(await page.locator('#send-error').textContent(),/未发送/);
  assert.equal(await page.locator('#messages .message').count(),0);
  larkValidation='failed';
  await page.reload();
  await page.locator('#platform-suggestions').waitFor();
  assert.equal(await page.locator('#message-input').inputValue(),todoDraft);
  await page.locator('#send:enabled').waitFor();
  await page.unrouteAll({behavior:'wait'});
  await page.locator('#message-input').fill('');
  for(const viewport of [{width:1440,height:1000},{width:390,height:844}]){
   await page.setViewportSize(viewport);
   assert.equal(await page.locator('#platform-suggestions').isVisible(),true);
   assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);
   if(process.env.TEAMX_DM_BROWSER_ARTIFACTS){const fs=require('node:fs/promises'),path=require('node:path');await fs.mkdir(process.env.TEAMX_DM_BROWSER_ARTIFACTS,{recursive:true});await page.screenshot({path:path.join(process.env.TEAMX_DM_BROWSER_ARTIFACTS,`welcome-${viewport.width}.png`),fullPage:true});}
  }
  await page.locator('#onboard-gitlab').click();
  await page.waitForFunction(()=>document.querySelector('#platform-suggestions').hidden);
  assert.match(await page.locator('#messages').textContent(),/帮我接入GitLab/);
  assert.equal(await page.locator('#settings-dialog').isVisible(),false);
  await page.setViewportSize({width:1440,height:1000});
  // A second tab sees the same single default, while this tab keeps its choice.
  const second=await context.newPage();await second.goto(endpoint);
  await second.locator('#room-list [data-default-assistant="true"]').waitFor();
  assert.equal(await second.locator('#room-list [data-default-assistant="true"]').count(),1);
  await page.reload();await page.locator('#room-name').getByText('另一位助理',{exact:true}).waitFor();
  // The default has no delete affordance and the server also rejects bypasses.
  assert.equal(await second.locator('#room-list [data-default-assistant="true"] .room-more').count(),0);
  const forbidden=await second.evaluate(async()=>{
   const catalog=await(await fetch('/v1/rooms')).json(),ref=catalog.default_assistant;
   const response=await fetch('/v1/rooms/delete',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({service_epoch:catalog.service_epoch,caller:{kind:'human',id:catalog.operator},room_id:ref.room_id,room_instance:ref.room_instance})});return response.status;
  });assert.equal(forbidden,409);
  const creations=[];
  page.on('request',req=>{if(req.url().endsWith('/v1/rooms/create'))creations.push(req.postDataJSON());});
  const before=(await(await fetch(endpoint+'/v1/rooms')).json()).rooms;
  for(const width of [1440,390]){
   await page.setViewportSize({width,height:width===390?844:1000});
   if(width===390)await page.locator('#mobile-back-to-rooms').click();
   await createRoom();
   const choices=page.locator('#assistant-list input');
   await choices.first().waitFor();
   assert.equal(await choices.count(),2);
   const tones=await page.locator('#assistant-list .direct-avatar').evaluateAll(avatars=>avatars.map(el=>el.dataset.avatarTone));
   assert.equal(tones.length,2);
   assert.deepEqual(tones,await page.locator('#room-list [data-direct="true"] .direct-avatar').evaluateAll(avatars=>avatars.map(el=>el.dataset.avatarTone)));
   assert.doesNotMatch(await page.locator('#assistant-list').innerText(),/内置 DSH/);
   assert.equal(await page.locator('#create-room').isDisabled(),true);
   await choices.nth(0).check();await choices.nth(1).check();
   const dialogHeight=()=>page.locator('#create-dialog').evaluate(el=>el.offsetHeight);
   const height=await dialogHeight();
   await page.locator('#new-room-name').fill('讨论');
   await page.getByRole('button',{name:'使用预设团队',exact:true}).press('Enter');
   assert.equal(await page.evaluate(()=>document.activeElement.id),'team');
   assert.equal(await page.locator('#create-room').isDisabled(),true);
   assert.equal(await choices.first().isVisible(),false);
   assert.equal(await dialogHeight(),height);
   if(width===390)await page.goBack();
   else await page.getByRole('button',{name:'返回选择助理'}).press('Enter');
   await page.waitForFunction(()=>document.activeElement.id==='choose-team');
   assert.equal(await page.locator('#new-room-name').inputValue(),'讨论');
   await page.locator('#new-room-name').fill('');
   assert.equal(await dialogHeight(),height);
   assert.equal(await page.locator('#assistant-list input:checked').count(),2);
   const delivery=await page.locator('#assistant-delivery').innerText();
   assert.match(delivery,/房间正文、可见历史和角色指令.*内置 DSH/);
   assert.equal(delivery.match(/内置 DSH/g).length,1);
   assert.equal(await page.locator('#create-dialog').evaluate(el=>el.scrollWidth<=el.clientWidth),true);
   if(process.env.TEAMX_DM_BROWSER_ARTIFACTS)await page.locator('#create-dialog').screenshot({path:require('node:path').join(process.env.TEAMX_DM_BROWSER_ARTIFACTS,'assistants-'+width+'.png')});
   await page.locator('#create-room').click();
   await page.locator('#room-name').getByText('讨论',{exact:true}).waitFor();
   assert.equal(creations.at(-1).team_id,undefined);
   assert.deepEqual(creations.at(-1).assistants.map(a=>a.room_instance),before.filter(r=>r.is_direct).map(r=>r.room_instance));
   assert.equal(await page.locator('#messages .message').count(),0);
   assert.equal(await page.locator('#message-input').inputValue(),'');
   if(await page.locator('#member-sidebar').getAttribute('aria-hidden')==='true')await toggleConversationDetails(page);
   await page.locator('#members button.member-summary').filter({hasText:'另一位助理'}).click();
   await page.locator('#agent-tab-platforms').click();
   await page.locator('#member-notification-empty').waitFor();
   assert.match(await page.locator('#member-notification-empty').innerText(),/私信中的平台授权不会带入房间/);
   await page.locator('#member-notification-add-toggle').click();
   assert.match(await page.locator('#member-platform-add-hint').innerText(),/启用工具不会改变通知/);
   await page.locator('#agent-tab-profile').click();
   assert.deepEqual(await avatar('#activity-avatar'),chosen);
   await page.getByRole('button',{name:'给 另一位助理 发私信'}).click();
   await page.locator('#room-name').getByText('另一位助理',{exact:true}).waitFor();
   console.log('Assistant picker',width,'two selections, no fields or extra pages, returned to original DM');
  }
  await page.setViewportSize({width:1440,height:1000});
  await dinner();await page.locator('#create-room').click();
  await page.locator('#room-name').getByText(/朋友聚餐/).waitFor();
  assert.equal(creations.length,3);
  assert.equal(creations[2].team_id,'takeout-dinner');
  assert.deepEqual(Object.keys(creations[2]).sort(),['caller','create_id','name','service_epoch','team_id']);
  await page.waitForFunction(()=>document.querySelector('#message-input').value.includes('模拟菜单'));
  const after=(await(await fetch(endpoint+'/v1/rooms')).json()).rooms;
  assert.equal(after.filter(r=>r.is_direct).length,2);
  assert.equal(after.length,before.length+3);
  assert(after.slice(before.length).every(room=>!room.last_message_at));
  // Rejoin from the same picker, then observe source deletion from another tab.
  await page.locator('#room-list .room-choice').filter({hasText:'讨论'}).first().click();
  await page.locator('#room-name').getByText('讨论',{exact:true}).waitFor();
  if(await page.locator('#member-sidebar').getAttribute('aria-hidden')==='true')await toggleConversationDetails(page);
  const invited=page.locator('#members button.member-summary').filter({hasText:'另一位助理'});
  const previousID=await invited.getAttribute('data-activity-member');
  await invited.click();
  await page.locator('#agent-tab-profile').click();
  page.once('dialog',dialog=>dialog.accept());
  await page.locator('#remove-assistant').click();
  await invited.waitFor({state:'detached'});
  await page.getByRole('button',{name:'邀请助理'}).click();
  const radio=page.getByRole('radio',{name:'另一位助理'});
  await radio.waitFor();
  assert.equal(await page.locator('#invite-assistant input').count(),1);
  assert.deepEqual(await avatar('#invite-assistant .avatar'),chosen);
  await radio.check();
  assert.match(await page.locator('#invite-destination').innerText(),/加入后.*内置 DSH/);
  if(process.env.TEAMX_DM_BROWSER_ARTIFACTS)await page.locator('#invite-form').screenshot({path:require('node:path').join(process.env.TEAMX_DM_BROWSER_ARTIFACTS,'invite.png')});
  await page.locator('#invite-submit').click();
  await invited.waitFor();
  assert.notEqual(await invited.getAttribute('data-activity-member'),previousID);
  await invited.click();
  await page.locator('#agent-tab-profile').click();
  await page.locator('#open-source-direct').waitFor();
  // A manually created DM remains deletable from another tab.
  const manual=second.locator('#room-list [data-default-assistant="false"]').filter({hasText:'另一位助理'});
  await manual.locator('.room-more').click();await second.locator('#room-action-delete').click();
  assert.equal(await second.evaluate(()=>document.activeElement.id),'delete-dismiss');
  assert.match(await second.locator('#delete-message').innerText(),/全部聊天记录、助理上下文和专属工作区文件/);
  assert.match(await second.locator('#delete-hint').innerText(),/其他房间.*成员设置和聊天记录不受影响/);
  await second.keyboard.press('Escape');assert.equal(await manual.isVisible(),true);
  await manual.locator('.room-more').click();await second.locator('#room-action-delete').click();await second.locator('#delete-submit').click();await manual.waitFor({state:'detached'});
  await second.reload();await second.locator('#room-list [data-default-assistant="true"]').waitFor();
  assert.equal(await second.locator('#room-list [data-default-assistant="true"]').count(),1);
  await page.locator('#open-source-direct').waitFor({state:'hidden'});
  assert.equal(await page.locator('#activity-avatar').innerText(),'另一');
  await page.locator('#close-activity').click();
  if(process.env.TEAMX_DM_BROWSER_ARTIFACTS){const fs=require('node:fs/promises'),path=require('node:path');await fs.mkdir(process.env.TEAMX_DM_BROWSER_ARTIFACTS,{recursive:true});await page.screenshot({path:path.join(process.env.TEAMX_DM_BROWSER_ARTIFACTS,'desktop.png'),fullPage:true});await page.setViewportSize({width:390,height:844});await page.screenshot({path:path.join(process.env.TEAMX_DM_BROWSER_ARTIFACTS,'mobile.png'),fullPage:true});}
  assert.deepEqual(errors,[]);
  assert.equal(await page.evaluate(()=>window.directMemberListFrames),0);
  // Project one full device with both a healthy instance and an expired login.
  const picker=await context.newPage(),device='a'.repeat(64);
  picker.setDefaultTimeout(6000);
  await picker.route('**/v1/ui',async route=>{
   const response=await route.fetch({url:managerURL(route.request().url())});
   await route.fulfill({response,json:{...await response.json(),remote_direct:true,worker_management:true}});
  });
  await picker.route('**/v1/collaboration/workers',route=>route.fulfill({json:{devices:[{
   ID:device,Host:'mac',Scope:{PerCollaboration:true},TextDM:true,Authorized:true,Online:true,Ready:true,Used:1,Limit:1,
   Runtimes:[{Runtime:'writer',Backend:'claude',Ready:true,Model:'deepseek-v4.1-flash-1017',Choice:{runtime:'writer',backend:'claude',model:'deepseek-v4.1-flash-1017',effort:''}},{Runtime:'personal',Failure:'login'},{Runtime:'work',Ready:true,Model:'gpt-6.1-sol',Effort:'high',Choice:{runtime:'work',model:'gpt-6.1-sol',effort:'high'}}]
  }]}}));
  await picker.goto(endpoint);
  await picker.locator('#new-room').click();await picker.getByRole('menuitem',{name:'新建助理',exact:true}).click();
  const options=picker.locator('#create-execution summary');
  const source=picker.getByRole('combobox',{name:'助理来源'});
  assert.ok(await options.isVisible());
  assert.equal(await source.isVisible(),false);
  await options.press('Enter');
  assert.equal(await source.isVisible(),true);
  assert.equal(await source.inputValue(),'dsh');
  await source.selectOption('codex');
  assert.equal(await picker.locator('#direct-device-notice').isVisible(),true);
  await picker.locator('#direct-device option').filter({hasText:'请选择设备和实例'}).waitFor({state:'attached'});
  await options.click();
  assert.equal(await picker.locator('#direct-device').isVisible(),false);
  assert.equal(await picker.locator('#direct-device-notice').isVisible(),false);
  assert.match(await options.innerText(),/请选择设备和实例/);
  await options.click();
  for(const width of [1440,390]){
   await picker.setViewportSize({width,height:844});
   await picker.locator('#direct-device').selectOption(device+'/work');
   assert.match(await picker.locator('#direct-device-hint').innerText(),/work.*OpenAI.*等待名额/);
   await picker.locator('#direct-device').selectOption(device+'/writer');
   assert.match(await picker.locator('#direct-device-hint').innerText(),/Claude Code.*writer.*OpenCSG.*deepseek.*等待名额/);
   assert.doesNotMatch(await picker.locator('#direct-device-hint').innerText(),/OpenAI|推理强度/);
   assert.equal(await picker.locator('#direct-device option:disabled').filter({hasText:/personal.*登录失效/}).count(),1);
   assert.equal(await picker.locator('#create-dialog').evaluate(el=>el.scrollWidth<=el.clientWidth),true);
   await options.click();
   assert.equal(await source.isVisible(),false);
   assert.equal(await picker.locator('#direct-device').isVisible(),false);
   assert.equal(await picker.locator('#direct-manage').isVisible(),false);
   assert.match(await options.innerText(),/私有设备.*mac.*Claude Code.*writer/);
   assert.ok(await picker.locator('#direct-device-notice').isVisible());
   assert.match(await picker.locator('#direct-device-notice').innerText(),/OpenCSG.*deepseek/);
   assert.equal(await picker.locator('#create-dialog').evaluate(el=>el.scrollWidth<=el.clientWidth),true);
   await options.press('Enter');
   assert.equal(await picker.locator('#direct-device').inputValue(),device+'/writer');
  }
  await source.selectOption('dsh');
  await options.click();
  assert.equal(await options.innerText(),'更多选项');
  assert.equal(await picker.locator('#direct-device-notice').isVisible(),false);
  await picker.locator('#close-create').click();
  await picker.locator('#mobile-back-to-rooms').click();
  await picker.locator('#new-room').click();await picker.getByRole('menuitem',{name:'新建助理',exact:true}).click();
  assert.equal(await source.isVisible(),false);
  assert.equal(await picker.locator('#direct-device').isVisible(),false);
  console.log(JSON.stringify({layouts,direct_member_list_frames:0,cold_settings_loading:true}));
  console.log('Chromium passed: unified conversations, protected default and HTTP rejection, manual DM deletion, direct inspector, polling focus/tab, member platform entry, mobile and second tab.');
 } finally {await browser.close();}
})().catch(e=>{console.error(e);process.exitCode=1});
