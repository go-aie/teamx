import { attachmentSummary } from "./attachment-drafts.mjs";

// Display labels never become routing keys.
const rawAgentName = member => member?.agent_name || member?.agent_id || member?.id || "";
// Old collaborations retain routing identities but share the current default label.
export const agentName = member => member?.agent_id === "collaboration-lead" && rawAgentName(member) === "collaboration-lead" ? "lead" : rawAgentName(member);
// Built-in labels are abbreviated for display; identities and custom names stay intact.
export function compactAgentName(member, members = []) {
  const name = rawAgentName(member);
  if (member?.agent_id === "collaboration-lead" && name === "collaboration-lead" &&
    !members.some(other => other.agent_id !== member.agent_id &&
      [agentName(other), other.agent_id].some(label => label?.toLocaleLowerCase() === "lead"))) return "lead";
  if (!/^worker-[0-9a-f]{32}$/.test(name)) return name;
  const peers = new Set(members.map(agentName));
  let length = 8;
  while (length < 32 && [...peers].some(other => other !== name && other.startsWith(name.slice(0, 7 + length)))) length++;
  return name.slice(0, 7 + length);
}
export function resolveAgentName(members, id, membership, fallback = id) {
  const member = members.find(m => m.agent_id === id && (!membership || m.membership_id === membership));
  return member ? compactAgentName(member, members) : fallback;
}

// Plain-text previews use the same bound identities as the message body.
export function messageDisplayText(message, label) {
  const text = message.text;
  if (!text.trim() && message.attachments?.length) return attachmentSummary(message.attachments);
  let end = 0, result = "";
  for (const at of message.mentions || []) {
    if (!Number.isSafeInteger(at.start) || !Number.isSafeInteger(at.end) || at.start < end || at.end <= at.start + 1 || at.end > text.length || text[at.start] !== "@") continue;
    result += text.slice(end, at.start) + "@" + label(at);
    end = at.end;
  }
  return result + text.slice(end);
}
