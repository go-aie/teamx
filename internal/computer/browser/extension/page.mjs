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
  // Baidu's desktop homepage renders a separate editor outside its hidden form.
  const baidu = location.origin === "https://www.baidu.com" && location.pathname === "/";
  const baiduInput = node => baidu && node.matches("textarea#chat-textarea") && !node.form;
  const searchInput = node => baiduInput(node) || (node.name && (node.type === "search" ||
    node.matches('[role="searchbox"]') || node.form?.getAttribute("role") === "search" ||
    /^(q|query|search|keyword|wd)$/i.test(node.name)));
  const editable = node => node.matches("input,textarea") && ["text", "search", "textarea"].includes(node.type)
    && !node.readOnly && !node.matches(":disabled") && visible(node)
    && (!node.autocomplete || node.autocomplete === "off" || (node.autocomplete === "on" && searchInput(node)));

  // Never submit arbitrary forms, hidden fields, or prefilled values. Build
  // a GET for just the query we entered, using the observed search endpoint.
  const searchURL = button => {
    const form = button.form;
    const query = globalThis.teamxQuery;
    if (!query || !query.node.isConnected || !editable(query.node) || query.node.value !== query.text ||
        button.matches("[formaction],[formmethod],[formtarget]")) return;
    if (baiduInput(query.node) && !form && button.matches("button#chat-submit-button") &&
        button.innerText.trim() === "百度一下") {
      return location.origin + "/s?" + new URLSearchParams({wd:query.text});
    }
    if (!form || query.node.form !== form || form.method !== "get" || (form.target && form.target !== "_self") ||
        query.name !== query.node.name || query.action !== form.action || !searchInput(query.node)) return;
    const target = URL.parse(form.action);
    if (!target || target.origin !== location.origin || target.protocol !== location.protocol ||
        target.username || target.password) return;
    target.search = "";
    target.hash = "";
    target.searchParams.set(query.node.name, query.text);
    return target.href;
  };
  const kind = node => {
    if (!visible(node) || node.matches(":disabled")) return;
    if (node.matches('a[download]') && node.origin === location.origin && /\.(txt|csv|pdf|xlsx)$/i.test(node.download) && /^[a-zA-Z0-9_.-]{1,80}$/.test(node.download) && !node.username && !node.password) return "download";
    if (node.type === "submit" && searchURL(node)) return "click";
    if (node.matches('button[type="button"]')) return "click";
    if (editable(node)) return "input";
  };

  // Search suggestions and unrelated updates must not invalidate an unchanged
  // editor or deterministic GET. Keep the snapshot inside the isolated world.
  const searchSnapshot = node => {
    if (node.type === "submit") {
      const target = searchURL(node);
      return target && JSON.stringify([target, node.innerText, node.value, node.getAttribute("aria-label")]);
    }
    if (editable(node) && searchInput(node)) {
      return JSON.stringify([node.id, node.name, node.type, node.value, node.form?.action,
        node.form?.method, node.placeholder, node.getAttribute("aria-label"), node.labels?.[0]?.innerText]);
    }
  };

  if (op === "read") {
    const elements = new Map();
    const controls = [];
    for (const node of document.querySelectorAll("input,textarea,button,a[download]")) {
      const action = kind(node);
      if (!action) continue;
      const id = crypto.randomUUID();
      elements.set(id, {node, search:searchSnapshot(node)});
      const label = baiduInput(node) ? "百度搜索" : node.getAttribute("aria-label") || node.labels?.[0]?.innerText || (action === "input" ? node.placeholder || node.name : node.innerText || node.value);
      controls.push({ref: id, action, label: (label || "").slice(0, 100)});
      if (controls.length === 20) break;
    }
    const lines = [];
    for (const node of document.querySelectorAll("h1,h2,h3,p,output")) {
      if (visible(node) && !node.querySelector("input,textarea,select")) lines.push(node.innerText.slice(0, 256));
      if (lines.length === 12) break;
    }
    const observer = new MutationObserver(() => {
      for (const [id, item] of elements) if (!item.search) elements.delete(id);
      observer.disconnect();
    });
    observer.observe(document, {subtree: true, childList: true, attributes: true, characterData: true});
    globalThis.teamxObservation = {elements, observer};
    return {ok: true, lines, controls};
  }

  const item = previous?.elements.get(ref);
  const node = item?.node;
  if (!node?.isConnected || kind(node) !== op || item.search !== searchSnapshot(node)) {
    return {error: "observe_again"};
  }
  if (op === "download") return {ok:true, download:{url:node.href, name:node.download}};
  if (op === "input") {
    globalThis.teamxQuery = text && searchInput(node)
      ? {node, text, name:node.name, action:node.form?.action} : undefined;
    node.value = text;
    node.dispatchEvent(new Event("input", {bubbles: true}));
  } else if (op === "click") {
    if (node.type === "submit") return {ok:true, navigate:searchURL(node)};
    node.click();
  } else {
    return null;
  }
  return {ok: true};
}
