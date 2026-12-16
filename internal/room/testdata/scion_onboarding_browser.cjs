const {chromium}=require('playwright');
(async()=>{
 const [endpoint,encoded]=process.argv.slice(2),input=JSON.parse(encoded);
 const browser=await chromium.launch();
 try {
  const page=await browser.newPage();
  await page.addInitScript(room=>sessionStorage.setItem('teamx.selected-room',JSON.stringify(room)),{room_id:input.room_id,room_instance:input.room_instance});
  await page.goto(endpoint);
  const card=page.locator(`#messages [data-interaction-id="${input.operation_id}"]`);
  await card.waitFor();
  if(input.kind==='account' && !input.selected){
   const origin=card.locator('input[type=url]');
   await card.locator('input[type=password]').waitFor();
   if(await origin.isVisible())await origin.fill('https://scion.invalid');
   await card.locator('input[type=password]').fill('alice-pat');
   await card.getByRole('button',{name:'登录并继续',exact:true}).click();
  }else{
   const repo=input.kind==='repositories';
   if(repo)await card.getByRole('checkbox',{name:'同时设为工作仓库'}).uncheck();
   await card.locator(`.platform-selection-candidates input[value="${repo?'Owner/repo':input.selected}"]`).check();
   await card.getByRole('button',{name:'提交选择',exact:true}).click();
  }
  await card.locator('.platform-interaction-result summary').waitFor();
 }finally{await browser.close();}
})().catch(e=>{console.error(e);process.exitCode=1;});
