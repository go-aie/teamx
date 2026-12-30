import { createAssistantIcon, createUserIcon } from "./icons.mjs";

const legacyTones = ["sage", "blue", "violet", "amber", "cyan"];

const icons = {circle:"圆形", square:"圆角方形", triangle:"圆角三角形", hexagon:"圆角六边形", drop:"水滴", flower:"花瓣", cloud:"云朵", pebble:"卵石"};
const colors = {
  slate:"石墨黑", amber:"栗棕", coral:"朱红", orange:"橙色", gold:"金黄", grass:"草绿",
  sage:"松绿", cyan:"青绿", sky:"天蓝", blue:"靛蓝", violet:"紫罗兰", rose:"玫红"
};

function identityTone(id) {
  let hash = 0;
  for (const char of id) hash = (Math.imul(hash, 31) + char.codePointAt(0)) >>> 0;
  return legacyTones[hash % legacyTones.length];
}

// Identity colors are stable across Rooms, lists and message history.
export function renderAvatar(document, avatar, { kind, id = "", roomID = "", provider = "", label, direct = false, defaultAssistant = false, appearance, name = id }) {
  avatar.classList.add("avatar");
  avatar.classList.toggle("direct-avatar", kind === "agent" && direct);
  for (const [name, match] of [["user-avatar", "human"], ["agent-avatar", "agent"], ["integration-avatar", "integration"]]) {
    avatar.classList.toggle(name, kind === match);
  }
  // The same assistant role can have many independent private conversations.
  const color = direct && Object.hasOwn(colors, appearance?.color) ? appearance.color : identityTone(direct && roomID ? roomID : id);
  avatar.dataset.avatarTone = kind === "agent" ? defaultAssistant ? "assistant" : color : "";
  avatar.dataset.avatarProvider = kind === "integration" && label ? provider : "";
  avatar.replaceChildren();
  if (kind === "human") avatar.append(createUserIcon(document));
  else if (kind === "agent" && direct) avatar.append(createAssistantIcon(document, appearance?.icon));
  else avatar.textContent = kind === "integration" ? label || Array.from(provider || id).slice(0, 2).join("").toUpperCase()
    : Array.from(name).slice(0, 2).join("").toUpperCase();
}

// Start with a less common color, and keep the preview fixed across catalog refreshes.
export function prepareAvatarPicker(document, $, rooms) {
  const usage = new Map(Object.keys(colors).map(color => [color, 0]));
  for (const room of rooms) {
    const color = room.avatar?.color || identityTone(room.room_id);
    if (usage.has(color)) usage.set(color, usage.get(color) + 1);
  }
  const [color] = [...usage.keys()].sort((a, b) => usage.get(a) - usage.get(b));
  const appearance = {icon:"circle", color};
  const samples = [];
  function preview() {
    renderAvatar(document, $("avatar-preview"), {kind:"agent", direct:true, appearance});
    for (const sample of samples) sample.dataset.avatarTone = appearance.color;
  }
  function choices(group, key, options) {
    group.replaceChildren();
    for (const [value, name] of Object.entries(options)) {
      const label = document.createElement("label");
      const radio = document.createElement("input");
      radio.type = "radio";
      radio.name = "avatar-" + key;
      radio.value = value;
      radio.setAttribute("aria-label", name);
      radio.checked = appearance[key] === value;
      radio.addEventListener("change", () => {
        appearance[key] = value;
        preview();
      });
      const sample = document.createElement("span");
      sample.className = "avatar agent-avatar direct-avatar";
      if (key === "icon") {
        sample.append(createAssistantIcon(document, value));
        samples.push(sample);
      } else sample.dataset.avatarTone = value;
      label.title = name;
      label.append(radio, sample);
      group.append(label);
    }
  }
  choices($("avatar-icons"), "icon", icons);
  choices($("avatar-colors"), "color", colors);
  preview();
  return appearance;
}
