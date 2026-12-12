// Serialized by chrome.scripting. Keep the element identities inside this
// document's isolated world. The host receives single-use references only.
export function workPage(url, op, ref, text) {
  if (window !== top || location.href !== url || document.readyState !== "complete") return null;
  if (op === "open") return {ok: true};

  const previous = globalThis.teamxObservation;
  delete globalThis.teamxObservation;
  previous?.observer.disconnect();

  const visible = node => node.checkVisibility({checkVisibilityCSS: true, checkOpacity: true})
    && node.getClientRects().length > 0 && !node.closest("[inert], [hidden]");
  const kind = node => {
    if (!visible(node) || node.matches(":disabled")) return;
    if (node.matches('a[download]') && node.origin === location.origin && /\.(txt|csv|pdf|xlsx)$/i.test(node.download) && /^[a-zA-Z0-9_.-]{1,80}$/.test(node.download) && !node.username && !node.password) return "download";
    if (node.matches('button[type="button"]')) return "click";
    if (node.matches("input,textarea") && ["text", "search", "textarea"].includes(node.type)
        && !node.readOnly && !node.autocomplete) return "input";
  };

  if (op === "read") {
    const elements = new Map();
    const controls = [];
    for (const node of document.querySelectorAll("input,textarea,button,a[download]")) {
      const action = kind(node);
      if (!action) continue;
      const id = crypto.randomUUID();
      elements.set(id, node);
      const label = node.getAttribute("aria-label") || node.labels?.[0]?.innerText || (["click","download"].includes(action) ? node.innerText : "");
      controls.push({ref: id, action, label: (label || "").slice(0, 100)});
      if (controls.length === 20) break;
    }
    const lines = [];
    for (const node of document.querySelectorAll("h1,h2,p,output")) {
      if (visible(node) && !node.querySelector("input,textarea,select")) lines.push(node.innerText.slice(0, 256));
      if (lines.length === 12) break;
    }
    const observer = new MutationObserver(() => {
      elements.clear();
      observer.disconnect();
    });
    observer.observe(document, {subtree: true, childList: true, attributes: true, characterData: true});
    globalThis.teamxObservation = {elements, observer};
    return {ok: true, lines, controls};
  }

  const node = previous?.elements.get(ref);
  if (!node?.isConnected || kind(node) !== op) return {error: "observe_again"};
  if (op === "download") return {ok:true, download:{url:node.href, name:node.download}};
  if (op === "input") {
    node.value = text;
    node.dispatchEvent(new Event("input", {bubbles: true}));
  } else if (op === "click") {
    node.click();
  } else {
    return null;
  }
  return {ok: true};
}
