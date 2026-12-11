const {chromium}=require('playwright');
const assert=require('node:assert/strict');
(async()=>{
 const [endpoint,raw]=process.argv.slice(2),q=JSON.parse(raw),browser=await chromium.launch({headless:true});
 const errors=[];
 try{
  for(const width of [1440,390]){
   const page=await browser.newPage({viewport:{width,height:width<640?844:1000}});
   page.setDefaultTimeout(20000);page.on('pageerror',e=>errors.push(e.message));
   const failures=[];page.on('response',async response=>{if(response.status()>=400)failures.push(`${response.status()} ${new URL(response.url()).pathname} ${(await response.text()).slice(0,300)}`);});
   const waitRoom=name=>page.waitForFunction(name=>document.querySelector('#room-name')?.textContent===name && document.querySelector('#conversation-loading')?.hidden===true,name);
   await page.goto(endpoint);
   try { await page.locator(`[data-room-key*='${q.source.room_instance}'] .room-choice`).click(); }
   catch(error) { throw new Error(error.message+'\n'+page.url()+'\n'+errors.join('\n')+'\n'+failures.join('\n')+'\n'+await page.locator('body').innerText()); }
   await waitRoom(q.source.name);await page.locator('#message-input').fill('保留草稿');
   const origin=new URL(page.url()).origin,path=new URL(page.url()).pathname;
   const link=page.getByRole('link',{name:'打开 Room',exact:true});assert.equal(await link.getAttribute('href'),q.link);
   await link.click();await waitRoom(q.target.name);
   assert.equal(new URL(page.url()).origin,origin);assert.equal(new URL(page.url()).pathname,path);
   assert.equal(await page.locator('#message-input').isVisible(),true);
   await page.goto(endpoint+q.link);await waitRoom(q.target.name);
   assert.equal(new URL(page.url()).hash,'');
   await page.goto(endpoint+'#room/'+q.target.room_id+'/'+'f'.repeat(32));
   await page.locator('#room-link-error').waitFor({state:'visible'});
   assert.match(await page.locator('#room-link-error').innerText(),/不存在|不可用/);
   await page.close();
  }
  assert.deepEqual(errors,[]);console.log('Room links passed in Chromium at 1440px and 390px: message click, lazy open, direct entry, origin/Space preservation and stale instance refusal. Isolated backend; no model or external platform writes.');
 }finally{await browser.close();}
})().catch(e=>{console.error(e);process.exit(1);});
