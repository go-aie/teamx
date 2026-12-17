const assert = require('node:assert/strict');

async function selectCodex(card,remote=false,selected) {
 const backend = card.getByRole('combobox', {name:/任务执行者/});
 await card.locator('details > summary').filter({hasText:'调整设置'}).click();
 assert.equal(await backend.inputValue(), 'dsh');
 await backend.selectOption(remote?'remote':'codex');
 if(remote){
  const device=card.getByRole('group',{name:/执行设备/}).getByRole('checkbox');
  if(selected){
   assert.equal(await device.count(),3);
   for(const option of await device.all()){
    assert.equal(await option.isChecked(),false);
    if(selected.includes(await option.inputValue()))await option.check();
   }
  }else{
   assert.equal(await device.isChecked(),false);
   await device.check();
  }
  assert.match(await card.innerText(),/在线/);
 }
 const parallel = card.getByLabel('并发上限', {exact:true});
 assert.equal(await parallel.inputValue(), '1');
 if(selected){
  assert.equal(await parallel.getAttribute('max'),'3');
  await parallel.fill('2');
 }else assert.ok(await parallel.isDisabled());
 assert.match(await card.innerText(), remote?/授权所选设备接收源码和任务正文.*不含部署/:/TeamX 服务机.*受管模型.*不含部署/);
}
module.exports = {selectCodex};
