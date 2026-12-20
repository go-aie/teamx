const {chromium}=require("playwright");
const assert=require("node:assert/strict");
const {execFileSync}=require("node:child_process");

(async()=>{
  const browser=await chromium.launch({headless:true});
  const page=await browser.newPage();
  const dialog=page.locator("#task-sets");
  const click=name=>dialog.getByRole("button",{name,exact:true}).click();
  const errors=[];
  page.on("pageerror",e=>errors.push(e.message));
  page.on("dialog",d=>d.accept(d.type()==="prompt"?"停止调研":undefined));
  page.setDefaultTimeout(8000);
  try {
    await page.goto(process.argv[2]);
    await page.locator(`[data-room-key*='${process.argv[3]}'] .room-choice`).click();
    await page.waitForFunction(()=>!document.querySelector("#message-input").disabled);
    await page.locator("#room-menu-label").click();
    await page.locator("#conversation-open-tasks").click();
    const chooser=page.waitForEvent("filechooser");
    await click("导入 ZIP");
    const zip=execFileSync("zip",["-q","-r","-","README.md","tasks","assets"],{cwd:"../../docs/examples/export"});
    await (await chooser).setFiles({name:"export.zip",mimeType:"application/zip",buffer:zip});
    const rows=dialog.locator("#task-set-list"),graph=dialog.locator("#task-set-topology");
    const listView=dialog.getByRole("radio",{name:"列表"}),graphView=dialog.getByRole("radio",{name:"依赖图"});
    const filter=dialog.getByLabel("筛选任务");
    assert.equal(await filter.inputValue(),"all");
    await filter.selectOption("dependencies");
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
      assert.deepEqual(await position(),before);
      assert.ok(await verify.evaluate(n=>document.activeElement===n));
      assert.equal(await graph.locator(".collaboration-graph-scale").innerText(),width===1280?"120%":"144%");
      assert.ok(await dialog.locator("#task-sets-body").evaluate(n=>n.scrollWidth<=n.clientWidth+1));
    }
    await verify.click();
    await dialog.locator(".workspace-image-load").click();
    await dialog.locator("img").waitFor();
    await page.waitForFunction(()=>document.querySelector("#task-sets img")?.naturalWidth>0);
    await click("返回任务依赖图");
    await listView.click();
    await click("编辑");
    const readme=dialog.getByLabel("README.md");
    await readme.fill((await readme.inputValue()).replace("导出筛选结果","第二版"));
    await click("保存草稿");
    await dialog.getByText("第二版",{exact:true}).waitFor();
    assert.equal(await rows.locator('[aria-pressed=true]').count(),0);
    await page.setViewportSize({width:360,height:740});
    assert.ok(await dialog.evaluate(d=>d.scrollWidth<=d.clientWidth));
    await click("查看原文");
    await click("README.md");
    await dialog.locator("pre.files-text").filter({hasText:"第二版"}).waitFor();
    await click("返回详情");
    const downloading=page.waitForEvent("download");
    await click("导出 ZIP");
    const exported=await (await downloading).path();
    const entry=(file,name)=>execFileSync("unzip",["-p",file,name]);
    const readmeText=entry(exported,"README.md").toString();
    assert.match(readmeText,/第二版/);
    assert.match(readmeText,/```mermaid/);
    const files=["assets/export-flow.png","tasks/003-verify.md"];
    for(const name of files)assert.deepEqual(entry(exported,name),require("node:fs").readFileSync("../../docs/examples/export/"+name));
    if(process.argv[4]){
      await click("准备代码协作");
      await dialog.getByLabel("代码仓库").fill(process.argv[4]);
      await click("生成启动卡");
      const card=page.locator(".collaboration-startup-card");
      await card.waitFor();
      assert.match(await card.innerText(),/内置任务.*第二版.*v2/);
      assert.ok((await card.innerText()).includes(process.argv[4]));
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
      await page.locator("#message-input").fill("重新启动第二版协作");
      await page.locator("#send").click();
      await page.getByText("重新启动第二版协作",{exact:true}).first().waitFor();
      const directory=async()=>{
        await page.locator("#room-menu-label").click();
        await page.locator("#conversation-open-tasks").click();
        await dialog.locator(".task-directory-row").waitFor();
      };
      const item=dialog.getByRole("button",{name:/第二版/});
      await directory();await item.click();await click("准备代码协作");
      await dialog.getByLabel("代码仓库").fill(process.argv[4]);
      await click("生成启动卡");
      await card.getByRole("button",{name:"开始协作",exact:true}).click();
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
        await click("刷新");
        await observed;
        await rows.getByRole("button",{name:/联调/}).waitFor();
      }
      assert.equal(await filter.inputValue(),"active");
      assert.equal(await filter.locator("option[value=mine],option[value=attention],option[value=questions]").count(),0);
      const scope=host=>host.evaluate(n=>({
        nodes:[...n.querySelectorAll(".collaboration-graph-node")].map(b=>[b.dataset.taskKey,b.dataset.stage,b.dataset.dimmed]),
        edges:[...n.querySelectorAll("path[data-from]")].map(b=>[b.dataset.from,b.dataset.to,b.dataset.state])
      }));
      await filter.selectOption("dependencies");
      await graphView.click();
      const sourceSummary=await dialog.locator("p.quiet").filter({hasText:"已完成 0/3"}).textContent();
      const source=await scope(graph);
      assert.equal(source.nodes.length,3);
      assert.equal(source.edges.length,2);
      await click("放大");
      await verify.click();
      const refreshed=page.waitForResponse(r=>r.url().endsWith("/v1/collaboration/view"));
      await click("刷新");
      assert.equal((await refreshed).request().postDataJSON().task_source.room_instance,process.argv[3]);
      await page.waitForFunction(()=>!document.querySelector("#task-sets-body").inert);
      assert.deepEqual(await ordered(material),expected);
      const requirement=await dialog.locator("#task-set-body .files-markdown").innerText();
      await click("返回任务依赖图");
      assert.equal(await filter.inputValue(),"dependencies");
      assert.equal(await graph.locator(".collaboration-graph-scale").innerText(),"120%");
      assert.ok(await verify.evaluate(n=>document.activeElement===n));
      await click("返回列表");await click("进入协作");
      await page.waitForFunction(()=>document.querySelector("#collaboration-open").getAttribute("aria-controls")==="collaboration-page"&&!document.querySelector("#task-sets").open);
      await page.locator("#collaboration-open").click();
      const room=page.locator("#collaboration-list"),roomFilter=page.locator("#collaboration-filter");
      await room.locator(".collaboration-graph-node").first().waitFor();
      const roomSummary=await page.locator("#collaboration-summary").textContent();
      assert.match(roomSummary,/^已完成 0\/3/);
      assert.ok(sourceSummary.endsWith(roomSummary),sourceSummary);
      assert.equal(await roomFilter.inputValue(),"active");
      assert.equal(await room.locator('[aria-pressed=true]').count(),0);
      await roomFilter.selectOption("dependencies");
      assert.deepEqual(await scope(room),source);
      await page.locator("#collaboration-list-view").click();
      assert.deepEqual(await room.locator(".collaboration-task").evaluateAll(rows=>rows.map(b=>b.dataset.taskKey).sort()),
        source.nodes.filter(n=>n[2]==="false").map(n=>n[0]).sort());
      const roomVerify=room.getByRole("button",{name:/联调/});
      await roomVerify.click();
      assert.deepEqual(await ordered(page.locator("#collaboration-material")),expected);
      assert.equal(await page.locator("#collaboration-requirement").innerText(),requirement);
      await page.locator("#collaboration-back").click();
      assert.ok(await roomVerify.evaluate(n=>document.activeElement===n));
      assert.deepEqual(errors,[]);
      return;
    }
    assert.equal(await dialog.getByRole("button",{name:"准备代码协作"}).count(),0);
    await rows.getByRole("button",{name:/导出接口/}).click();
    await click("标记完成");
    await dialog.getByText(/已完成 1\/3/).waitFor();
    await graphView.click();
    assert.equal(await graph.locator("svg > path[data-state=satisfied]").count(),1);
    assert.equal(await graph.locator("svg > path[data-state=pending]").count(),1);
    await listView.click();
    await click("返回列表");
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
    assert.deepEqual(errors,[]);
  } catch(e) {
    console.error(errors,await dialog.textContent(),await page.locator("body").innerText().then(s=>s.slice(0,350)));
    throw e;
  } finally {await browser.close();}
})().catch(e=>{console.error(e);process.exitCode=1;});
