const {chromium} = require("playwright");
const assert = require("node:assert/strict");

async function visit(browser, site, external) {
  const {url:base,space,name,value} = site;
  const options = {ignoreHTTPSErrors:true, viewport:external ? {width:390,height:844} : {width:1280,height:800},
    hasTouch:external, isMobile:external, colorScheme:external ? "dark" : "light"};
  const owner = await browser.newPage({...options,permissions:["clipboard-read","clipboard-write"]});
  const visitor = await browser.newContext(options);
  const page = await visitor.newPage();
  const errors = [], unexpected = [], writes = [];
  for (const p of [owner,page]) {
    p.setDefaultTimeout(8000);
    p.on("pageerror", e => errors.push(e.message));
    p.on("response", r => {
      const url = new URL(r.url());
      if (url.pathname.startsWith("/ui/") && !r.ok()) errors.push(url.pathname);
    });
  }
  await owner.context().addCookies([{url:base,name,value,secure:true,httpOnly:true,sameSite:"Lax"}]);
  owner.on("request",r => {
    if (r.url().endsWith("/rooms/share/apply")) writes.push(r.postDataJSON());
  });
  const click = id => owner.locator("#" + id).click();
  const listShare = async room => {
    const row = owner.locator(".room-entry").filter({hasText:room});
    if (external) await row.locator(".room-choice").press("Shift+F10");
    else {
      await row.hover();
      await row.locator(".room-more").click();
    }
    await click("room-action-share");
  };
  await owner.goto(base + "/s/" + space + "/");
  await owner.locator(".room-choice").filter({hasText:"复核讨论"}).click();
  await owner.locator("#room-name").filter({hasText:"复核讨论"}).waitFor();
  // Compare the same message in all three surfaces, including the actual SVG
  // and computed geometry. The read-only row has no reply or member controls.
  const messageStyle = async (view, list) => view.locator(list + " .message").filter({hasText:"Word"}).last().evaluate(row => {
    const avatar = row.querySelector(".avatar"), box = avatar.getBoundingClientRect();
    const author = row.querySelector(".author").getBoundingClientRect();
    const bubble = row.querySelector(".message-content").getBoundingClientRect();
    const link = row.querySelector("button.workspace-file-link,button.shared-file-link");
    return {shape:avatar.querySelector("svg path").getAttribute("d"), tone:avatar.dataset.avatarTone,
      size:avatar.querySelector("svg").getBoundingClientRect().width, name:author.y + author.height/2 - box.y,
      gap:bubble.x - box.right, top:bubble.y - box.y, font:getComputedStyle(link).fontSize,
      time:getComputedStyle(row.querySelector("time")).opacity};
  });
  const originalStyle = await messageStyle(owner,"#messages");
  assert.equal(originalStyle.tone,"sky");
  await owner.locator("#messages button.workspace-file-link").filter({hasText:"Word"}).click();
  const workspacePanel = owner.locator("#files-page");
  const liveDownload = workspacePanel.locator("#files-body").getByRole("link",{name:"下载文件"});
  await liveDownload.waitFor();
  assert.equal(await workspacePanel.locator("h2").innerText(),"月度任务单.docx");
  const metadata = await workspacePanel.locator(".panel-toolbar .quiet").innerText();
  assert.match(metadata, /^[\d.]+ (?:B|KiB) · 修改于 /);
  assert.ok(!await workspacePanel.locator(".panel-toolbar").getByRole("link",{name:"下载文件"}).isVisible());
  assert.ok(!await workspacePanel.getByRole("button",{name:"展开"}).isVisible());
  assert.ok(await workspacePanel.getByRole("button",{name:"刷新"}).isVisible());
  const workspaceDownload = owner.waitForEvent("download");
  await liveDownload.click();
  await click(external ? "files-back" : "files-close");
  await owner.locator("#message-input").fill("保留草稿");
  const originalTop = await owner.locator("#timeline").evaluate(el => {
    el.scrollTop = Math.max(0,el.scrollHeight - el.clientHeight - 500);
    return el.scrollTop;
  });
  await click("room-menu-label");
  await click("conversation-open-share");
  await owner.locator("#share-preview .message").first().waitFor();
  await click("share-cancel");
  await owner.locator("#share-dialog").waitFor({state:"hidden"});
  assert.equal(await owner.locator("#message-input").inputValue(),"保留草稿");
  assert.equal(await owner.locator("#timeline").evaluate(el => el.scrollTop),originalTop);
  assert.equal(writes.length,0);
  await owner.locator("#timeline").evaluate(el => el.scrollTop = el.scrollHeight);
  await click("room-menu-label");
  await owner.keyboard.press("End");
  assert.equal(await owner.evaluate(() => document.activeElement.id),"conversation-open-share");
  assert.equal(await owner.locator("#conversation-open-share").innerText(),"分享");
  await click("conversation-open-share");
  await owner.locator("#share-preview .message").first().waitFor();
  assert.equal(await owner.locator("#share-title").innerText(),"选择分享内容 · 复核讨论");
  assert.equal(await owner.locator("#share-preview .reader-header").getByText("复核讨论",{exact:true}).count(),0);
  assert.equal(await owner.locator("#share-days").inputValue(),"7");
  assert.equal(await owner.locator("#share-mode").isVisible(),false);
  if (external) {
    await owner.setViewportSize({width:844,height:390});
    assert.ok(await owner.locator("#share-apply").evaluate(el => el.getBoundingClientRect().bottom <= innerHeight));
    assert.ok(await owner.locator("#share-dialog").evaluate(el => el.scrollHeight <= el.clientHeight));
    await owner.setViewportSize(options.viewport);
  } else {
    await owner.locator("#share-preview .history-load").click();
    await owner.locator('#share-preview [data-number="1"]').waitFor();
  }
  const closeFile = view => view.locator(".shared-file").getByRole("button",{name:external ? "返回" : "关闭文件"}).click();
  const all = owner.locator("#share-all");
  const files = owner.locator("#share-include-files");
  const fileRow = suffix => owner.locator("#share-file-list > div").filter({hasText:suffix});
  const selectFile = async suffix => {
    await files.waitFor();
    if (!await files.isChecked()) await files.check();
    const row = fileRow(suffix);
    await row.locator("input").check();
    await row.locator("button").waitFor();
  };
  assert.ok(await all.isChecked());
  assert.ok(!await files.isChecked());
  await files.check();
  const wordBox = fileRow(".docx").locator("input");
  await wordBox.waitFor();
  if (external) assert.ok(await owner.locator("#share-preview .timeline").evaluate(el =>
    el.scrollHeight - el.clientHeight - el.scrollTop <= 1));
  const wordPosition = await wordBox.boundingBox();
  await selectFile(".docx");
  assert.deepEqual(await wordBox.boundingBox(),wordPosition);
  // Hold a second check across deselect-all. Already verified links stay in
  // place, but neither preview nor publication may reuse the previous check.
  const checking = owner.waitForEvent("request", r => r.url().endsWith("/rooms/share/preview"));
  const hold = Promise.withResolvers();
  await owner.route("**/v1/rooms/share/preview", async route => {
    await hold.promise;
    await route.continue();
  }, {times:1});
  await fileRow(".md").locator("input").check();
  await checking;
  assert.deepEqual(await wordBox.boundingBox(),wordPosition);
  assert.ok(await fileRow(".docx").locator("button").isDisabled());
  assert.ok(await owner.locator("#share-apply").isDisabled());
  await all.uncheck();
  hold.resolve();
  assert.ok(!await files.isChecked() && await files.isDisabled());
  assert.equal(await owner.locator("#share-file-list input").count(),0);
  assert.equal(await owner.locator("#share-file-note").textContent(),"");
  assert.equal(await owner.locator("#share-preview .shared-file-link").count(),0);
  assert.ok(await owner.locator("#share-apply").isDisabled());
  await all.check();
  assert.ok(await files.isEnabled() && !await files.isChecked());
  const omitted = owner.locator('#share-preview [data-number="3"] .share-message');
  if (!external) {
    const reply = owner.locator('#share-preview [data-number="4"]');
    assert.match(await reply.locator("button.message-reference").innerText(),/讨论记录 2/);
    await omitted.uncheck();
    assert.equal(await reply.locator(".excluded-reply").innerText(),"引用内容未分享");
    assert.ok(!await reply.locator("button.message-reference").isVisible());
    assert.ok(await all.evaluate(el => el.indeterminate));
    assert.equal(await owner.locator("#share-count").innerText(),"已选 52 条");
  }
  await selectFile(".docx");
  if (external) {
    await owner.setViewportSize({width:844,height:390});
    const rect = selector => owner.locator(selector).boundingBox();
    const [timeline,files,actions] = await Promise.all(["#share-preview .timeline","#share-files","#share-options"].map(rect));
    assert.ok(timeline.height > 0 && timeline.x + timeline.width <= files.x);
    assert.ok(files.y + files.height <= actions.y && actions.y + actions.height <= 390);
    assert.ok(await owner.locator("#share-preview .reader-header").evaluate(el => el.scrollHeight <= el.clientHeight));
    await owner.setViewportSize(options.viewport);
  }
  assert.equal(await owner.locator("#share-file-list input").count(),3);
  assert.equal(await owner.locator("#share-preview .shared-file-link").count(),1);
  assert.deepEqual(await messageStyle(owner,"#share-preview"),originalStyle);
  await owner.locator("#share-file-list").getByText("下载核对").click();
  const original = owner.waitForEvent("download");
  await owner.locator(".shared-file").getByRole("link",{name:"下载文件"}).click();
  const readDownload = async item => require("node:fs/promises").readFile(await item.path());
  const confirmed = await readDownload(await original);
  assert.deepEqual(await readDownload(await workspaceDownload), confirmed);
  await closeFile(owner);
  await click("share-apply");
  assert.match(await owner.locator("#share-confirm").innerText(),/链接可转发.*登录本站.*无法收回/s);
  assert.equal(await owner.locator("#share-changes").textContent(),"");
  const expiry = await owner.locator("#share-expiry").textContent();
  await owner.locator("#share-days").selectOption("1");
  assert.match(expiry, /预计 .* 到期/);
  assert.notEqual(await owner.locator("#share-expiry").textContent(),expiry);
  assert.match(await owner.locator("#share-file-warning").innerText(), /批注和修订记录.*无法收回/s);
  await click("share-create");
  await owner.locator("#share-copy").waitFor();
  assert.equal(await owner.locator("#share-title").innerText(),"分享链接已创建 · 复核讨论");
  assert.equal(await owner.locator("#share-state").isVisible(),false);
  assert.equal(await owner.locator("#share-stop").isVisible(),false);
  await owner.locator("#share-details summary").click();
  assert.equal(await owner.locator("#share-range").innerText(),external ? "全部可分享消息和 1 份文件" : "52 条消息和 1 份文件");
  assert.match(await owner.locator("#share-cutoff").innerText(),/^\d{4}\/\d{2}\/\d{2} \d\d:\d\d$/);
  assert.match(await owner.locator("#share-delivered").innerText(),/月度任务单.docx.*修改于/s);
  assert.match(await owner.locator("#share-end").innerText(),/ \d\d:\d\d$/);
  const link = await owner.locator("#share-link").inputValue();
  let fragment = new URL(link).hash.slice(1);
  assert.ok(link.startsWith(base + "/share#v1." + space + "."));
  assert.equal(writes[0].valid_days,1);
  await owner.getByText(/已复制/).waitFor();
  if (external) await owner.evaluate(() => Object.defineProperty(navigator,"clipboard",{value:undefined}));
  await click("share-copy");
  await owner.getByText(external ? /手动复制选中/ : /已复制/).waitFor();
  if (!external) assert.ok(await owner.evaluate(url => navigator.clipboard.readText().then(text=>text===url),link));
  await owner.locator("#share-header button").click();
  // The browser dispatches the dialog close event asynchronously.
  await owner.waitForFunction(() => !document.querySelector("#share-dialog").open &&
    !document.querySelector("#share-link").value && !document.querySelector("#share-open").hasAttribute("href"));

  let reading = true;
  // Leave a second tab at the login prompt while the reader signs in. Its
  // pending link will be replaced before this tab resumes the same session.
  const waiting = await visitor.newPage();
  waiting.setDefaultTimeout(8000);
  visitor.on("request", r => {
    const url = new URL(r.url());
    if (url.hostname === "images.invalid" || url.pathname.includes("workspace/files")) unexpected.push(url.pathname);
    const share = url.pathname.startsWith("/v1/share/");
    if (r.url().includes(fragment) || r.postData()?.includes(fragment) ||
        r.headers()["x-teamx-share"] !== (share ? fragment : undefined)) errors.push("unexpected credential transport");
    if (reading && url.protocol !== "blob:" && url.origin === base && !/^\/(?:share$|access$|v1\/(?:access\/(?:session|method|login|sso\/(?:login|callback))|share\/(?:messages|check|tasks|files))$|ui\/)/.test(url.pathname)) unexpected.push(url.pathname);
  });
  if (external) await page.route("https://opencsg.example/**", route => {
    const params = new URL(route.request().url()).searchParams;
    const url = new URL(params.get("redirect_uri"));
    assert.equal(url.search, "");
    assert.equal(params.has("return_to"), false);
    url.searchParams.set("state",params.get("state"));
    url.searchParams.set("code","reader");
    return route.fulfill({status:303,headers:{location:url.href}});
  });
  await waiting.goto(link);
  await waiting.locator(external ? "#sso-login-submit" : "#token").waitFor();
  if (!external) await page.clock.install();
  const landing = await page.goto(link);
  assert.equal(landing.status(),200);
  assert.deepEqual(errors,[]);
  await page.waitForURL(base + "/access?return_to=share");
  if (external) {
    // A personal SSO attempt in another tab must keep its own target.
    const ordinary = await visitor.newPage();
    ordinary.setDefaultTimeout(8000);
    await ordinary.route("https://opencsg.example/**",route => route.fulfill({contentType:"text/html",body:"Login"}));
    await ordinary.goto(base + "/access");
    await ordinary.locator("#sso-login-submit").click();
    await ordinary.waitForURL("https://opencsg.example/**");
    await page.locator("#sso-login-submit").click();
    await ordinary.close();
  } else {
    await page.locator("#token").fill(process.env.TEAMX_TEST_ACCOUNT);
    await page.locator("#login-submit").click();
  }
  const last = page.getByText(external ? "讨论记录 1" : "讨论记录 51",{exact:true});
  await last.waitFor();
  assert.ok(page.url() === link);
  assert.equal(await page.evaluate(() => Object.values(sessionStorage).some(v => v.includes(location.hash.slice(1)))),false);
  assert.equal(await page.locator("textarea,input,form").count(),0);
  if (!external) {
    await page.locator(".history-load").click();
    await page.getByText("讨论记录 1",{exact:true}).waitFor();
    assert.equal(await page.getByText("讨论记录 2",{exact:true}).count(),0);
    assert.equal(await page.locator('[data-number="3"] .message-reference').innerText(),"引用内容未分享");
    assert.equal(await page.locator(".message").count(),52);
  }
  assert.deepEqual(await messageStyle(page,".reader-messages"),originalStyle);
  const word = page.getByRole("button",{name:"Word"});
  assert.equal(await page.locator(".shared-file-link").count(),1);
  assert.match(await page.locator(".reader-messages").innerText(), /文件未分享/);
  assert.ok(!await page.locator(".reader-messages").evaluate(el=>el.innerHTML.includes("private/")));
  await word.click();
  const panel = page.locator(".shared-file");
  await panel.getByRole("heading",{name:"月度任务单.docx",exact:true}).waitFor();
  assert.equal(await panel.locator(".panel-toolbar .quiet").innerText(),metadata);
  assert.ok(!await panel.getByRole("button",{name:"刷新"}).isVisible());
  assert.ok(!await panel.getByRole("button",{name:"展开"}).isVisible());
  const download = page.waitForEvent("download");
  await panel.locator("article").getByRole("link",{name:"下载文件"}).click();
  const saved = await download;
  assert.equal(saved.suggestedFilename(),"月度任务单.docx");
  assert.deepEqual(await readDownload(saved),confirmed);
  await closeFile(page);
  await page.goto(base + "/access?return_to=share");
  await page.getByText(/请重新打开原分享链接/).waitFor();
  if (!external) {
    // A session that still cannot read after returning must stop at a manual
    // recovery action. A third automatic attempt would silently skip it.
    await page.route("**/v1/share/messages", route => route.fulfill({status:401,json:{code:"login_required"}}), {times:2});
    await page.goto(link);
    await page.getByRole("button",{name:"登录后查看"}).click();
  } else await page.goto(link);
  await last.waitFor();
  await click("room-menu-label");
  assert.equal(await owner.locator("#conversation-open-share").innerText(),"分享");
  assert.ok(await owner.locator("#share-status").isHidden());
  await click("conversation-open-share");
  await owner.locator("#share-copy").waitFor();
  assert.ok(await owner.locator("#share-link").inputValue() === link);
  assert.equal(writes.length,1);
  await click("share-replace");
  await owner.getByText(/原链接立即失效/).waitFor();
  if (!external) await owner.locator("#share-count").filter({hasText:"已选 52 条"}).waitFor();
  await owner.locator("#share-preview .message").first().waitFor();
  await click("share-apply");
  assert.match(await owner.locator("#share-changes").innerText(), /原链接将立即失效.*移除.*月度任务单.docx/s);
  await owner.locator("#share-confirm-header button").click();
  assert.equal(writes.length,1);
  await selectFile(".docx");
  // Lose just the receipt after the browser makes the real, authenticated
  // write. Reconcile the receipt without repeating the write.
  await owner.evaluate(() => {
    const json = Response.prototype.json;
    Response.prototype.json = async function() {
      if (!this.url.endsWith("/rooms/share/apply")) return json.call(this);
      Response.prototype.json = json;
      await this.body.cancel();
      throw new TypeError("receipt lost");
    };
  });
  const receipt = owner.waitForResponse(r => r.url().endsWith("/rooms/share/apply"));
  await click("share-apply");
  await click("share-create");
  assert.equal((await receipt).status(),200);
  await owner.getByText(/已确认分享生效/).waitFor();
  assert.ok(await owner.locator("#share-link").inputValue());
  assert.equal(writes.length,2);
  if (external) await page.evaluate(() => document.dispatchEvent(new Event("visibilitychange")));
  else await page.clock.fastForward(30000);
  await page.getByText(/此分享已不可用/).waitFor();
  assert.equal(await page.locator(".message").count(),0);
  await waiting.reload();
  await waiting.getByText(/此分享已不可用/).waitFor();
  assert.ok(waiting.url() === link);
  await waiting.close();
  await click("share-replace");
  await selectFile(".docx");
  await selectFile(".md");
  await owner.locator("#share-file-list").getByText("预览",{exact:true}).click();
  await owner.locator(".shared-file h1").filter({hasText:"已核对版本"}).waitFor();
  await closeFile(owner);
  await selectFile(".png");
  assert.doesNotMatch(await owner.locator("#share-file-note").textContent(),/未选的文件/);
  await click("share-apply");
  await click("share-create");
  await owner.locator("#share-copy").waitFor();
  const latest = await owner.locator("#share-link").inputValue();
  assert.ok(latest !== link);
  fragment = new URL(latest).hash.slice(1);
  await page.goto(latest);
  await last.waitFor();
  if (!external) await page.locator(".history-load").click();
  await page.locator('[data-number="1"] .shared-file-link').waitFor();
  const workspaceBar = await owner.locator("#room-header").boundingBox();
  const reports = page.getByRole("button",{name:"月度任务单"});
  assert.equal(await reports.count(),2);
  for (const report of await reports.all()) {
    await report.click();
    await panel.locator("h1").filter({hasText:"已核对版本"}).waitFor();
    assert.equal(await panel.locator("img,iframe,a:not([download])").count(),0);
    assert.equal(await panel.evaluate(el=>el.matches(":modal")),external);
    if (external) {
      await panel.evaluate(el=>Promise.all(el.getAnimations().map(animation=>animation.finished)));
      assert.ok(await panel.evaluate(el=>Math.abs(el.getBoundingClientRect().left)<1 && Math.abs(el.clientWidth-innerWidth)<2));
    }
    const fileTitle = await panel.locator("h2").boundingBox();
    const backButton = await panel.getByRole("button",{name:external ? "返回" : "关闭文件"}).boundingBox();
    if (external) assert.ok(backButton.x + backButton.width <= fileTitle.x);
    else assert.ok(fileTitle.x + fileTitle.width <= backButton.x);
    const source = panel.getByRole("button",{name:"查看源码"});
    assert.ok((await source.boundingBox()).y >= workspaceBar.height);
    await source.click();
    assert.match(await panel.locator("pre").innerText(), /# 已核对版本/);
    await panel.getByRole("button",{name:"查看预览"}).click();
    if (!external) {
      for (const width of [850,options.viewport.width]) {
        await page.setViewportSize({...options.viewport,width});
        const [left,right] = await page.locator(".reader-header,.shared-file > header").evaluateAll(headers =>
          headers.map(el => [el.firstElementChild.getBoundingClientRect().height, el.getBoundingClientRect().bottom]));
        assert.deepEqual(left,right,"split headers at " + width);
        assert.equal(left[0],workspaceBar.height);
      }
      await panel.getByRole("button",{name:"展开"}).click();
      await panel.getByRole("button",{name:"还原"}).click();
    }
    await page.goBack();
    await panel.waitFor({state:"detached"});
  }
  await page.getByRole("button",{name:"图表"}).click();
  const zoom = panel.locator(".shared-file-zoom");
  await zoom.click();
  assert.ok(await zoom.evaluate(el=>el.classList.contains("original") && el.firstChild.naturalWidth===256));
  await closeFile(page);
  assert.deepEqual(unexpected,[]);
  await owner.locator("#share-header button").click();
  if (external) await click("mobile-back-to-rooms");
  const publish = async path => assert.equal((await fetch(site.control + path,{method:"POST"})).status,204);
  await publish("/initial");
  await listShare("导出协作");
  const include = owner.locator("#share-tasks");
  const previewTasks = owner.locator("#share-preview .shared-tasks-trigger");
  await previewTasks.waitFor();
  assert.ok(await include.isChecked());
  await include.uncheck();
  if (external) {
    await owner.getByText(/当前没有可分享的消息/).waitFor();
    assert.ok(await owner.locator("#share-apply").isDisabled());
  } else {
    await owner.getByText(/仅分享选中的消息/).waitFor();
    assert.equal(await previewTasks.count(),0);
  }
  await include.check();
  await previewTasks.click();
  await owner.locator("#shared-task-2").click();
  await owner.locator(".shared-detail").filter({hasText:"空月份也要包含表头"}).waitFor();
  await owner.locator(".shared-tasks [aria-label='关闭任务面板']").click();
  const issueTasks = async replacing => {
    if (!external) await selectFile(".md");
    await click("share-apply");
    if (replacing) assert.match(await owner.locator("#share-changes").innerText(),/原链接将立即失效/);
    await click("share-create");
    await owner.locator("#share-copy").waitFor();
    assert.ok(writes.at(-1).boundary.task_digest && writes.at(-1).include_tasks && !writes.at(-1).tasks);
    const link = await owner.locator("#share-link").inputValue();
    fragment = new URL(link).hash.slice(1);
    await page.goto(link);
    await page.locator(".shared-tasks-trigger").click();
    await page.locator("#shared-task-3").waitFor();
  };
  let taskRequests = 0;
  page.on("request", r => { if (r.url().includes("/v1/share/tasks")) taskRequests++; });
  await issueTasks(false);
  await publish("/review");
  await page.getByLabel("筛选任务").selectOption("hasBlockers");
  await page.locator("#shared-task-3").click();
  await page.locator("#shared-before-2").click();
  const detail = page.locator(".shared-detail");
  assert.match(await detail.innerText(), /生成报表/);
  await page.goBack();
  await detail.filter({hasText:"检查导出结果"}).waitFor();
  await page.locator(".shared-tasks [aria-label='关闭任务面板']").click();
  await page.locator(".shared-tasks-trigger").click();
  await page.locator("#shared-before-2").click();
  assert.doesNotMatch(await detail.innerText(), /评审待确认/);
  assert.equal(taskRequests,1);
  if (!external) {
    await page.locator(".shared-file-link").click();
    await panel.locator("h1").waitFor();
    await page.locator(".shared-tasks-trigger").click();
    await panel.waitFor({state:"detached"});
    assert.match(await detail.innerText(), /生成报表/);
  }
  await owner.locator("#share-details summary").click();
  await click("share-replace");
  await previewTasks.waitFor();
  assert.ok(await include.isChecked());
  await owner.locator("#share-mode").selectOption("live");
  await owner.getByText(/新增任务和文字修改不会分享/).waitFor();
  await issueTasks(true);
  await page.getByRole("radio",{name:"依赖图"}).click();
  await page.locator("#graph-shared-task-2-open").click();
  await detail.filter({hasText:"评审待确认"}).waitFor();
  await publish("/completed-review");
  const observed = Date.now();
  if (!external) await page.clock.fastForward(10000);
  await detail.filter({hasText:"评审待确认"}).waitFor({state:"hidden",timeout:15000});
  assert.match(await detail.innerText(), /生成报表/);
  if (external) console.log("Review-only update (ms)", Date.now()-observed);
  assert.equal(await page.locator(".message").count(),external ? 0 : 1);
  let release;
  if (!external) {
    // A burst of readers can throttle just the task request. The next poll
    // must clear the warning even when the underlying progress hasn't changed.
    await page.route("**/share/tasks?known_version=*", route =>
      route.fulfill({status:429,json:{code:"too_many_readers"}}), {times:1});
    const warning = page.getByText(/任务进展暂不可用，稍后将自动重试/);
    await page.clock.fastForward(10000);
    await warning.waitFor();
    assert.ok(await page.getByText("请核对导出结果").isVisible());
    assert.match(await detail.innerText(), /生成报表/);
    await page.clock.fastForward(10000);
    await warning.waitFor({state:"hidden"});
    assert.match(await detail.innerText(), /生成报表/);
    await page.locator(".shared-tasks [aria-label='关闭任务面板']").click();
    const before = taskRequests;
    const checked = page.waitForResponse(r => r.url().includes("/v1/share/check?"));
    await page.clock.fastForward(10000);
    await checked;
    assert.equal(taskRequests,before);
    // Revoke after the check succeeds, while the task request is in flight.
    const inFlight = new Promise(resolve => {
      release = resolve;
    });
    await page.route("**/share/tasks?known_version=*", async route => {
      await inFlight;
      await route.continue();
    },{times:1});
    const request = page.waitForRequest("**/share/tasks?known_version=*");
    await page.locator(".shared-tasks-trigger").click();
    await request;
    await page.getByText("请核对导出结果").waitFor();
  }
  await owner.locator("#share-details summary").click();
  await click("share-stop");
  await click("confirmation-accept");
  await owner.locator("#share-dialog").waitFor({state:"hidden"});
  if (external) await page.evaluate(() => document.dispatchEvent(new Event("visibilitychange")));
  else release();
  await page.getByText(/此分享已不可用/).waitFor();
  assert.equal(await page.locator(".shared-tasks,.shared-tasks-trigger,.message").count(),0);
  await listShare("复核讨论");
  fragment = new URL(latest).hash.slice(1);
  await page.goto(latest);
  await last.waitFor();
  assert.deepEqual(unexpected,[]);
  reading = false;
  assert.deepEqual(await page.evaluate(() => fetch("/v1/spaces").then(r => r.json()).then(d => d.spaces)),[]);
  const entries = [];
  const recordEntry = request => {
    const path = new URL(request.url()).pathname;
    if (request.isNavigationRequest() || path === "/v1/access/enter-space") entries.push(path);
  };
  page.on("request",recordEntry);
  await page.getByRole("button",{name:"进入我的空间"}).click();
  await page.locator(external ? '#room-list [data-default-assistant="true"]' : "#api-key").waitFor();
  page.off("request",recordEntry);
  assert.equal(entries.filter(path => path === "/v1/access/enter-space").length,1);
  assert.ok(!entries.includes("/access"),entries);
  assert.match(entries[1],/^\/s\/[a-f0-9]{32}\/$/);
  await click("share-stop");
  await click("confirmation-accept");
  await owner.locator("#share-dialog").waitFor({state:"hidden"});
  await page.goto(latest);
  await page.getByText(/此分享已不可用/).waitFor();
  assert.deepEqual(writes.map(w => w.action),["create","replace","replace","create","replace","stop","stop"]);
  assert.equal(writes.at(-1).boundary,undefined);
  await owner.locator(".room-choice").filter({hasText:"项目进展"}).click();
  await owner.locator("#room-name").filter({hasText:"项目进展"}).waitFor();
  await click("room-menu-label");
  await click("conversation-open-share");
  await owner.locator("#share-preview .message").first().waitFor();
  const mode = owner.locator("#share-mode");
  await all.uncheck();
  assert.ok(await mode.locator("option[value=live]").evaluate(option => option.disabled));
  await all.check();
  assert.equal(await mode.inputValue(),"snapshot");
  await mode.selectOption("live");
  await owner.getByText(/之后你和成员发送的消息也会分享/).waitFor();
  assert.ok(await all.isDisabled());
  await click("share-apply");
  await owner.locator("#share-days").selectOption("30");
  await click("share-create");
  await owner.locator("#share-copy").waitFor();
  const live = await owner.locator("#share-link").inputValue();
  fragment = new URL(live).hash.slice(1);
  await owner.locator("#share-header button").click();
  await owner.locator("#share-status").filter({hasText:"正在持续分享"}).waitFor();
  reading = true;
  const requests = [];
  page.on("request", r => {
    const u = new URL(r.url());
    if (u.pathname.startsWith("/v1/share/")) requests.push(u.pathname.split("/").pop()+u.search);
  });
  await page.goto(live);
  const row = number => page.locator('[data-number="' + number + '"]');
  await row(24).waitFor();
  assert.match(await page.locator(".reader-range").innerText(), /共 24 条消息.*持续更新/s);
  const timeline = page.locator(".timeline");
  const bottom = () => timeline.evaluate(el => Math.abs(el.scrollHeight-el.clientHeight-el.scrollTop) < 2);
  const send = async text => {
    await owner.locator("#message-input").fill(text);
    const result = owner.waitForResponse(r => r.url().endsWith("/v1/send"));
    await click("send");
    assert.equal((await result).status(),200);
  };
  await send("新增进展");
  const started = Date.now();
  if (!external) await page.clock.fastForward(10000);
  await row(25).waitFor({timeout:15000});
  if (external) console.log("Foreground delivery after send response (ms)", Date.now()-started);
  assert.match(await row(25).innerText(), /新增进展/);
  assert.ok(await bottom());
  assert.deepEqual(requests.slice(0,3), ["messages","check?through=24","messages?after=24&through=25"]);
  if (!external) {
    await timeline.evaluate(el => el.scrollTop = 0);
    const position = (await row(1).boundingBox()).y;
    const visibility = hidden => page.evaluate(hidden => {
      Object.defineProperty(document,"hidden",{value:hidden, configurable:true});
      document.dispatchEvent(new Event("visibilitychange"));
    },hidden);
    await visibility(true);
    await send("积压一");
    await send("积压二");
    await page.clock.fastForward(30000);
    assert.equal(await row(25).isVisible(),false);
    assert.equal(requests.length,3);
    // Force two HTTP pages with the same batch limit. Keep the old rows
    // masked while rechecking and simulate a transient second-page failure.
    await page.route("**/share/check?*", async route => {
      assert.equal(await row(25).isVisible(),false);
      await route.continue();
    },{times:1});
    await page.route("**/share/messages?*", route => route.continue({url:route.request().url()+"&limit=1"}),{times:1});
    await page.route("**/share/messages?after=26&*", route => route.fulfill({status:503}),{times:1});
    await visibility(false);
    await page.getByText(/正在重试/).waitFor();
    await page.clock.fastForward(2000);
    await row(27).waitFor();
    assert.ok(requests.includes("check?through=26"));
    assert.deepEqual(await page.locator("[data-number]").evaluateAll(rows => rows.map(row => +row.dataset.number)),Array.from({length:27},(_,i)=>i+1));
    assert.ok(Math.abs((await row(1).boundingBox()).y-position) <= 1);
    await page.getByRole("button",{name:"有新消息"}).click();
    assert.ok(await bottom());
    await visitor.setOffline(true);
    await page.getByText(/网络已断开/).waitFor();
    assert.equal(await row(27).isVisible(),false);
    const before = requests.length;
    await visitor.setOffline(false);
    await row(27).waitFor();
    assert.deepEqual(requests.slice(before),["check?through=27"]);
  }
  await click("share-status");
  await click("share-replace");
  await owner.locator("#share-preview .message").first().waitFor();
  assert.equal(await mode.inputValue(),"live");
  await mode.selectOption("snapshot");
  await click("share-apply");
  await click("share-create");
  await owner.locator("#share-copy").waitFor();
  if (external) await page.evaluate(() => document.dispatchEvent(new Event("visibilitychange")));
  else await page.clock.fastForward(10000);
  await page.getByText(/此分享已不可用/).waitFor();
  assert.equal(await page.locator(".message").count(),0);
  assert.deepEqual(writes.slice(-2).map(w=>w.mode),["live","snapshot"]);
  await owner.locator("#share-status").waitFor({state:"hidden"});
  if (!external) {
    const stopped = requests.length;
    await page.clock.fastForward(30000);
    assert.equal(requests.length,stopped);
    const replacement = await owner.locator("#share-link").inputValue();
    fragment = new URL(replacement).hash.slice(1);
    await page.goto(replacement);
    await row(27).waitFor();
    // The browser must enforce the 30-day local deadline even offline.
    await visitor.setOffline(true);
    await page.getByText(/网络已断开/).waitFor();
    await page.clock.fastForward(24*86400000);
    assert.equal(await page.locator(".message").count(),27);
    await page.clock.fastForward(6*86400000);
    await page.getByText(/此分享已不可用/).waitFor();
    assert.equal(await page.locator(".message").count(),0);
  }
  assert.deepEqual(unexpected,[]);
  assert.deepEqual(errors,[]);
  await visitor.close();
  await owner.close();
}

(async () => {
  const browser = await chromium.launch();
  try {
    const sites = JSON.parse(process.env.TEAMX_TEST_SITES);
    await visit(browser,sites[0],false);
    await visit(browser,sites[1],true);
  } finally { await browser.close(); }
})().catch(e => {
  console.error(String(e.stack).replace(/v1\.[a-f0-9]{32}\.[A-Za-z0-9_-]+/g,"[share]"));
  process.exit(1);
});
