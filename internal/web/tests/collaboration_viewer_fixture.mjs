import {collaborationNavigationFixture} from './collaboration_navigation_fixture.mjs';
export function collaborationViewerFixture(){
 const api=collaborationNavigationFixture(),a=api.view.assignments[0];
 const repository={provider:'git',instance:'https://code.invalid',repository_id:'code'};
 const snapshot=(head,token)=>({review:{provider:'review-provider',instance:'https://reviews.invalid',scope:'independent-review-space',native_id:'23',repository},head:{repository,id:head},target:{branch:{repository,name:'epic/original'},version:{repository,id:'target-input'}},token,state:'open'});
 const old=snapshot('old-author-version','review-revision-1'),current=snapshot('new-author-version','review-revision-2');
 const delivery=s=>({branch:'task/original',commit:s.head.id,base:'original-base',changes:['only-'+s.head.id+'.go'],verification_refs:['author-test'],unverified:['browser not checked'],notes:['original notes'],review_snapshot:s});
 const acceptance=(id,d,s)=>({id,delivery_id:d,decision:'ready_for_review',summary:'original independent report '+id,reviewer:'original-lead',created_at:'2026-12-11T01:00:00Z',subject:{stage:'author',snapshot:s,version:s.head},checks:[{commit:s.head.id,description:'Independent regression',source:'independent_execution',executor:'original-lead',result:'failed',evidence:['original-check.log'],required:true}],resolutions:[{original:'browser not checked',outcome:'review_pending',reason:'needs browser',evidence:['open-check']}]});
 const e={assignment:a,phase:'delivery_ready',control_revision:1,revision:4,delivery_id:'delivery-current',delivery:delivery(current),delivery_versions:[{id:'delivery-old',delivery:delivery(old)},{id:'delivery-current',delivery:delivery(current)}],current_acceptance_id:'acceptance-current',acceptances:[acceptance('acceptance-old','delivery-old',old),acceptance('acceptance-current','delivery-current',current)],code_reviews:[{request_id:'review-old',publication_id:'publication-old',snapshot:old,state:'saved'},{request_id:'review-current',publication_id:'publication-current',snapshot:current,state:'saved'}]};
 api.view.executions=[e];api.view.review_links=[{review:old.review,url:'https://reviews.invalid/changes/23'}];
 return api;
}
