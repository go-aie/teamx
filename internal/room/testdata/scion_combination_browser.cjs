const { chromium } = require('playwright');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');

// Inputs are private cookie receipts from the isolated R3 opt-in test.
(async () => {
  const [endpoint, inputPath, output] = process.argv.slice(2);
  const input = JSON.parse(fs.readFileSync(inputPath, 'utf8'));
  const browser = await chromium.launch({headless: true});
  const errors = [];
  try {
    for (const [label, viewport] of [['desktop', {width:1440,height:1050}], ['mobile', {width:390,height:844}]]) {
      const context = await browser.newContext({viewport});
      await context.addCookies([{name:input.cookie.Name,value:input.cookie.Value,url:endpoint,httpOnly:true,sameSite:'Lax'}]);
      await context.addInitScript(({space, room}) => {
        sessionStorage.setItem('teamx.selected-room', JSON.stringify(room));
        sessionStorage.setItem(`teamx.space:${space}:teamx.selected-room`, JSON.stringify(room));
      }, {space:input.space_id, room:{room_id:input.room_id,room_instance:input.room_instance}});
      const page = await context.newPage();
      page.on('pageerror', e => {
        errors.push(e.message);
        fs.writeFileSync(path.join(output,'page-errors.json'),JSON.stringify(errors,null,2)+'\n');
      });
      page.setDefaultTimeout(30000);
      for (let iteration = 0; iteration < 3; iteration++) {
        if (iteration === 1) await page.reload();
        else await page.goto(endpoint + '/s/' + input.space_id + '/');
        const roomKey = JSON.stringify([input.room_id, input.room_instance]);
        const choice = page.locator('.room-entry[data-room-key=' + JSON.stringify(roomKey) + '] .room-choice');
        try { await choice.click(); }
        catch (error) {
          await page.screenshot({path:path.join(output,label+'-selection-failure.png')});
          fs.writeFileSync(path.join(output,'selection-failure.json'),JSON.stringify({errors,text:await page.locator('body').innerText()},null,2)+'\n');
          throw error;
        }
        await page.waitForFunction(()=>!document.querySelector('#workspace-trigger').hidden);
        const state = await page.evaluate(async ({input}) => {
          const prefix = '/s/' + input.space_id;
          const rooms = await fetch(prefix + '/v1/rooms').then(r => r.json());
          const q = new URLSearchParams({service_epoch:rooms.service_epoch,caller_id:rooms.operator,room_id:input.room_id,room_instance:input.room_instance});
          const workspace = await fetch(prefix + '/v1/workspace?' + q).then(r => r.json());
          return {rooms, workspace, overflow:document.documentElement.scrollWidth > innerWidth};
        }, {input});
        assert.ok(state.rooms.rooms.some(r => r.room_id === input.room_id && r.room_instance === input.room_instance));
        assert.deepEqual(state.workspace.repository_kinds, ['scion']);
        assert.equal(state.workspace.workspace.repository.kind, 'scion');
        assert.equal(state.workspace.workspace.binding.project, input.repo);
        assert.equal(state.overflow, false);
        if (iteration === 2) await page.screenshot({path:path.join(output,label+'.png')});
      }
      await context.close();
    }
    assert.deepEqual(errors, []);
    fs.writeFileSync(path.join(output,'report.json'), JSON.stringify({status:'passed',refresh:true,reentry:true,desktop:true,mobile:true,errors},null,2)+'\n');
  } finally { await browser.close(); }
})().catch(error => { console.error(error); process.exitCode = 1; });
