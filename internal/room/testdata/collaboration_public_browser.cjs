const {chromium} = require('playwright');
const assert = require('node:assert/strict');
(async () => {
  const endpoint = process.argv[2], fixture = JSON.parse(process.argv[3]);
  const browser = await chromium.launch({headless:true});
  try {
    for (const width of [1440,390]) {
      const page = await browser.newPage({viewport:{width,height:900}}), errors = [], reads = [];
      page.on('pageerror', error => errors.push(error.message));
      page.on('request', request => { if (new URL(request.url()).pathname.endsWith('/v1/read')) reads.push(request.postDataJSON()); });
      page.setDefaultTimeout(15000);
      await page.goto(endpoint);
      await page.locator(`[data-room-key*='${fixture.room.room_instance}'] .room-choice`).click();
      await page.locator(`#message-${fixture.seqs.at(-1)}`).waitFor();
      const loaded = () => page.locator('#messages [id^="message-"]').evaluateAll(nodes => nodes.map(node => Number(node.id.slice(8))));
      assert.deepEqual(await loaded(),fixture.seqs.slice(-50));
      assert.equal(await page.locator('#messages').getByText('内部协作正文',{exact:false}).count(),0);
      await page.locator('#message-input').fill('保留草稿');
      await page.locator('#load-history').click();
      await page.locator(`#message-${fixture.seqs[0]}`).waitFor();
      assert.deepEqual(await loaded(),fixture.seqs);
      assert.equal(await page.locator('#load-history').isVisible(),false);
      assert.ok(reads.some(read => read.mode==='latest' && read.snapshot_seq===fixture.seqs[11]-1 && read.latest===50));
      assert.equal(await page.locator('#message-input').inputValue(),'保留草稿');
      assert.doesNotMatch(await page.locator('#view-mention').textContent(),/有人 @我/);
      const catalog = await page.request.get(endpoint+'/v1/rooms').then(response => response.json());
      const room = catalog.rooms.find(room => room.room_instance===fixture.room.room_instance);
      assert.equal(room.human_read.mention_count,0);
      assert.ok(room.human_read.unread_count<=fixture.seqs.length);
      assert.equal(room.last_message_preview.text,'公共结论 60');
      assert.equal(await page.evaluate(() => document.documentElement.scrollWidth<=innerWidth),true);
      if (process.env.TEAMX_COLLABORATION_SCREENSHOTS_DIR) {
        require('node:fs').mkdirSync(process.env.TEAMX_COLLABORATION_SCREENSHOTS_DIR,{recursive:true});
        await page.screenshot({path:`${process.env.TEAMX_COLLABORATION_SCREENSHOTS_DIR}/public-${width}.png`,animations:'disabled'});
      }
      // Reload discards the DOM but the server still selects visible latest records.
      await page.reload();
      const choice = page.locator(`[data-room-key*='${fixture.room.room_instance}'] .room-choice`);
      if (!(await page.locator(`#message-${fixture.seqs.at(-1)}`).isVisible())) await choice.click();
      await page.locator(`#message-${fixture.seqs.at(-1)}`).waitFor();
      assert.deepEqual(await loaded(),fixture.seqs.slice(-50));
      assert.equal(await page.locator('#message-input').inputValue(),'保留草稿');
      assert.deepEqual(errors,[]);
      await page.close();
    }
    console.log('public timeline: desktop, phone, older paging, hidden mentions, reload and draft passed');
  } finally { await browser.close(); }
})().catch(error => { console.error(error);process.exit(1); });
