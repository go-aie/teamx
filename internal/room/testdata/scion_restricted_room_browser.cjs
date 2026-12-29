const { chromium } = require('playwright');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');

(async () => {
  const [endpoint, inputPath, output, stage] = process.argv.slice(2);
  const input = JSON.parse(fs.readFileSync(inputPath, 'utf8'));
  const scoped = endpoint + '/s/' + input.space_id;
  const browser = await chromium.launch({headless: true});
  const context = await browser.newContext({viewport: {width: 1440, height: 1050}});
  await context.addCookies([{name: input.cookie.Name, value: input.cookie.Value, url: endpoint, httpOnly: true, sameSite: 'Lax'}]);
  await context.addInitScript(room => sessionStorage.setItem('teamx.selected-room', JSON.stringify(room)), {room_id:input.room_id,room_instance:input.room_instance});
  const page = await context.newPage(), errors = [];
  page.setDefaultTimeout(30000);
  page.on('pageerror', error => errors.push(error.message));
  const workspace = async () => page.evaluate(async ({scoped, input}) => {
    const rooms = await fetch(scoped + '/v1/rooms').then(r => r.json());
    const q = new URLSearchParams({service_epoch: rooms.service_epoch, caller_id: rooms.operator, room_id: input.room_id, room_instance: input.room_instance});
    return fetch(scoped + '/v1/workspace?' + q).then(r => r.json());
  }, {scoped, input});
  try {
    await page.goto(endpoint);
    await page.waitForFunction(()=>!document.querySelector('#workspace-trigger').hidden);
    if (stage === 'prepare') {
      await require('./conversation_details.cjs').toggleConversationDetails(page);
      if (!await page.locator('#agent-tab-platforms').isVisible()) await page.locator('.member-summary').first().click();
      await page.locator('#agent-tab-platforms').click();
      await page.locator('#member-notification-add-toggle').click();
      const option = page.locator(`#member-notification-add-options [data-platform-id="${input.platform_id}"]`);
      await option.hover();
      await option.locator('[data-action="settings"]').click();
      await page.locator('#scion-repository-summary').click();
      await page.locator('#scion-repository-options input:visible').first().waitFor();
      const choices = await page.locator('#scion-repository-options input').evaluateAll(inputs => inputs.map(i => i.value));
      assert.ok(choices.includes(input.repo), 'authorized repository missing: ' + JSON.stringify(choices));
      await page.locator(`#scion-repository-options input[value="${input.repo}"]`).check();
      await page.locator('#scion-workspace-option').waitFor();
      assert.equal(await page.locator('#scion-workspace-enabled').isChecked(), true);
      await page.screenshot({path:path.join(output, 'notification-association-desktop.png')});
      const [response] = await Promise.all([
        page.waitForResponse(r => r.url().endsWith('/v1/platform/notifications/configure')),
        page.locator('#scion-save').click()
      ]);
      assert.equal(response.status(), 200, await response.text());
      const saved = await response.json();
      assert.ok(saved.workspace?.operation_id);
      let status, preflightRetried = false;
      for (let i = 0; i < 180; i++) {
        status = await workspace();
        if (status.operation?.status === 'failed') break;
        if (!status.operation) {
          const link = await page.evaluate(async ({scoped,input}) => {
            const rooms=await fetch(scoped+'/v1/rooms').then(r=>r.json());
            const q=new URLSearchParams({service_epoch:rooms.service_epoch,caller_id:rooms.operator,room_id:input.room_id,room_instance:input.room_instance});
            const data=await fetch(scoped+'/v1/platform/notifications?'+q).then(r=>r.json());
            return data.subscriptions.find(s=>s.platform_id===input.platform_id)?.workspace;
          }, {scoped,input});
          if (link?.status === 'failed') {
            assert.equal(preflightRetried,false,'preparation preflight failed again');
            await page.locator('#scion-workspace-retry').waitFor();
            await page.screenshot({path:path.join(output,'notification-preflight-failed.png')});
            const [retry] = await Promise.all([
              page.waitForResponse(r=>r.url().endsWith('/v1/platform/scion/workspace/retry')),
              page.locator('#scion-workspace-retry').click()
            ]);
            assert.equal(retry.status(),200,await retry.text());
            preflightRetried=true;
          }
        }
        await page.waitForTimeout(500);
      }
      assert.equal(status.operation?.status, 'failed');
      assert.equal(status.operation.operation_id, saved.workspace.operation_id);
      if (await page.locator('#notification-detail').isVisible()) await page.locator('#close-notification').click();
      await page.locator('#compose-more').click();
      await page.locator('#workspace-trigger').click();
      await page.locator('#workspace-select-settings').click();
      await page.locator('#workspace-retry').waitFor();
      assert.equal(await page.locator('#workspace-kind').inputValue(), 'scion');
      assert.deepEqual(await page.locator('#workspace-kind option:not([disabled])').evaluateAll(opts=>opts.map(o=>o.value)), ['scion']);
      await page.screenshot({path:path.join(output, 'preparation-failed.png')});
      const [retry] = await Promise.all([
        page.waitForResponse(r => r.url().endsWith('/v1/workspace/retry')),
        page.locator('#workspace-retry').click()
      ]);
      assert.equal(retry.status(), 200, await retry.text());
      for (let i = 0; i < 240; i++) {
        status = await workspace();
        if (status.operation?.status === 'completed') break;
        if (status.operation?.status === 'failed') throw Error('retry failed: ' + JSON.stringify(status.operation));
        await page.waitForTimeout(500);
      }
      assert.equal(status.operation?.status, 'completed');
      assert.equal(status.operation.operation_id, saved.workspace.operation_id);
      assert.deepEqual(status.repository_kinds, ['scion']);
      assert.equal(status.workspace.binding.project, input.repo);
      await page.reload();
      await page.waitForTimeout(500);
      await page.locator('#compose-more').click();
      await page.locator('#workspace-trigger').click();
      await page.locator('#workspace-select-settings').click();
      await page.locator('#workspace-dialog').waitFor({state:'visible'});
      await page.waitForTimeout(300);
      assert.equal(await page.locator('#workspace-kind').inputValue(), 'scion');
      await page.screenshot({path:path.join(output, 'workspace-prepared-desktop.png')});
    } else {
      const status = await workspace();
      assert.equal(status.operation?.status, 'completed');
      const notices = await page.evaluate(async ({scoped,input}) => {
        const rooms = await fetch(scoped+'/v1/rooms').then(r=>r.json());
        const q = new URLSearchParams({service_epoch:rooms.service_epoch,caller_id:rooms.operator,room_id:input.room_id,room_instance:input.room_instance});
        return fetch(scoped+'/v1/platform/notifications?'+q).then(r=>r.json());
      }, {scoped,input});
      assert.ok(notices.subscriptions.some(s => s.provider === 'scion' && s.workspace?.status === 'completed'));
      await page.screenshot({path:path.join(output, 'development-desktop.png')});
      await page.setViewportSize({width:390,height:844});
      assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth>window.innerWidth+1),false);
      await page.screenshot({path:path.join(output, 'development-mobile.png')});
    }
    assert.deepEqual(errors, []);
    fs.writeFileSync(path.join(output, 'browser-'+stage+'.json'), JSON.stringify({status:'passed',stage,real_teamx:true,real_linux_srt:true,page_errors:errors},null,2));
  } catch (error) {
    await page.screenshot({path:path.join(output, 'browser-'+stage+'-failure.png')});
    throw error;
  } finally {
    await browser.close();
  }
})().catch(error => {console.error(error);process.exitCode=1;});
