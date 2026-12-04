import {test} from "node:test";
import assert from "node:assert/strict";
import {createPlatformSettingsRole} from "../assets/features/platform-settings.mjs";
import {createSelectedPlatformSettings} from "../assets/platform-contributions.mjs";

test("same settings roles resolve form, saved provider and notification without first-entry fallback", async () => {
 let selected="first", ws={allPlatforms:[{id:"a",provider:"first"},{id:"b",provider:"second"}]};
 const calls=[];
 const entries=["first","second"].map(provider => ({provider,settings:{connection:{
   supports:item=>(item?.provider || item)===provider,isSelected:()=>selected===provider,
   options:()=>[{value:provider}],detect:async()=>calls.push(provider),
   backend:kind=>kind===provider ? {provider} : null, saveProfile:payload=>{payload.handled=provider;return true;},
   channel:"updates",cancel:async()=>calls.push(`cancel:${provider}`),
 },notifications:{provider}}}));
 const role=createPlatformSettingsRole(entries,{workspaceUI:{get workspaceView(){return ws;}}});
 assert.deepEqual(role.options().map(o=>o.value),["first","second"]);
 await role.detect();selected="second";await role.detect();assert.deepEqual(calls,["first","second"]);
 const payload={provider:"first"};role.saveProfile(payload);assert.equal(payload.handled,"first");
 assert.deepEqual(role.backend("second"),{provider:"second"});assert.equal(role.backend("unknown"),undefined);
 ws.notificationPlatformID="a";assert.equal(role.notifications.provider,"first");
 ws.notificationPlatformID="b";assert.equal(role.notifications.provider,"second");
 selected="first";assert.equal(role.notifications.provider,"second");
 ws.notificationPlatformID="missing";assert.equal(role.notifications,undefined);assert.equal(role.channel,undefined);
 selected="missing";await role.detect();assert.equal(calls.length,2);
 await role.cancel();assert.deepEqual(calls.slice(2),["cancel:first","cancel:second"]);
 assert.equal(role.forProvider("missing"),undefined);
 const conflict=createPlatformSettingsRole([...entries,entries[0]],{workspaceUI:{}});
 assert.throws(()=>conflict.supports("first"),/ambiguous/);
});
