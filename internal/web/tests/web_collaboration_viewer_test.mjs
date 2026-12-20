import {test} from 'node:test';
import assert from 'node:assert/strict';
import {collaborationLink,parseCollaborationLink,collaborationViewURL,savedCollaborationObject} from '../assets/collaboration-links.mjs';
import {safeReviewURL} from '../assets/features/collaboration-viewer.mjs';
import {launch,settle} from './web_app_harness.mjs';
import {collaborationViewerFixture} from './collaboration_viewer_fixture.mjs';
const target={installation_id:'installation',room_id:'R',room_instance:'instance-R',assignment_id:'assignment-b',kind:'review',object_id:'review-old'};

test('bounded local links preserve exact identity and reject malformed or ambiguous targets',()=>{
 assert.deepEqual(parseCollaborationLink(collaborationLink(target)),target);
 const url=collaborationViewURL({href:'https://private-user:private-pass@teamx.invalid/s/'+ 'a'.repeat(32) +'/?token=private'},target);
 assert.ok(url.startsWith('https://teamx.invalid/s/'+ 'a'.repeat(32) +'/#collaboration/'));assert.ok(!url.includes('private'));
 assert.equal(collaborationViewURL({href:'https://teamx.invalid/access'},target),'');
 for(const bad of ['#collaboration/%broken',collaborationLink(target)+'/extra',collaborationLink(target).replace('/review/','/authorize/'),collaborationLink({...target,object_id:'\n'}),'#room/r/'+'a'.repeat(32)])assert.equal(parseCollaborationLink(bad),null);
 const e=collaborationViewerFixture().view.executions[0];
 const old=savedCollaborationObject(e,target);assert.equal(old.historical,true);assert.equal(old.record.snapshot.head.id,'old-author-version');
 assert.match(savedCollaborationObject(e,{...target,object_id:'gone'}).error,/不会跳到最新/);
 assert.match(savedCollaborationObject(e,{...target,assignment_id:'other'}).error,/不会替换/);
 assert.equal(safeReviewURL('javascript:alert(1)',old.record.snapshot.review),'');
 assert.equal(safeReviewURL('https://reviews.invalid/23?token=private',old.record.snapshot.review),'');
});
async function setup(hash,configure=()=>{}){
 const api=collaborationViewerFixture();configure(api);const hook=api.hook;
 api.hook=(path,...args)=>{const result=hook(path,...args);return result;};
 const request=api.request;api.request=async(path,...args)=>{const r=await request(path,...args);if(path==='/v1/ui')r.installation_id='installation';return r;};
 const ui=await launch(api,new Map(),{beforeStart({window}){window.location={href:'http://teamx.invalid/',pathname:'/',search:'',hash:hash||''};window.history={replaceState(){window.location.hash='';}};}});
 await settle();return {...ui,api};
}
const anchors=ui=>ui.el('collaboration-object-view').querySelectorAll('a');
const follow=async(ui,part)=>{const a=anchors(ui).find(a=>a.textContent.includes(part));assert.ok(a,part);await a.emit('click');await settle();};
const read=ui=>{const walk=e=>[e.textContent,...e.children.map(walk)].join('\n');return walk(ui.el('collaboration-object-view'));};

test('actual task details expose current and historical read-only records, with no writes',async()=>{
 const ui=await setup();await ui.el('conversation-open-collaboration').emit('click');await settle();await ui.el('collaboration-task-2').emit('click');await settle();
 await follow(ui,'查看 Review 详情');assert.match(read(ui),/new-author-version/);
 assert.equal(ui.el('collaboration-task-content').hidden,true);
 await follow(ui,'返回任务详情');await follow(ui,'Review #23 · old-author-version');
 assert.match(read(ui),/历史 Review 详情/);assert.match(read(ui),/review-revision-1/);assert.ok(!read(ui).includes('new-author-version'));
 await follow(ui,'返回任务详情');await follow(ui,'核验 acceptance-old');
 assert.match(read(ui),/Independent regression · 失败/);assert.match(read(ui),/original-check.log/);assert.match(read(ui),/browser not checked/);
 await follow(ui,'查看原交付');assert.match(read(ui),/only-old-author-version.go/);assert.ok(!read(ui).includes('new-author-version'));
 assert.equal(ui.api.calls.filter(c=>c.path.startsWith('/v1/collaboration/')&&c.path!=='/v1/collaboration/view').length,0);
});

