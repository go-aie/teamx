// Code generated from platform-contributions.mjs.tmpl; DO NOT EDIT.
import {createLarkCards} from "./features/interaction-cards/lark.mjs";
import {createGitLabCards} from "./features/interaction-cards/gitlab.mjs";
import {createScionCards} from "./features/interaction-cards/scion.mjs";
import {createGitLabInteractionAuthorization} from "./features/gitlab-authorization.mjs";

import {createGmailCards} from "./features/interaction-cards/gmail.mjs";

// Generated static imports follow the build selection. Instantiate allowed
// providers after the scope's capability snapshot is known.
export function createSelectedPlatformCards(context, providers, connectionsUI) {
 const selected=new Set(providers.filter(p=>p.allowed).map(p=>p.provider)),factories=[];
 let scion=null;
 if(selected.has("lark"))factories.push(...createLarkCards(context));
 if(selected.has("gitlab"))factories.push(...createGitLabCards({...context,authorization:createGitLabInteractionAuthorization(context)}));
 if(selected.has("scion")){scion=createScionCards({...context,connectionsUI});factories.push(...scion.factories);}
 if(selected.has("gmail"))factories.push(...createGmailCards(context));
 return {factories,scion};
}

import {gitlabMessages} from "./features/notification-gitlab.mjs";
import {larkMessages} from "./features/notification-lark.mjs";
import {scionMessages} from "./features/notification-scion.mjs";

import {gmailMessages} from "./features/notification-gmail.mjs";
import {createGmailNotificationPresentation,gmailNotificationDescription} from "./features/gmail-notifications.mjs";

export function describeSelectedPollingNotification(provider,config) {
 if(provider==="gmail")return gmailNotificationDescription(config);
 return null;
}

export function createSelectedPollingPresentation(provider,context) {
 if(provider==="gmail")return createGmailNotificationPresentation(context);
 return null;
}

const messageContributions = [gmailMessages, gitlabMessages, larkMessages, scionMessages, ];

// Read the current scope's existing Catalog projection; no account queries or
// separate selection state. `allowed` restricts actions, not saved facts.
export function createSelectedPlatformMessages(providers, contributions = messageContributions) {
  const ids = new Set();
  for (const contribution of contributions) {
    if (!contribution.provider || ids.has(contribution.provider)) throw Error(`duplicate message provider: ${contribution.provider}`);
    ids.add(contribution.provider);
  }
  const metadata = source => (providers() || []).find(p => p.provider === source?.provider);
  const selected = source => metadata(source) && contributions.find(c => c.provider === source.provider);
  function participant(source, person) {
    if (!person) return "未知发送者";
    return selected(source)?.participant?.(person) || person.name || person.id?.value || "未知发送者";
  }
  return {
    present(source = {}, item = source) {
      const context = item.conversation || item.context;
      const contribution = selected(source);
      return {
        title:`${source.provider || "未知平台"} / ${source.channel || "未知频道"}`,
        sender:item.sender ? participant(source,item.sender) : "",
        context:context && {label:context.name || "会话名称未获取",url:context.url},
        unavailable:!contribution,
        ...contribution?.present?.(source,item,metadata(source)),
        avatarLabel:contribution?.avatarLabel,
      };
    },
    participant,
    markdownOptions(info, operator, source, locator) {
      return selected(source)?.markdownOptions?.(info,operator,source,locator);
    },
  };
}

import {createLarkSettings,legacySelectionProvider,resetPreservationDetail} from "./features/lark-settings.mjs";
import {createGitLabSettings} from "./features/gitlab-settings.mjs";
import {createScionSettings} from "./features/scion-settings.mjs";
import {createPlatformSettingsRole} from "./features/platform-settings.mjs";
import {spaceCapabilities} from "./space-context.mjs";

import {createGmailSettings} from "./features/gmail-settings.mjs";

// Select all platform forms at this same static assembly point.
// No second registry or selection state: read the current Catalog projection.
export function createSelectedPlatformSettings(context) {
  const lark = createLarkSettings(context);
  const scion = createScionSettings(context);
  const source = createGitLabSettings(context);
  const gmail = createGmailSettings(context);
  const entries = [
    {provider:"lark", role:"profile", settings:lark},
    {provider:"scion", role:"repository", settings:scion},
  ];
  const ids = new Set();
  for (const entry of entries) {
    if (!entry.provider || ids.has(entry.provider) || !["repository","profile"].includes(entry.role)) throw Error("duplicate or invalid settings contribution");
    ids.add(entry.provider);
  }
  return {
    source,
    role:name => createPlatformSettingsRole(entries.filter(entry => entry.role === name),context,name==="profile" ? lark.connection : scion.connection),
    repositoryAuthorizationKey:"scion-card",
    authorizationReaders:[["gitlab",source.connection,()=>source.connection.authorization],["lark",lark.connection,()=>context.connectionsUI.platforms.auth],["scion",scion.connection,()=>context.connectionsUI.platforms.repositoryAuth],],
    reconcile(providers, identity) {
      gmail.reconcile(providers.some(p => p.provider === "gmail" && p.allowed), JSON.stringify(identity));
      source.reconcile(providers.some(p => p.provider === "gitlab" && p.allowed) && spaceCapabilities().gitlab !== false, JSON.stringify(identity));

      for (const entry of entries) entry.settings.reconcile(providers.some(p => p.provider === entry.provider && p.allowed) && spaceCapabilities()[entry.provider] !== false, JSON.stringify(identity));
    },
  };
}

// Absent providers keep the shared coordinator API inert; no platform imports,
// DOM, state, requests or notification readers are created.
function emptySettings(methods) {
  return {connection:{supports:()=>false,separateNotifications:()=>false,backend:()=>null,...Object.fromEntries(methods.map(name=>[name,()=>undefined]))},notifications:null,reconcile(){}};
}

function emptySourceConnection(){return {isSelected:()=>false,supports:()=>false,option:()=>null,...Object.fromEntries(["readAuthorization","restoreAuthorization","resetApplicationEditor","setScopes","discover","renderAccount","cancel","editApplication","begin","clearConfirmation","setupFeedback","start","renderSave","configure","renderForm","resetForm","clearSecret","dismissConfirmation","hasApplicationDraft","resetApplicationSelection","backend","clearWorkspaceState"].map(name=>[name,()=>undefined]))}}

export const selectedLegacySelectionProvider = legacySelectionProvider;
export function selectedResetPreservationDetail(capabilities) { return resetPreservationDetail(capabilities); }
