const {chromium}=require("playwright");
const assert=require("node:assert/strict");
const {execFileSync}=require("node:child_process");

(async()=>{
  const browser=await chromium.launch({headless:true});
  const page=await browser.newPage();
  const dialog=page.locator("#task-sets");
  const click=name=>dialog.getByRole("button",{name,exact:true}).click();
  const errors=[],readsBySource=[];
  page.on("request",req=>{
    const url=new URL(req.url());
    if(url.pathname.endsWith("/collaboration/tasksets")){
      const data=req.postDataJSON();
      if(["file","image"].includes(data.action))readsBySource.push(data);
    }else if(/workspace\/files\/(preview|content)$/.test(url.pathname)){
      readsBySource.push(Object.fromEntries(url.searchParams));
    }
  });
  async function downloadBytes(button){
    const pending=page.waitForEvent("download");
    await button.click();
    return require("node:fs").readFileSync(await (await pending).path());
  }
  page.on("pageerror",e=>errors.push(e.message));
  let protect=false,secondRequest;
  page.on("dialog",d=>protect?d.dismiss():d.accept(d.type()==="prompt"?"停止调研":undefined));
  page.setDefaultTimeout(8000);
  try {
    await page.goto(process.argv[2]);
    await page.locator(`[data-room-key*='${process.argv[3]}'] .room-choice`).click();
    await page.waitForFunction(()=>!document.querySelector("#message-input").disabled);
    if(!process.argv[4]){
      const actions=[];
      page.on("request",req=>{
        if(req.url().endsWith("/collaboration/tasksets"))actions.push(req.postDataJSON().action);
      });
      for(const width of [1280,360]){
        await page.setViewportSize({width,height:800});
        const title="导出计划 "+width;
        const result=await fetch(process.argv[2]+"/v1/collaboration/tasksets",{
          method:"POST",headers:{Authorization:"Bearer "+process.env.TEAMX_EXECUTION_TOKEN,"Content-Type":"application/json"},
          body:JSON.stringify({...JSON.parse(process.env.DRAFT_REQUEST),operation_id:"draft-"+width,
            task_plan:{title,tasks:[{key:"api",title:"生成表格",body:"输出 CSV"}]}})
        });
        assert.equal(result.status,200,await result.text());
        const card=page.locator("#timeline .task-set-card").filter({hasText:title});
        const open=card.getByRole("button",{name:"查看计划"});
        await open.waitFor();
        assert.match(await card.innerText(),/仅你可见/);
        assert.equal(await card.getByRole("button").count(),1);
        actions.length=0;
        await open.click();
        const task=dialog.locator("#task-set-list").getByRole("button",{name:/生成表格/});
        await task.waitFor();
        assert.deepEqual(actions,["get"]);
        assert.equal(await dialog.getByText("准备代码协作").count(),0);
        const more=dialog.getByRole("button",{name:"更多",exact:true}),menu=dialog.locator("#task-sets-menu");
        await more.click();
        await menu.waitFor();
        assert.equal(await menu.getByLabel("定义版本").count(),0);
        assert.equal(await menu.locator(":focus-visible").count(),0);
        const trigger=await more.boundingBox(),popup=await menu.boundingBox();
        assert.ok(popup.x>=0&&Math.abs(popup.x+popup.width-trigger.x-trigger.width)<1&&popup.y>=trigger.y+trigger.height);
        await page.keyboard.press("Escape");
        await more.press("ArrowDown");
        assert.ok(await menu.getByRole("button",{name:"复制为草稿"}).evaluate(n=>n.matches(":focus-visible")));
        await page.keyboard.press("Escape");
        assert.ok(await more.evaluate(n=>document.activeElement===n));
        if(width===1280){
          await click("编辑");
          const text=dialog.getByLabel("README.md");
          await text.fill((await text.inputValue())+"\n编辑中");
          protect=true;await open.click();protect=false;
          assert.match(await text.inputValue(),/编辑中/);
          await click("保存草稿");
          await card.getByText(/创建时 v1 · 当前 v2/).waitFor();
          await dialog.getByText("创建时 v1 · 当前 v2").waitFor();
          await click("关闭任务");
          assert.ok(await open.evaluate(n=>document.activeElement===n));
          await open.click();
          await dialog.getByText("创建时 v1 · 当前 v2").waitFor();
          await click("关闭任务");
        }else{
          await task.click();
          await click("返回任务列表");
          await click("返回会话");
        }
        assert.ok(await open.evaluate(n=>document.activeElement===n));
      }
      await page.setViewportSize({width:1280,height:800});
      const denied=page.locator(".task-set-card").filter({hasText:"导出计划 1280"});
      await denied.getByRole("button",{name:"查看计划"}).click();
      await dialog.getByText("创建时 v1 · 当前 v2").waitFor();
      assert.equal(await dialog.getByText("导出计划 360").count(),0);
      await click("关闭任务");
      await page.route("**/v1/collaboration/tasksets",route=>route.fulfill({status:403,json:{code:"identity"}}),{times:1});
      await denied.getByRole("button",{name:"查看计划"}).click();
      await dialog.getByText(/计划暂不可用/).waitFor();
      await denied.waitFor({state:"detached"});
      await click("关闭任务");
      assert.ok(await page.locator("#message-input").evaluate(n=>document.activeElement===n));
    }
    const draft=page.locator(".task-set-card");
    const send=async text=>{
      await page.locator("#message-input").fill(text);
      await page.locator("#send").click();
      await page.locator("#timeline").getByText(text,{exact:true}).first().waitFor();
    };
    if(process.argv[4]==="feedback"){
      const request=async (params,status=200)=>{
        const res=await fetch(process.argv[2]+"/v1/collaboration/tasksets",{
          method:"POST",headers:{Authorization:"Bearer "+process.env.TEAMX_EXECUTION_TOKEN,"Content-Type":"application/json"},
          body:JSON.stringify({...JSON.parse(process.env.DRAFT_REQUEST),...params})
        });
        const body=await res.text();
        assert.equal(res.status,status,body);
        return JSON.parse(body);
      };
      await page.locator("#room-menu-label").click();
      await page.locator("#conversation-open-tasks").click();
      await dialog.getByText(/规划任务/).waitFor();
      await click("关闭任务");
      const plus=page.locator("#compose-more"),option=page.locator("#plan-tasks"),input=page.locator("#message-input");
      const cancel=page.getByRole("button",{name:"取消规划任务"});
      const toolbar=async planning=>{
        assert.equal(await cancel.isVisible(),planning);
        assert.ok(await page.locator("#workspace-shortcut").isHidden());
        const [left,text,right]=await Promise.all([plus,input,page.locator("#send")].map(el=>el.boundingBox()));
        assert.equal(left.y,right.y);
        if(planning){
          const chip=await cancel.boundingBox();
          assert.ok(text.y+text.height<=left.y && left.x+left.width<=chip.x && chip.x+chip.width<=right.x);
        }else{
          assert.ok(left.x+left.width<=text.x && text.x+text.width<=right.x && text.y===left.y);
        }
      };
      await toolbar(false);
      await input.fill("新建导出计划");
      await plus.press("ArrowDown");
      await page.keyboard.press("ArrowDown");
      assert.ok(await option.evaluate(n=>document.activeElement===n));
      await option.press("Enter");
      await toolbar(true);
      await cancel.click();
      assert.equal(await input.inputValue(),"新建导出计划");
      await page.setViewportSize({width:360,height:700});
      await toolbar(false);
      await plus.click();
      await option.click();
      await toolbar(true);
      assert.ok(await input.evaluate(n=>document.activeElement===n));
      const posts=[];
      page.on("request",r=>{if(r.url().endsWith("/v1/send"))posts.push(r.postDataJSON());});
      await page.locator("#send").click();
      const pending=page.getByText("尚未收到规划结果",{exact:true});
      await pending.waitFor();
      assert.equal(posts[0].plan_tasks,true);
      assert.equal(posts[0].text,"新建导出计划");
      await toolbar(false);
      await page.setViewportSize({width:1280,height:800});
      const plan=await request({action:"create",source_seq:1,operation_id:"export",
        task_plan:{title:"导出计划",tasks:[{key:"api",title:"生成表格",body:"输出 CSV"}]}});
      await draft.waitFor();
      await pending.waitFor({state:"detached"});
      await send("补充讨论。".repeat(450));
      assert.equal(posts[1].plan_tasks,undefined);
      await plus.click();
      await option.click();
      await send("请把输出格式改为 TSV 并保存");
      assert.equal(posts[2].plan_tasks,true);
      await pending.waitFor();
      const visible=el=>el.evaluate(n=>{
        const r=n.getBoundingClientRect(),t=document.querySelector("#timeline").getBoundingClientRect();
        return r.bottom>t.top&&r.top<t.bottom;
      });
      assert.equal(await visible(draft),false);
      const edit=await request({action:"open",edit:true,source_seq:3});
      const file=require("node:path").join(edit.edit_directory,edit.tasks[0].file),fs=require("node:fs");
      fs.writeFileSync(file,fs.readFileSync(file,"utf8").replace("CSV","TSV"));
      await request({action:"save",source_seq:3});
      await draft.getByText(/当前 v2/).waitFor();
      await pending.waitFor({state:"detached"});
      assert.equal(await visible(draft),false);
      const feedback=page.locator("#timeline .task-plan-feedback");
      await feedback.waitFor();
      assert.match(await feedback.innerText(),/已发布 v2.*1 个文件/);
      assert.ok(await visible(feedback));
      await page.setViewportSize({width:360,height:700});
      await send("请改为 JSON 并保存");
      await request({action:"open",edit:true,source_seq:4});
      const human={...JSON.parse(process.env.DRAFT_REQUEST),caller:{kind:"human",id:process.env.USER}};
      const updated=await page.request.post(process.argv[2]+"/v1/collaboration/tasksets",{
        headers:{Origin:process.argv[2]},
        data:{...human,action:"update",task_set:plan.task_set,expected_revision:2,
          task_plan:{title:"导出计划",tasks:[{key:"api",title:"生成表格",body:"人工修改"}]}}
      });
      assert.equal(updated.status(),200,await updated.text());
      await request({action:"save",source_seq:4},409);
      const conflict=feedback.filter({hasText:/冲突，未保存。副本已保留，请确认/});
      await conflict.waitFor();
      assert.ok(await visible(conflict));
      assert.equal(await visible(draft),false);
      assert.equal(await feedback.count(),2);
      assert.equal(await draft.count(),1);
      assert.deepEqual(errors,[]);
      return;
    }
    const fillRequest=async text=>{
      const source=dialog.getByLabel("启动请求");
      assert.equal(await source.inputValue(),"");
      await source.selectOption({label:text});
      await dialog.getByLabel("代码仓库").fill(process.argv[4]);
    };
    if(process.argv[4]){
      const prepare=draft.getByRole("button",{name:"准备代码协作"});
      await prepare.click();
      await dialog.getByLabel("代码仓库").fill(process.argv[4]);
      await click("生成启动卡");
      await dialog.getByText(/请选择你发出的启动请求/).waitFor();
      await click("关闭任务");
      assert.equal(await page.locator(".collaboration-startup-card").count(),0);
      await send("请启动导出协作");
      await prepare.click();
      await fillRequest("请启动导出协作");
      const submissions=[];
      await page.route("**/v1/collaboration/startup",async route=>{
        submissions.push(route.request().postDataJSON());
        if(submissions.length===2){
          const result=await route.fetch();
          assert.equal(result.status(),200);
        }
        await route.abort();
      },{times:2});
      await dialog.getByRole("button",{name:"生成启动卡"}).evaluate(b=>{b.click();b.click();});
      await dialog.getByText(/启动卡生成结果待核对/).waitFor();
      assert.equal(submissions.length,1);
      assert.ok(await dialog.getByLabel("代码仓库").isDisabled());
      await click("核对并重试原请求");
      await dialog.waitFor({state:"hidden"});
      assert.equal(submissions.length,2);
      assert.deepEqual(submissions[1],submissions[0]);
      await draft.getByRole("button",{name:"查看启动卡"}).click();
      await page.waitForFunction(()=>document.activeElement.textContent==="开始协作");
      await draft.getByRole("button",{name:"查看计划"}).click();
    }else{
      await page.locator("#room-menu-label").click();
      await page.locator("#conversation-open-tasks").click();
      const chooser=page.waitForEvent("filechooser");
      await dialog.getByRole("button",{name:"新增"}).click();
      assert.equal(await dialog.getByText("关联已有任务").count(),0);
      await click("导入 ZIP");
      const zip=execFileSync("zip",["-q","-r","-","README.md","tasks","assets"],{cwd:"../../docs/examples/export"});
      await (await chooser).setFiles({name:"export.zip",mimeType:"application/zip",buffer:zip});
    }
    const rows=dialog.locator("#task-set-list"),graph=dialog.locator("#task-set-topology");
    const listView=dialog.getByRole("radio",{name:"列表"}),graphView=dialog.getByRole("radio",{name:"依赖图"});
    const filter=dialog.getByLabel("筛选任务");
    assert.equal(await filter.inputValue(),"all");
    await filter.selectOption("dependencies");
    if(!process.argv[4]){
      const refreshed=page.waitForResponse(r=>r.url().endsWith("/collaboration/tasksets")&&r.request().postDataJSON().action==="get");
      await click("刷新");await refreshed;
      await page.locator('#task-sets-refresh[aria-busy=false]').waitFor();
      assert.equal(await filter.inputValue(),"dependencies");
    }
    assert.equal(await rows.locator(".collaboration-task").count(),1);
    const verifyRow=rows.getByRole("button",{name:/联调/});
    await verifyRow.click();
    const material=dialog.locator("#task-set-material");
    const ordered=host=>host.evaluate(n=>[...n.children].map(c=>c.querySelector("h4")?.textContent||c.textContent));
    const expected=["任务要求","设计说明","前置任务 · api、ui","验收标准"];
    assert.deepEqual(await ordered(material),expected);
    await page.keyboard.press("Escape");
    assert.ok(await verifyRow.evaluate(n=>document.activeElement===n));
    assert.equal(await filter.inputValue(),"dependencies");
    await listView.press("ArrowRight");
    const verify=graph.getByRole("button",{name:/联调/});
    assert.equal(await verify.getAttribute("aria-pressed"),"true");
    assert.equal(await graph.locator(".collaboration-graph-node[data-dimmed=true]").count(),2);
    await filter.selectOption("all");
    for(const width of [1280,360]){
      await page.setViewportSize({width,height:800});
      await click("放大");
      await verify.hover();
      const position=()=>graph.locator(".collaboration-graph-viewport").evaluate(n=>[n.scrollLeft,n.scrollTop]);
      const before=await position();
      await verify.click();
      await dialog.getByText("前置任务 · api、ui").waitFor();
      await click("返回任务依赖图");
      assert.ok(await verify.evaluate(n=>document.activeElement===n));
      if(width===1280&&!process.argv[4]){
        const composer=page.locator("#message-input");
        await composer.fill("查看依赖时继续讨论");
        await page.locator("#send").click();
        await page.locator("#timeline").getByText("查看依赖时继续讨论",{exact:true}).waitFor();
        assert.equal(await graphView.getAttribute("aria-checked"),"true");
        assert.equal(await graph.locator('[aria-pressed=true]').count(),1);
        assert.equal(await verify.getAttribute("aria-pressed"),"true");
      }
      assert.deepEqual(await position(),before);
      assert.equal(await graph.locator(".collaboration-graph-scale").innerText(),width===1280?"120%":"144%");
      assert.ok(await dialog.locator("#task-sets-body").evaluate(n=>n.scrollWidth<=n.clientWidth+1));
    }
    await verify.click();
    await dialog.locator(".workspace-image-load").click();
    await dialog.locator("img").waitFor();
    await page.waitForFunction(()=>document.querySelector("#task-sets img")?.naturalWidth>0);
    await click("原文");
    await dialog.locator("pre.files-text").filter({hasText:"id: verify"}).waitFor();
    await dialog.getByRole("button",{name:"查看预览"}).press("ArrowLeft");
    await dialog.locator(".workspace-image-load").click();
    await dialog.locator("img").waitFor();
    await dialog.locator(".workspace-image-load").click();
    await page.locator("dialog.message-image-dialog[open] img").waitFor();
    await page.keyboard.press("Escape");
    await page.goBack();
    await material.waitFor();
    assert.equal(await page.evaluate(()=>document.activeElement.textContent),"原文");
    await click("返回任务依赖图");
    assert.equal(await graph.locator(".collaboration-graph-scale").innerText(),"144%");
    await listView.click();
    await click("编辑");
    const readme=dialog.getByLabel("README.md");
    await readme.fill((await readme.inputValue()).replace("导出筛选结果","第二版")+"\n\n[越界链接](../README.md) [缺失文件](assets/absent.png) [本页](#验收标准) [无效锚点](#不存在) [查看验证](tasks/003-verify.md#验收标准)");
    if(process.argv[4]){
      await page.route("**/v1/collaboration/tasksets",async route=>{
        secondRequest=route.request().postDataJSON();
        assert.equal(secondRequest.action,"update");
        assert.equal((await route.fetch()).status(),200);
        await route.abort();
      },{times:1});
    }
    await click("保存草稿");
    await dialog.getByText("第二版",{exact:true}).waitFor();
    assert.equal(await rows.locator('[aria-pressed=true]').count(),0);
    await page.setViewportSize({width:360,height:740});
    assert.ok(await dialog.evaluate(d=>d.scrollWidth<=d.clientWidth));
    readsBySource.length=0;
    await click("更多");await click("查看原文");
    await click("README.md");
    await dialog.locator("pre.files-text").filter({hasText:"第二版"}).waitFor();
    const second=await downloadBytes(dialog.getByRole("button",{name:"下载文件",exact:true}));
    await click("查看预览");
    await click("本页");
    assert.equal(await dialog.locator("#task-sets-error").innerText(),"");
    await click("无效锚点");
    await dialog.locator("#task-sets-error").filter({hasText:"锚点"}).waitFor();
    assert.equal(await dialog.locator(".workspace-file-link").filter({hasText:"越界链接"}).count(),0);
    await click("缺失文件");
    await dialog.locator("#task-sets-error").filter({hasText:"没有此文件"}).waitFor();
    await click("查看验证");
    await dialog.getByText("tasks/003-verify.md · v2").waitFor();
    assert.equal(await dialog.locator("#task-sets-error").innerText(),"");
    assert.equal(await dialog.getByRole("button",{name:"查看源码"}).isVisible(),true);
    await dialog.locator(".workspace-image-load").click();
    await page.waitForFunction(()=>document.querySelector("#task-sets img")?.naturalWidth>0);
    assert.deepEqual(readsBySource.map(r=>r.path),["README.md","assets/absent.png","tasks/003-verify.md","assets/export-flow.png"]);
    const set=readsBySource[0].task_set;
    assert.ok(set&&readsBySource.every(r=>r.room_instance===process.argv[3]&&r.task_set===set&&r.version===2));
    await click("返回上个文档");
    await dialog.getByText("README.md · v2").waitFor();
    assert.equal(await page.evaluate(()=>document.activeElement.textContent),"查看验证");
    await click("返回文件列表");
    await click("返回当前详情");
    await click("更多");
    const version=dialog.getByLabel("定义版本");
    await version.selectOption("1");
    await version.press("Tab");
    assert.equal(await page.evaluate(()=>document.activeElement.textContent),"查看原文");
    await page.keyboard.press("Enter");
    await click("README.md");
    await dialog.locator("pre.files-text").filter({hasText:"导出筛选结果"}).waitFor();
    assert.equal(readsBySource.at(-1).version,1);
    assert.equal(readsBySource.at(-1).task_set,set);
    const first=page.waitForEvent("download");
    await click("下载文件");
    assert.deepEqual(require("node:fs").readFileSync(await (await first).path()),require("node:fs").readFileSync("../../docs/examples/export/README.md"));
    await page.keyboard.press("Escape");
    await dialog.getByText("任务包 · v1").waitFor();
    await click("返回当前详情");
    await click("更多");
    assert.equal(await version.inputValue(),"1");
    await version.selectOption("2");
    const downloading=page.waitForEvent("download");
    await click("导出 ZIP");
    const exported=await (await downloading).path();
    const entry=(file,name)=>execFileSync("unzip",["-p",file,name]);
    const readmeText=entry(exported,"README.md").toString();
    assert.deepEqual(second,entry(exported,"README.md"));
    assert.match(readmeText,/第二版/);
    assert.match(readmeText,/```mermaid/);
    const files=["assets/export-flow.png","tasks/003-verify.md"];
    for(const name of files)assert.deepEqual(entry(exported,name),require("node:fs").readFileSync("../../docs/examples/export/"+name));
    if(process.argv[4]){
      await click("返回会话");
      await draft.getByText(/创建时 v1 · 当前 v2/).waitFor();
      assert.equal(await draft.getByRole("button",{name:/启动卡|准备代码协作/}).count(),0);
      const old=page.locator(".collaboration-startup-card").first();
      const rejected=page.waitForResponse(r=>r.url().endsWith("/startup-confirm"));
      await old.getByRole("button",{name:"开始协作"}).click();
      assert.equal((await rejected).ok(),false);
      await send("启动第二版协作");
      await draft.getByRole("button",{name:"查看计划"}).click();
      await click("准备代码协作");
      await fillRequest("启动第二版协作");
      await click("生成启动卡");
      const card=page.locator(".collaboration-startup-card").filter({hasText:"第二版"});
      await card.waitFor();
      assert.match(await card.innerText(),/内置任务.*第二版.*v2/);
      assert.ok((await card.innerText()).includes(process.argv[4]));
      assert.match(await card.innerText(),/共 3 项任务。由「联调并补端到端测试」负责最终验证/);
      assert.equal(await card.getByLabel("最终集成和验证任务").count(),0);
      for(const width of [360,1280]){
        await page.setViewportSize({width,height:800});
        const final=card.getByRole("group",{name:"最终合入",exact:true});
        const manual=final.getByLabel("手动确认");
        assert.ok(await manual.isChecked());
        await final.getByLabel("自动合入").check();
        assert.ok(!await manual.isChecked());
        await manual.check();
        assert.ok(await card.evaluate(d=>d.scrollWidth<=d.clientWidth+1));
      }
      await card.locator("summary").click();
      const download=page.waitForEvent("download");
      await card.getByRole("button",{name:"下载确认版本"}).click();
      const pinned=await download;
      assert.equal(pinned.suggestedFilename(),"tasks-v2.zip");
      const path=await pinned.path();
      for(const name of ["README.md",...files])assert.deepEqual(entry(path,name),entry(exported,name));
      await card.getByRole("button",{name:"取消",exact:true}).click();
      await card.getByText("已取消协作启动").waitFor();
      await draft.getByRole("button",{name:"查看计划"}).click();
      await click("编辑");
      const unsaved=(await readme.inputValue())+"\n手工未保存";
      await readme.fill(unsaved);
      const reader=await browser.newPage({viewport:{width:1280,height:800}});
      reader.setDefaultTimeout(8000);
      await reader.goto(process.argv[2]);
      await reader.locator(`[data-room-key*='${process.argv[3]}'] .room-choice`).click();
      await reader.locator(".task-set-card").getByRole("button",{name:"查看计划"}).click();
      const panel=reader.locator("#task-sets");
      for(const name of ["更多","查看原文","README.md"])await panel.getByRole("button",{name,exact:true}).click();
      const original=panel.locator("pre.files-text");
      const originalText=await original.innerText();
      const foreign={...secondRequest,action:"get",caller:{kind:"human",id:"other"}};
      delete foreign.files;delete foreign.expected_revision;
      const denied=await page.request.post(process.argv[2]+"/v1/collaboration/tasksets",{data:foreign,headers:{Origin:process.argv[2]}});
      assert.equal(denied.status(),403);
      assert.doesNotMatch(await denied.text(),/第二版|联调|assets/);
      const newer=structuredClone(secondRequest);
      newer.expected_revision=2;
      // Parallel to verification, without changing the two initially ready tasks.
      newer.files.push({name:"tasks/004-audit.md",data:Buffer.from("---\nid: audit\ntitle: 安全审计\ndepends_on: [api]\n---\n检查导出权限。\n").toString("base64")});
      newer.files.find(f=>f.name==="README.md").data=Buffer.from(readmeText+"\n并发修订").toString("base64");
      const updated=await page.request.post(process.argv[2]+"/v1/collaboration/tasksets",{data:newer,headers:{Origin:process.argv[2]}});
      assert.equal(updated.status(),200,await updated.text());
      for(const host of [panel,dialog])await host.getByText(/已发布 v3，当前仍为 v2/).waitFor();
      assert.equal(await original.innerText(),originalText);
      assert.equal(await readme.inputValue(),unsaved);
      await reader.close();
      protect=true;await click("查看新版");protect=false;
      assert.equal(await readme.inputValue(),unsaved);
      await click("保存草稿");
      await dialog.locator("#task-sets-error").getByText(/当前版本 v3/).waitFor();
      assert.equal(await readme.inputValue(),unsaved);
      await click("查看新版");
      await dialog.getByText(/并发修订/).first().waitFor();
      await click("关闭任务");
      await draft.getByText(/创建时 v1 · 当前 v3/).waitFor();
      assert.equal(await draft.count(),1);
      await send("重新启动第三版协作");
      const directory=async()=>{
        await page.locator("#room-menu-label").click();
        await page.locator("#conversation-open-tasks").click();
        await dialog.locator(".task-directory-row").waitFor();
      };
      const item=dialog.getByRole("button",{name:/第二版/});
      await directory();await item.click();await click("准备代码协作");
      await fillRequest("重新启动第三版协作");
      await click("生成启动卡");
      const third=card.filter({hasText:/内置任务.*第二版.*v3/});
      await third.waitFor();
      assert.match(await third.innerText(),/共 4 项任务。各项完成后，TeamX 将汇集成果并做最终验证/);
      assert.equal(await third.getByLabel("最终集成和验证任务").count(),0);
      assert.match(await third.innerText(),/由你确认合入/);
      await draft.getByRole("button",{name:"查看计划"}).click();
      await click("查看启动卡");
      await page.waitForFunction(()=>document.activeElement.textContent==="开始协作");
      const confirming=page.waitForRequest(r=>r.url().endsWith("/startup-confirm"));
      await third.getByRole("button",{name:"开始协作",exact:true}).click();
      const confirmation=(await confirming).postDataJSON();
      assert.equal(confirmation.integration,undefined);
      assert.equal(confirmation.merge_final,false);
      await page.getByText("协作已启动",{exact:true}).first().waitFor({timeout:30000});
      const requests=[];
      const measure=r=>{
        const path=new URL(r.url()).pathname.split("/").pop();
        if(["rooms","tasksets","attention","view","refresh"].includes(path))
          requests.push(r.body().then(b=>[path,b.length]));
      };
      page.on("response",measure);
      await directory();
      await dialog.getByRole("button",{name:"进入协作"}).waitFor();
      assert.equal(await dialog.locator(".task-directory-row").count(),1);
      assert.equal((await Promise.all(requests)).filter(([p])=>p==="view").length,0);
      await item.click();
      await rows.getByRole("button",{name:/联调/}).waitFor();
      for(const width of [360,1280]){
        await page.setViewportSize({width,height:800});
        await graphView.click();
        await verify.click();
        await dialog.getByText(/下一步/).first().waitFor();
        await click("返回任务依赖图");
        await listView.click();
        assert.ok(await dialog.locator("#task-sets-body").evaluate(n=>n.scrollWidth<=n.clientWidth+1));
      }
      assert.equal(await dialog.getByRole("button",{name:"编辑"}).count(),0);
      page.off("response",measure);
      const reads=await Promise.all(requests);
      console.log("directory and selected task bytes",JSON.stringify(reads));
      assert.equal(reads.filter(([p])=>p==="view").length,1);
      assert.equal(reads.filter(([p])=>p==="refresh").length,0);
      assert.ok((await page.locator('.room-choice[aria-current="true"]').evaluate(n=>n.parentElement.dataset.roomKey)).includes(process.argv[3]));
      // The controlled workers finish their first turns while we browse. Compare
      // the two views after both have reached the same stable observation.
      const deadline=Date.now()+8000;
      while(await rows.locator('[data-stage=needs_check]').count()!==2){
        assert.ok(Date.now()<deadline,"workers did not finish their first turns");
        const observed=page.waitForResponse(r=>r.url().endsWith("/v1/collaboration/view"));
        await click("刷新任务状态");
        await observed;
        await rows.getByRole("button",{name:/联调/}).waitFor();
      }
      assert.equal(await filter.inputValue(),"active");
      assert.equal(await filter.locator("option[value=mine],option[value=attention],option[value=questions]").count(),0);
      const {listFacts,graphFacts}=require("./task_panel.cjs");
      const sourceRows=await listFacts(rows);
      const observed=await dialog.getByText(/来源更新时间：/).innerText();
      await filter.selectOption("dependencies");
      await graphView.click();
      const sourceSummary=await dialog.locator("p.quiet").filter({hasText:"任务 0/4 · 待集成验证"}).textContent();
      const source=await graphFacts(graph);
      assert.equal(source.nodes.length,5);
      assert.equal(source.edges.length,5);
      await click("放大");
      await verify.click();
      const refreshed=page.waitForResponse(r=>r.url().endsWith("/v1/collaboration/view"));
      await click("刷新任务状态");
      assert.equal((await refreshed).request().postDataJSON().task_source.room_instance,process.argv[3]);
      await page.waitForFunction(()=>!document.querySelector("#task-sets-body").inert);
      assert.deepEqual(await ordered(material),expected);
      const requirement=await dialog.locator("#task-set-body .files-markdown").innerText();
      await click("返回任务依赖图");
      assert.equal(await filter.inputValue(),"dependencies");
      assert.equal(await graph.locator(".collaboration-graph-scale").innerText(),"120%");
      assert.ok(await verify.evaluate(n=>document.activeElement===n));
      await verify.click();
      await click("原文");
      await dialog.getByText("tasks/003-verify.md · v3").waitFor();
      assert.deepEqual(await downloadBytes(dialog.getByRole("button",{name:"下载文件",exact:true})),entry(exported,"tasks/003-verify.md"));
      await page.keyboard.press("Escape");
      await click("返回任务依赖图");
      await click("关闭任务");
      await draft.getByRole("button",{name:"查看进展"}).click();
      await verify.waitFor();
      await dialog.getByText(/来源更新时间：/).waitFor();
      await click("关闭任务");
      await draft.getByRole("button",{name:"进入协作"}).click();
      await page.waitForFunction(()=>document.querySelector("#conversation-tasks").getAttribute("aria-controls")==="collaboration-page"&&document.querySelector("#task-sets").hidden);
      await page.locator("#conversation-tasks").click();
      const room=page.locator("#collaboration-list"),roomFilter=page.locator("#collaboration-filter");
      await room.locator(".collaboration-graph-node").first().waitFor();
      const roomSummary=await page.locator("#collaboration-summary").textContent();
      assert.match(roomSummary,/^任务 0\/4 · 待集成验证/);
      assert.ok(sourceSummary.endsWith(roomSummary),sourceSummary);
      assert.equal(await roomFilter.inputValue(),"active");
      assert.equal(await room.locator('[aria-pressed=true]').count(),0);
      assert.ok(observed.endsWith(await page.locator("#collaboration-freshness").textContent()),observed);
      await roomFilter.selectOption("dependencies");
      assert.deepEqual(await graphFacts(room),source);
      await page.locator("#collaboration-list-view").click();
      assert.deepEqual(await room.locator(".collaboration-task").evaluateAll(rows=>rows.map(b=>b.dataset.taskKey).sort()),
        source.nodes.filter(n=>n[2]==="false").map(n=>n[0]).sort());
      const roomVerify=room.getByRole("button",{name:/联调/});
      await roomVerify.click();
      assert.deepEqual(await ordered(page.locator("#collaboration-material")),expected);
      assert.equal(await page.locator("#collaboration-page").getByRole("button",{name:/原文|查看原文/}).count(),0);
      assert.equal(await page.locator("#collaboration-requirement").innerText(),requirement);
      await page.locator("#collaboration-back").click();
      assert.ok(await roomVerify.evaluate(n=>document.activeElement===n));
      await roomFilter.selectOption("active");
      assert.deepEqual(await listFacts(room),sourceRows);
      assert.deepEqual(errors,[]);
      return;
    }
    assert.equal(await dialog.getByRole("button",{name:"准备代码协作"}).count(),0);
    await page.setViewportSize({width:1440,height:900});
    // Hold a real v2 read until its namesake is open in the Workspace.
    await click("更多");await click("查看原文");
    await dialog.getByRole("button",{name:"README.md",exact:true}).waitFor();
    const held=page.waitForRequest(r=>r.url().endsWith("/collaboration/tasksets")&&r.postDataJSON().action==="file");
    let release;
    const gate=new Promise(resolve=>release=resolve);
    await page.route("**/v1/collaboration/tasksets",async route=>{
      const response=await route.fetch();
      await gate;
      await route.fulfill({response});
    },{times:1});
    await click("README.md");
    assert.equal((await held).postDataJSON().version,2);
    await page.locator("#task-sets-close").click();
    readsBySource.length=0;
    await page.locator("#room-menu-label").click();
    await page.locator("#conversation-open-files").click();
    const workspace=page.locator("#files-body");
    const rootFile=workspace.locator(".file-entry").getByText("README.md",{exact:true});
    await rootFile.click();
    await workspace.locator("h2").filter({hasText:"验收标准"}).waitFor();
    const late=page.waitForResponse(r=>r.url().endsWith("/collaboration/tasksets"));
    release();
    await (await late).finished();
    await page.locator("#files-source-toggle").click();
    assert.equal(await dialog.locator("#task-sets-body").textContent(),"");
    const original=require("node:fs").readFileSync("../../docs/examples/export/README.md","utf8");
    const local=original.replace("导出筛选结果","Workspace 版本");
    assert.equal(await workspace.locator("pre.files-text").textContent(),local);
    assert.deepEqual(await downloadBytes(page.locator("#files-download")),Buffer.from(local));
    await page.locator("#files-source-toggle").click();
    await workspace.getByRole("button",{name:"联调",exact:true}).click();
    await page.waitForFunction(()=>document.querySelector("#files-body img")?.naturalWidth>0);
    await workspace.locator(".workspace-image-load").click();
    await page.locator("dialog.message-image-dialog[open] img").waitFor();
    await page.keyboard.press("Escape");
    assert.ok(readsBySource.every(r=>r.room_instance===process.argv[3]&&r.root_id&&r.membership_id&&!r.task_set));
    for(const path of ["README.md",...files])assert.ok(readsBySource.some(r=>r.path===path),path);
    await page.locator("#files-back").click();
    await page.locator("#files-path").getByRole("heading",{name:"README.md",exact:true}).waitFor();
    await workspace.locator("h2").filter({hasText:"验收标准"}).waitFor();
    assert.equal(await page.locator("#files-back").isVisible(),false);
    await page.locator("#files-directory").click();
    await rootFile.waitFor();
    await page.locator("#files-close").click();
    await page.locator("#room-menu-label").click();
    await page.locator("#conversation-open-tasks").click();
    await dialog.getByRole("button",{name:/第二版/}).click();
    await rows.getByRole("button",{name:/导出接口/}).click();
    await click("标记完成");
    await dialog.getByText(/已完成 1\/3/).waitFor();
    await graphView.click();
    assert.equal(await graph.locator("svg > path[data-state=satisfied]").count(),1);
    assert.equal(await graph.locator("svg > path[data-state=pending]").count(),1);
    await listView.click();
    await click("返回列表");
    await dialog.getByRole("button",{name:"新增"}).click();
    await click("新建任务集");
    await dialog.getByLabel("任务集名称").fill("并行调研");
    await dialog.getByLabel("任务 1").fill("调查");
    await dialog.getByLabel("工作内容").fill("记录结果");
    await click("添加任务");
    await dialog.getByLabel("任务 2").fill("汇总");
    await dialog.getByLabel("工作内容").last().fill("整合报告");
    await dialog.getByLabel("调查").check();
    await click("保存草稿");
    await rows.getByText("等待 task-1").waitFor();
    await graphView.click();
    await graph.getByRole("button",{name:/调查/}).click();
    await click("取消任务");
    await graph.getByRole("button",{name:/调查.*已取消.*停止调研/}).waitFor();
    assert.equal(await graph.locator("svg > path[data-state=pending]").count(),1);
    await graph.getByRole("button",{name:/汇总.*等待 task-1/}).click();
    assert.equal(await dialog.getByRole("button",{name:"标记完成"}).count(),0);
    await click("返回任务依赖图");
    await listView.click();
    await rows.getByText("等待 task-1").waitFor();
    await rows.getByText("停止调研").waitFor();
    await click("返回列表");
    const item=dialog.getByRole("button",{name:/第二版/});
    await item.click();
    await click("本页");
    assert.equal(await dialog.locator("#task-sets-error").innerText(),"");
    await click("查看验证");
    await dialog.getByText("tasks/003-verify.md · v2").waitFor();
    await click("返回详情");
    await click("返回列表");
    await item.waitFor();
    assert.ok(await item.evaluate(el=>document.activeElement===el));
    await item.click();
    await click("更多");await click("查看原文");
    await click("README.md");
    await click("查看预览");
    await page.route("**/v1/collaboration/tasksets",route=>route.fulfill({status:403,json:{code:"identity",error:"访问已失效"}}),{times:1});
    await click("查看验证");
    await dialog.getByText("访问已失效").waitFor();
    assert.equal(await dialog.locator(".files-markdown,pre.files-text").count(),0);
    await page.keyboard.press("Escape");
    await item.waitFor();
    assert.deepEqual(errors,[]);
  } catch(e) {
    console.error(errors,await dialog.textContent(),await page.locator("body").innerText().then(s=>s.slice(0,350)));
    throw e;
  } finally {await browser.close();}
})().catch(e=>{console.error(e);process.exitCode=1;});
