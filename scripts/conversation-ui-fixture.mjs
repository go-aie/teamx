import http from "node:http";
import fs from "node:fs/promises";
import path from "node:path";
import {fixture} from "../internal/web/tests/web_member_platform_fixture.mjs";

export function conversationFixture({memberModelOnly=false}={}) {
  const api=fixture(), owner="owner_"+"a".repeat(32), errors=[];
  const state={busy:false, busyReads:0, roomReads:0};
  const member={room_id:"R",room_instance:"instance-R",agent_id:"a",membership_id:"member-a",version:1,selection:{mode:"default"},target_entry_id:"daily",actual:{model_id:"model-a",pending:false}};
  const messages=[{seq:1,author:{kind:"agent",id:"a"},created_at:new Date().toISOString(),text:"@russellluo 请确认。\n\n`@russellluo` [链接 @russellluo](https://example.com)"}];
  const server=http.createServer(async(req,res)=>{
    try {
      const url=new URL(req.url,"http://fixture");
      if(memberModelOnly && url.pathname==="/v1/updates") {
        res.writeHead(200,{"content-type":"text/event-stream","cache-control":"no-store"});
        const connection_id="member-model-probe";
        res.write(`event: hello\ndata: ${JSON.stringify({protocol:1,connection_id,service_epoch:"manager",installation_id:"ui-probe",global_versions:{}})}\n\n`);
        const heartbeat=setInterval(()=>res.write(`event: heartbeat\ndata: ${JSON.stringify({connection_id})}\n\n`),10000);
        res.on("close",()=>clearInterval(heartbeat));return;
      }
      if(url.pathname.startsWith("/v1/")) {
        let raw="";for await(const chunk of req)raw+=chunk;
        const body=raw ? JSON.parse(raw) : undefined;
        let data;
        if(url.pathname==="/v1/spaces")data={spaces:[]};
        else if(url.pathname==="/v1/members/computer")data={computer_enabled:false,status:"completed",computer_settings_version:1};
        else if(url.pathname==="/v1/access/session")data={login_enabled:false,operator:owner};
        else if(url.pathname==="/v1/ui")data={managed:true,installation_id:"ui-probe",service_epoch:"manager",operator_display_name:"russellluo",time_zone:"Asia/Shanghai",settings_version:1};
        else if(url.pathname==="/v1/rooms") {
          state.roomReads++;
          if(state.busy){state.busyReads++;res.writeHead(409,{"content-type":"application/json"});res.end(JSON.stringify({code:"busy",message:"room commit or unread page already pending"}));return;}
          data=await api.request(url.pathname,body);data.operator=owner;
          data.rooms[0].name="个人助理";data.rooms[0].is_direct=true;
          if(memberModelOnly)data.rooms[0].runtime_status="ready";
          data.rooms[0].members=[{id:"a",name:"个人助理"}];
          Object.assign(data,{time_zone:"Asia/Shanghai",settings_version:1});
        }
        else if(url.pathname==="/v1/member/list")data={members:[memberModelOnly ? {...api.members[0],execution:{active:false,paused:true}} : api.members[0]]};
        else if(memberModelOnly && url.pathname==="/v1/info")data={room_id:"R",room_instance:"instance-R",service_epoch:"runtime"};
        else if(memberModelOnly && url.pathname==="/v1/member/input-attention")data={version:0,platforms:[]};
        else if(memberModelOnly && url.pathname==="/v1/workspace")data={workspace:{root:"workspaces",member_directories:{"member-a":"/service/projects/teamx"}},workspace_version:1,members:[{agent_id:"a",membership_id:"member-a",workspace:"workspaces/member-a",default_directory:"/service/rooms/R/workspaces/member-a",effective_directory:"/service/projects/teamx",directory_source:"external"}]};
        else if(memberModelOnly && url.pathname.startsWith("/v1/human-read/"))data={version:2,room_id:body.room_id,room_instance:body.room_instance,operator_id:body.caller.id,revision:1,snapshot_seq:1,cleared_through:0,opened_through:1,mention_seen_seqs:[1],unseen_mention_seqs:[],unread_count:0,mention_count:0,new_message_seqs:[]};
        else if(url.pathname==="/v1/read")data={messages:messages.filter(m=>m.seq>(body.after || 0)),snapshot_seq:1,has_more:false};
        else if(url.pathname==="/v1/platforms/interactions/list")data={interactions:[],selections:[]};
        else if(url.pathname==="/v1/models")data={service_epoch:"manager",catalog:{version:1,default:"daily",entries:[{id:"daily",name:"日常",model_id:"model-a",revision:1},{id:"other",name:"另一个名称很长的模型",model_id:"model-b",revision:1}]},members:[member],operations:[]};
        else data=await api.request(url.pathname+url.search,body);
        res.writeHead(200,{"content-type":"application/json","cache-control":"no-store"});res.end(JSON.stringify(data));return;
      }
      const file=url.pathname==="/" ? "index.html" : url.pathname.startsWith("/ui/") ? url.pathname.slice(4) : "";
      if(!file || file.includes("..")){res.writeHead(404);res.end();return;}
      res.writeHead(200,{"content-type":file.endsWith(".css") ? "text/css" : /\.m?js$/.test(file) ? "text/javascript" : file.endsWith(".svg") ? "image/svg+xml" : "text/html"});
      res.end(await fs.readFile(path.resolve("internal/web/assets",file)));
    }catch(error){errors.push(error.message);res.writeHead(500);res.end("{}");}
  });
  return {server, member, errors, state};
}