for(const kind of ['review','delivery','acceptance'])test(`shareable ${kind} link restores exact saved object`,async()=>{
 const id={review:'review-old',delivery:'delivery-old',acceptance:'acceptance-old'}[kind];
 const ui=await setup(collaborationLink({...target,kind,object_id:id}));
 assert.equal(ui.el('collaboration-detail').hidden,false);assert.match(read(ui),/old-author-version/);assert.ok(!read(ui).includes('new-author-version'));
 assert.equal(ui.el('collaboration-task-content').hidden,true);
});

test('a background read overtaking link restoration still opens the requested record',async()=>{
 const ui=await setup(collaborationLink(target));
 const request=ui.api.request,release=[];
 ui.api.request=async(path,...args)=>{
  if(path==='/v1/collaboration/view'&&release.length<2)await new Promise(resolve=>release.push(resolve));
  return request(path,...args);
 };
 ui.window.location.hash=collaborationLink({...target,kind:'delivery',object_id:'delivery-old'});
 await ui.window.emit('hashchange');await settle();
 const background=ui.reads.details();await settle();
 assert.equal(release.length,2);
 release[0]();await settle();
 release[1]();await background;await settle();
 assert.match(read(ui),/only-old-author-version.go/);
 assert.equal(ui.el('room-link-error').textContent,'');
});

test('stale object never substitutes current data and unavailable web sources retain internal details',async()=>{
 const ui=await setup(collaborationLink({...target,object_id:'missing'}));assert.match(read(ui),/原 Review 快照已不可用/);assert.ok(!read(ui).includes('new-author-version'));
 ui.api.view.review_links=[{review:ui.api.view.executions[0].code_reviews[0].snapshot.review,unavailable:'review_web_unavailable'}];
 await ui.reads.details();await follow(ui,'返回任务详情');await follow(ui,'Review #23 · old-author-version');assert.match(read(ui),/没有可用网页/);assert.ok(!anchors(ui).some(a=>a.target==='_blank'));
});
for(const changed of [{installation_id:'foreign'},{room_instance:'old-room'},{assignment_id:'old-assignment'}])test('foreign or removed identity fails explicitly: '+JSON.stringify(changed),async()=>{
 const ui=await setup(collaborationLink({...target,...changed}));
 assert.match(ui.el('room-link-error').textContent,/其他安装实例|不存在|不可用/);
 assert.equal(ui.api.calls.filter(c=>c.path.startsWith('/v1/collaboration/')&&c.path!=='/v1/collaboration/view').length,0);
});

test('archived assignment and removed member retain exact old records and copyable links',async()=>{
 const ui=await setup(collaborationLink(target),api=>{
  api.view.assignments[0].phase='archived';
  const next={...api.view.assignments[0],id:'replacement',phase:'prepared',worker:{agent_id:'next',membership_id:'member-next'}};
  api.view.assignments.push(next);api.view.progress.tasks[0].assignment_id=next.id;api.members.splice(1,1);
 });
 assert.match(read(ui),/old-author-version/);assert.match(read(ui),/执行者已不在当前成员/);assert.ok(!read(ui).includes('new-author-version'));
 const copy=ui.el('collaboration-object-view').querySelectorAll('button').find(b=>b.textContent==='复制查看链接');
 await copy.emit('click');const value=ui.el('collaboration-viewer-copy-value');assert.ok(value.value.includes('assignment-b/review/review-old'));
 await ui.reads.details();assert.equal(ui.el('collaboration-viewer-copy-value'),value,'ordinary reads preserve copy fallback and focus');
});
