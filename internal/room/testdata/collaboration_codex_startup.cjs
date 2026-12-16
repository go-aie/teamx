const assert = require('node:assert/strict');

async function selectCodex(card) {
 const backend = card.getByRole('combobox', {name:/任务执行者/});
 await card.locator('details > summary').filter({hasText:'调整设置'}).click();
 assert.equal(await backend.inputValue(), 'dsh');
 await backend.selectOption('codex');
 const parallel = card.getByLabel('最多同时执行几项任务', {exact:true});
 assert.equal(await parallel.inputValue(), '1');
 assert.ok(await parallel.isDisabled());
 assert.match(await card.innerText(), /Lead 使用 DSH/);
}
module.exports = {selectCodex};
