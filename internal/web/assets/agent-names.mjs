import { imageSummary } from "./attachment-drafts.mjs";

// Display labels never become routing keys.
export const agentName = member => member?.agent_name || member?.agent_id || member?.id || "";
// Only generated worker labels are abbreviated; identities and custom names stay intact.
export function compactAgentName(member, members = []) {
  const name = agentName(member);
  if (!/^worker-[0-9a-f]{32}$/.test(name)) return name;
  const peers = new Set(members.map(agentName));
  let length = 8;
  while (length < 32 && [...peers].some(other => other !== name && other.startsWith(name.slice(0, 7 + length)))) length++;
  return name.slice(0, 7 + length);
}
export function resolveAgentName(members, id, membership, fallback = id) {
  const member = members.find(m => m.agent_id === id && (!membership || m.membership_id === membership));
  return member ? agentName(member) : fallback;
}

// Plain-text previews use the same bound identities as the message body.
export function messageDisplayText(message, label) {
  const text = message.text;
  if (!text.trim() && message.attachments?.length) return imageSummary(message.attachments.length);
  let end = 0, result = "";
  for (const at of message.mentions || []) {
    if (!Number.isSafeInteger(at.start) || !Number.isSafeInteger(at.end) || at.start < end || at.end <= at.start + 1 || at.end > text.length || text[at.start] !== "@") continue;
    result += text.slice(end, at.start) + "@" + label(at);
    end = at.end;
  }
  return result + text.slice(end);
}
