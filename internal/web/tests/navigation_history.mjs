// An asynchronous History implementation for application/navigation tests.
export function installHistory(window, initial = null) {
  const entries = [initial], moves = [];
  let index = 0, pushes = 0;
  const history = {
    get state() { return entries[index]; },
    get index() { return index; },
    get pushes() { return pushes; },
    moves,
    replaceState(value) { entries[index] = structuredClone(value); },
    pushState(value) { entries.splice(index + 1); entries.push(structuredClone(value)); index++; pushes++; },
    go(delta) {
      moves.push(delta);
      queueMicrotask(() => {
        const next = index + delta;
        if (next < 0 || next >= entries.length) return;
        index = next;
        void window.emit("popstate", {state:entries[index]});
      });
    },
    back() { history.go(-1); },
    forward() { history.go(1); },
  };
  window.history = history;
  return history;
}
