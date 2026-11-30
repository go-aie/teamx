import {createLarkCards} from "./features/interaction-cards/lark.mjs";
import {createGitLabCards} from "./features/interaction-cards/gitlab.mjs";
import {createScionCards} from "./features/interaction-cards/scion.mjs";
import {createGitLabInteractionAuthorization} from "./features/gitlab-authorization.mjs";

// Static imports remain until resource selection. Instantiate only compiled,
// allowed providers after the scope's capability snapshot is known.
export function createSelectedPlatformCards(context, providers, connectionsUI) {
 const selected=new Set(providers.filter(p=>p.allowed).map(p=>p.provider)),factories=[];
 let scion=null;
 if(selected.has("lark"))factories.push(...createLarkCards(context));
 if(selected.has("gitlab"))factories.push(...createGitLabCards({...context,authorization:createGitLabInteractionAuthorization(context)}));
 if(selected.has("scion")){scion=createScionCards({...context,connectionsUI});factories.push(...scion.factories);}
 return {factories,scion};
}
