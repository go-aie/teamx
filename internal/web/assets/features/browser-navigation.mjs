// History contains opaque page positions only. Views and their exit handlers
// stay in memory; traversing history never replays a form or a write request.
export function createBrowserNavigation({ env, layers, root = () => ({id:"root"}), home = root, scope = () => "" }) {
  const { window } = env;
  const owner = `${Date.now()}-${Math.random()}`;
  let pages = [], position = 0, generation = 0, identity, pending = null;
  let mounted = false, scheduled = false, returning = false, desiredURL = null;
  let traversal = Promise.resolve();
  const supported = () => window.history?.pushState && window.history?.replaceState && window.history?.go;
  const valid = page => page && page.root.valid?.() !== false && page.layer?.valid?.() !== false;
  function read() {
    const route = root(), layer = layers().at(-1);
    return {root:route, layer, key:JSON.stringify([route.id, layer?.id])};
  }
  const state = page => ({teamxNavigation:{owner, generation, position:page.position}});
  function append(page) {
    page.position = ++position; pages.push(page);
    window.history.pushState(state(page), "");
  }
  function seed() {
    identity = scope(); generation++;
    pages = []; pending = null;
    const route = home(), base = {root:route, key:JSON.stringify([route.id, undefined]), position:0};
    position = 0; pages.push(base); window.history.replaceState(state(base), "");
    const next = read();
    if (next.root.id !== route.id) append({root:next.root, key:JSON.stringify([next.root.id, undefined])});
    if (next.layer) append(next);
  }
  function move(index) {
    const target = pages[index];
    const actual = window.history.state?.teamxNavigation;
    if (actual?.owner === owner && actual.generation === generation) position = actual.position;
    if (position === target.position) {
      pages.length = index + 1;
      window.history.replaceState(state(target), "");
      return;
    }
    pending = index;
    window.history.go(target.position - position);
  }
  function retain(visible) {
    const found = pages.findLastIndex(page => page.key === visible.key);
    const index = found >= 0 ? found : pages.length - 1;
    pages[index] = {...visible, position:pages[index].position}; move(index);
  }
  function syncNow() {
    if (!mounted || !supported() || returning || pending !== null) return;
    if (identity !== scope()) { seed(); return; }
    const next = read(), current = pages.at(-1);
    if (next.key === current.key) { Object.assign(current, next); return; }
    const previous = pages.findLastIndex(page => page.key === next.key && valid(page));
    // A page button already restored this parent. Consume the same history
    // entries as browser Back instead of recording the return as a new visit.
    const returningToParent = current.layer && next.root.id === current.root.id;
    if (previous >= 0 && (returningToParent || next.root.id === home().id)) { move(previous); return; }
    if (next.root.id !== current.root.id && next.layer) {
      append({root:next.root, key:JSON.stringify([next.root.id, undefined])});
    }
    append(next);
  }
  // A feature can return to a retained parent via asynchronous history.go.
  // Apply its URL only after that landing, so a stale parent hash cannot reopen
  // the object the feature just closed.
  function flushURL() {
    if(!desiredURL || pending!==null || returning)return;
    const update=desiredURL;
    if(update.valid()===false || update.key!==read().key){desiredURL=null;return;}
    desiredURL=null;window.history?.replaceState?.(window.history.state,"",update.url);
  }
  function replaceURL(url,valid=()=>true) {
    desiredURL={url,valid,key:read().key};
    if(!mounted || !supported()){queueMicrotask(flushURL);return;}
    sync();
  }
  function sync() {
    if (!mounted || scheduled) return;
    scheduled = true;
    // Feature handlers may close a menu and open a detail in the same event.
    // Record the completed transition, not its intermediate DOM states.
    queueMicrotask(() => { scheduled = false; syncNow(); flushURL(); });
  }
  async function returnTo(index) {
    const epoch = generation;
    returning = true;
    try {
      // Invalid destinations and surfaces no longer retained by their owner
      // are skipped. The route below them supplies the conversation fallback.
      for (let attempts = 0; attempts < 64; attempts++) {
        if (identity !== scope() || generation !== epoch) { seed(); return; }
        while (index > 0 && !valid(pages[index])) index--;
        const target = pages[index], visible = read();
        if (visible.key === target.key && valid(target)) { move(index); return; }
        if (visible.layer) {
          try { await visible.layer.close(); }
          catch { /* The feature owns its error feedback; retain a blocked view. */ }
          // Dialog close events can restore another detail asynchronously.
          await Promise.resolve();
          if (identity !== scope()) { seed(); return; }
          const after = read();
          if (after.key === visible.key) {
            // Saving or another exit guard blocked Back. Restore the current
            // browser position without adding a duplicate history entry.
            retain(after);
            return;
          }
          if (after.layer && after.root.id === target.root.id &&
              !pages.some(page => page.key === after.key)) {
            // An owner can restore a local parent that predates navigation
            // tracking (for example a detail opened during startup).
            retain(after); return;
          }
          continue;
        }
        if (target.layer || !valid(target)) { if (index > 0) { index--; continue; } }
        else if (target.root.restore) {
          const restored = await target.root.restore();
          if (identity !== scope()) { seed(); return; }
          if (restored !== false && read().key === target.key) { move(index); return; }
          if (index > 0) { index--; continue; }
        }
        // No usable previous page: try a retained conversation, then home.
        const conversation = pages.findLastIndex(page => !page.layer && page.root.conversation && valid(page) && page.key !== visible.key);
        if (conversation >= 0 && conversation !== index) { index = conversation; continue; }
        await home().restore?.();
        const fallback = read();
        pages[0] = {...fallback, position:pages[0].position}; move(0); return;
      }
      retain(read());
    } finally {
      returning = false; sync();
    }
  }
  async function pop(event) {
    if (identity !== scope()) { seed(); return; }
    const destination = event.state?.teamxNavigation;
    const actual = window.history.state?.teamxNavigation;
    // Several gestures can land while an asynchronous exit is settling. Only
    // reconcile the latest landing; deltas always use the live browser cursor.
    if (destination?.owner === owner && actual?.owner === owner &&
        (destination.generation !== actual.generation || destination.position !== actual.position)) return;
    if (!destination || destination.owner !== owner || destination.generation !== generation) {
      // Older/reloaded entries carry no restorable form state.
      seed();
      return;
    }
    position = destination.position;
    if (pending !== null) {
      const index = pending;
      if (pages[index]?.position !== position) { move(index); return; }
      pending = null; pages.length = index + 1; sync(); return;
    }
    const index = pages.findIndex(page => page.position === position);
    if (index < 0 || position >= pages.at(-1).position) {
      // Forward must not reopen an editor, authorization flow or old dialog.
      move(pages.length - 1); return;
    }
    await returnTo(index);
  }
  function mount() {
    mounted = true;
    if (!supported()) return;
    seed();
    window.addEventListener("popstate", event => {
      traversal = traversal.then(() => pop(event));
      return traversal;
    });
    if (env.MutationObserver) new env.MutationObserver(sync).observe(env.document.body, {
      attributes:true, subtree:true, attributeFilter:["open", "hidden", "class"]
    });
  }
  return {mount, sync, replaceURL};
}
