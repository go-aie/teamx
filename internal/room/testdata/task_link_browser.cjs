const {chromium}=require("playwright");
const assert=require("node:assert/strict");

(async()=>{
  const [endpoint,instance,url]=process.argv.slice(2),browser=await chromium.launch();
  const page=await browser.newPage({viewport:{width:390,height:844}});
  const dialog=page.locator("#task-sets"),errors=[],calls=[];
  const click=name=>dialog.getByRole("button",{name,exact:true}).click();
  page.on("pageerror",e=>errors.push(e.message));
  page.on("request",r=>{if(r.url().includes("/v1/collaboration/"))calls.push(r.url().split("/").at(-1));});
  page.setDefaultTimeout(8000);
  try{
    // Only the second option is synthetic. The selected account and every
    // preview still go through the Room and its controlled platform transport.
    let account;
    await page.route("**/v1/collaboration/task-link-options",async route=>{
      const response=await route.fetch(),json=await response.json();
      account=json.accounts[0];
      json.accounts.push({...account,id:"other",name:"Other account"});
      await route.fulfill({response,json});
    });
    await page.goto(endpoint);
    await page.locator(`[data-room-key*='${instance}'] .room-choice`).click();
    await page.waitForFunction(()=>!document.querySelector("#message-input").disabled);
    await page.locator("#room-menu-label").click();
    await page.locator("#conversation-open-tasks").click();
    await dialog.getByText("＋ 新增").click();
    await click("关联已有任务");
    assert(!calls.includes("task-link-preview"));
    const input=dialog.getByLabel("任务链接");
    const wrong=url.replace("scion.invalid","other.invalid");
    await input.fill(wrong);await click("查看任务范围");
    await dialog.getByText("请选择读取任务的账号。").waitFor();
    assert(!calls.includes("task-link-preview"));
    const select=dialog.getByLabel("来源账号");
    await select.selectOption(account.id);await click("查看任务范围");
    await dialog.getByText(/任务链接与所选连接不匹配/).waitFor();
    assert.equal(await input.inputValue(),wrong);
    assert.equal(await select.inputValue(),account.id);
    await input.fill(url);await click("查看任务范围");
    await dialog.getByText(/只读预览/).waitFor();
    assert.equal(await dialog.getByText(/平台已关闭 0 项/).count(),1);
    assert.equal(await dialog.getByRole("link",{name:/查看原任务/}).getAttribute("href"),url);
    assert.equal(await dialog.locator(".collaboration-task").count(),1);
    await dialog.locator(".collaboration-task").click();
    await click("返回任务列表");
    assert.equal(await dialog.getByLabel("筛选任务").isVisible(),false);
    await dialog.getByRole("radio",{name:"依赖图"}).click();
    await dialog.getByRole("button",{name:/Fixture task.*open.*other\/repo/}).click();
    await dialog.locator("#task-set-body").getByText("Synthetic task body").waitFor();
    assert.match(await dialog.innerText(),/前置任务.*other\/repo/);
    assert.doesNotMatch(await dialog.innerText(),/执行者|待同步|验收通过|进入协作/);
    assert.match(await dialog.getByRole("link",{name:/查看原任务/}).getAttribute("href"),/issues\/2$/);
    await click("返回任务依赖图");await click("取消");
    await dialog.getByText("＋ 新增").waitFor();
    assert.equal(await dialog.locator(".task-directory-row").count(),0);
    assert.deepEqual(errors,[]);
  }catch(e){console.error(await page.locator("body").innerText(),errors,calls);throw e;}
  finally{await browser.close();}
})();
