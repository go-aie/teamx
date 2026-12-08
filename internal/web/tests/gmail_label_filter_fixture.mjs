import assert from "node:assert/strict";
import {fixture,target} from "./web_member_platform_fixture.mjs";
export const labels=[{id:"INBOX",name:"INBOX",type:"system"},{id:"SENT",name:"SENT",type:"system"},...[["CATEGORY_PROMOTIONS","CATEGORY_PROMOTIONS"],["CATEGORY_SOCIAL","CATEGORY_SOCIAL"],["IMPORTANT","IMPORTANT"],["UNREAD","UNREAD"]].map(([id,name])=>({id,name,type:"system"})),{id:"work",name:"工作 / Work",type:"user"},{id:"other",name:"另一个标签",type:"user"},{id:"literal",name:"<img src=x onerror=alert(1)>",type:"user"}];
export function gmailFixture({saved=true,filter={include_any:["work"],exclude_any:["CATEGORY_SOCIAL"]},enabled=true}={}) {
 const api=fixture({empty:true}),records=[],cfg={version:2,platform_id:"gmail",target:target(),enabled,label:"INBOX",interval_seconds:60,backfill_seconds:0,label_filter:structuredClone(filter)};
 api.platforms=[{id:"gmail",provider:"gmail",name:"我的 Gmail",version:2,supports_notifications:true,validation:{status:"valid",username:"reader@example.test"}}];
 api.platformGuidance=[{provider:"gmail",label:"Gmail",allowed:true,notification_settings:[{label:"Gmail",channel:"messages",min_interval:30,max_interval:3600,config:{...cfg,enabled:false,label_filter:{include_any:[],exclude_any:[]}}}]}];
 if(saved)records.push({provider:"gmail",channel:"messages",platform_id:"gmail",target:target(),subscription_id:"sub",subscription_version:3,status:"running",baseline:"2026-12-03T11:00:00Z",config:{...cfg,backfill_start:"2026-12-03T11:00:00Z"},skipped:{label_filtered:17}});
 api.labels=structuredClone(labels);api.recordsList=records;
 api.hook=(path,body)=>{
  if(path==="/v1/ui")return {managed:true,installation_id:"gmail-label-browser",time_zone:"Asia/Shanghai",settings_version:1,service_epoch:api.epoch,platform_guidance:api.platformGuidance};
  if(path==="/v1/platforms/interactions/list")return {interactions:[]};
  if(path.startsWith("/v1/platform/notifications?"))return {subscriptions:structuredClone(records),gitlab_platforms:[]};
  if(path==="/v1/platform/gmail/gmail-labels"){
   assert.equal(body.platform_id,"gmail");assert.equal(body.platform_version,2);assert.deepEqual(body.target,target());assert.equal(body.caller.kind,"human");assert.equal(body.service_epoch,api.epoch);assert.equal(body.room_id,"R");assert.equal(body.room_instance,"instance-R");
   return {platform_id:"gmail",platform_version:2,account:{provider:"gmail",id:"opaque"},labels:structuredClone(api.labels),complete:true};
  }
  if(path==="/v1/platform/notifications/configure"){
   const old=records[0];assert.equal(body.provider,"gmail");assert.equal(body.channel,"messages");assert.deepEqual(body.config.target,target());
   if(body.subscription_id!==(old?.subscription_id || "") || body.subscription_version!==(old?.subscription_version || 0))throw Object.assign(Error("设置版本冲突，请重新打开。"),{status:409});
   const config=structuredClone(body.config);config.backfill_start ||= "2026-12-08T00:00:00Z";
   records.splice(0,records.length,{...old,provider:"gmail",channel:"messages",platform_id:"gmail",target:target(),subscription_id:old?.subscription_id || "sub",subscription_version:(old?.subscription_version || 0)+1,baseline:config.backfill_start,config});return structuredClone(records[0]);
  }
 };
 return api;
}
