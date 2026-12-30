// Run before styles and application startup, including on the sign-in and recovery pages.
(() => {
  // This preference belongs to the browser, outside individual Space caches.
  const key = "teamx:theme";
  const system = window.matchMedia("(prefers-color-scheme: dark)");
  function readPreference() {
    try {
      const value = localStorage.getItem(key);
      if (value === "light" || value === "dark") return value;
    } catch { /* Storage can be blocked. */ }
    return "system";
  }

  let preference = readPreference();
  function apply() {
    const root = document.documentElement;
    const theme = preference === "system" ? (system.matches ? "dark" : "light") : preference;
    const previous = root.dataset.theme;
    if (previous === theme) return;
    root.dataset.theme = theme;
    if (!previous) return;

    // Settle interaction colors before the new background paints, without interrupting motion.
    for (const animation of document.getAnimations()) {
      const property = animation.transitionProperty;
      if (property?.endsWith("color") || property === "fill" || property === "stroke" || property === "box-shadow") {
        animation.finish();
      }
    }
  }
  apply();
  system.addEventListener("change", apply);

  function syncPicker() {
    for (const choice of document.querySelectorAll("#theme-preference input")) {
      choice.checked = choice.value === preference;
    }
  }
  document.addEventListener("DOMContentLoaded", () => {
    const picker = document.getElementById("theme-preference");
    if (!picker) return;
    syncPicker();
    picker.addEventListener("change", event => {
      preference = event.target.value;
      apply();
      try {
        if (preference === "system") localStorage.removeItem(key);
        else localStorage.setItem(key, preference);
      } catch { /* Keep the selection for this page. */ }
    });
  });
  window.addEventListener("storage", event => {
    if (event.key !== key && event.key !== null) return;
    preference = readPreference();
    apply();
    syncPicker();
  });
})();
