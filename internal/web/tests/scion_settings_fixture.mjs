import {fixture} from "./web_member_platform_fixture.mjs";
import {platformGuidance} from "./platform_guidance_fixture.mjs";
export function scionSettingsFixture() {
  const api = fixture();
  api.guidance = structuredClone(platformGuidance);
  api.scion = [];
  api.platforms.push({id:"scion", name:"Scion", provider:"scion", supports_notifications:true,
    url:"https://scion.invalid", version:1, validation:{status:"valid",username:"alice"},
    cli_profile:{version:1,brand:"scion",profile:"a".repeat(32),executable:"/service/scn",cli_version:"0.1.13"}});
  api.tools.bindings.push({agent_id:"a",membership_id:"member-a",tool:"scion",platform_id:"scion"});
  api.hook = (path, body) => {
    if (path === "/v1/ui") return {managed:true,installation_id:"scion-settings",service_epoch:api.epoch,
      time_zone:"Asia/Shanghai",settings_version:1,platform_guidance:api.guidance};
    if (path === "/v1/platforms/interactions/list") return {interactions:[]};
    if (path === "/v1/human-read/state") return {version:2,room_id:body.room_id,room_instance:body.room_instance,operator_id:"tester",revision:0,snapshot_seq:0,cleared_through:0,opened_through:0,mention_seen_seqs:[],unseen_mention_seqs:[],unread_count:0,mention_count:0,...(body.include_new_messages ? {new_message_seqs:[]} : {})};
    if (path.startsWith("/v1/platform/notifications?")) return {subscriptions:api.scion,
      gitlab_platforms:[...api.records.values()].filter(v=>!v.provider)};
    if (path === "/v1/platforms/scion/discover") return {executable:"/service/scn",profiles:[{profile:"a".repeat(32),username:"alice"}],unavailable:0};
    if (path === "/v1/platform/scion/repositories") return {repositories:[{name:"Owner/repo",description:"A repository"}],truncated:false};
  };
  return api;
}
