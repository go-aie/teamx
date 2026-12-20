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
  page.on("dialog",d=>d.accept());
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
    await dialog.locator("summary").filter({hasText:"联调"}).click();
    await dialog.locator(".workspace-image-load").click();
    await dialog.locator("img").waitFor();
    await page.waitForFunction(()=>document.querySelector("#task-sets img")?.naturalWidth>0);
    await click("编辑");
    const readme=dialog.getByLabel("README.md");
    await readme.fill((await readme.inputValue()).replace("导出筛选结果","第二版"));
    await click("保存草稿");
    await dialog.getByText("第二版",{exact:true}).waitFor();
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
      assert.deepEqual(errors,[]);
      return;
    }
    assert.equal(await dialog.getByRole("button",{name:"准备代码协作"}).count(),0);
    await dialog.locator("summary").filter({hasText:"导出接口"}).click();
    await click("标记完成");
    await dialog.getByText(/已完成 1\/3/).waitFor();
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
    await dialog.getByText(/等待 task-1/).waitFor();
    assert.deepEqual(errors,[]);
  } catch(e) {
    console.error(errors,await dialog.textContent(),await page.locator("body").innerText().then(s=>s.slice(0,350)));
    throw e;
  } finally {await browser.close();}
})().catch(e=>{console.error(e);process.exitCode=1;});
