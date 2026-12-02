import {scionSettingsFixture} from "./scion_settings_fixture.mjs";

export function gitlabSettingsFixture() {
  const api=scionSettingsFixture(),previous=api.hook;
  api.platforms[0]={...api.platforms[0],credential_kind:"oauth",authorization_status:"active",references:[]};
  api.hook=(path,body)=>{
    if(path==="/v1/ui")return {...previous(path,body),installation_id:"gitlab-settings"};
    if(path.startsWith("/v1/platforms?"))return {platforms:structuredClone(api.platforms.filter(item=>api.guidance.some(p=>p.provider===item.provider && p.allowed)))};
    if(path==="/v1/platforms/gitlab/prepare")return {status:"ready",application_id:"app",client_id:"public-client",scopes:["api"],affected:[],redirect_uri:"http://127.0.0.1:8088/v1/platforms/gitlab/callback",applications_url:"https://gitlab.invalid/-/user_settings/applications"};
    if(path==="/v1/platform/gitlab/projects")return {projects:[{id:7,name:"Project",path_with_namespace:"Owner/project"}],next_page:0};
    return previous(path,body);
  };
  return api;
}
