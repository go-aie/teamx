import {fixture} from './web_member_platform_fixture.mjs';

export function collaborationNavigationFixture() {
  const api=fixture(),request=api.request.bind(api);
  const ref={provider:'scion',instance:'https://example.invalid',scope:'repo',native_id:'2'};
  api.collaboration={source:{room_id:'source',room_instance:'source-instance'}};
  api.view={
    room_id:'R',room_instance:'instance-R',revision:1,status:'prepared',max_parallel_workers:3,
    scope:{root:ref,integration:ref,lead:{agent_id:'a',membership_id:'member-a'},operation_scope:['publish-task-branch']},
    control:{revision:1,dispatch_enabled:true},presets:[{id:'worker',name:'执行者'}],
    assignments:[{id:'assignment-b',task:ref,worker:{agent_id:'b',membership_id:'member-b'},preset:'worker',phase:'prepared'}],
    executions:[],questions:[],messages:[],tasks:[{ref,title:'任务搜索接口',state:'open',relations:[]}],
    progress:{tasks:[{task_ref:ref,assignment_id:'assignment-b',stage:'executing',reasons:[]}],counts:{executing:1},total:1,freshness:{complete:true}},
  };
  api.hook=path=>path==='/v1/collaboration/view'?structuredClone(api.view):undefined;
  api.request=async(path,...args)=>{
    const result=await request(path,...args);
    if(path==='/v1/rooms')for(const room of result.rooms){room.runtime_status='ready';room.collaboration=api.collaboration;}
    return result;
  };
  return api;
}
