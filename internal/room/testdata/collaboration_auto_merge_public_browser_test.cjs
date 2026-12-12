const {test}=require('node:test');
const assert=require('node:assert/strict');
const {isCollaborationWrite}=require('./collaboration_auto_merge_public_browser.cjs');
test('capture startup and final authorization in default and explicit Spaces',()=>{
 for(const prefix of ['', '/s/'+'a'.repeat(32)])for(const path of ['/v1/collaboration/startup-confirm','/v1/collaboration/operation']){
  assert.equal(isCollaborationWrite('http://127.0.0.1:8080'+prefix+path),true);
 }
});
test('observations and similarly named routes do not count as writes',()=>{
 for(const path of ['/v1/collaboration/view','/v1/rooms','/v1/collaboration/startup-confirm-other','/v1/collaboration/operation/detail']){
  assert.equal(isCollaborationWrite('http://127.0.0.1:8080/s/'+'a'.repeat(32)+path),false);
 }
});
