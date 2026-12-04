// Fixed settings capabilities from the selected static assembly. The current
// form, saved connection or notification source supplies identity; an unknown
// identity never borrows the first contribution in a role.
export function createPlatformSettingsRole(entries, context, absent = {}) {
  const {workspaceUI} = context;
  const matches = (entry, item) => entry.settings.connection.supports?.(item);
  const exact = item => {
    const found = entries.filter(entry => matches(entry, item));
    if (found.length > 1) throw Error("ambiguous settings contribution");
    return found[0]?.settings;
  };
  const form = () => {
    const found = entries.filter(entry => entry.settings.connection.isSelected?.());
    if (found.length > 1) throw Error("ambiguous settings form");
    return found[0]?.settings;
  };
  const notification = () => {
    const ws = workspaceUI.workspaceView;
    if (!ws?.notificationPlatformID) return form();
    const item = ws.allPlatforms?.find(item => item.id === ws.notificationPlatformID)
      || ws.allSubscriptions?.find(item => item.platform_id === ws.notificationPlatformID);
    return item ? exact(item) : undefined;
  };
  const connection = {
    supports:item => !!exact(item),
    isSelected:() => !!form(),
    options:() => entries.flatMap(entry => entry.settings.connection.options?.() || (entry.settings.connection.option?.() ? [entry.settings.connection.option()] : [])),
    optionProvider:value => {
      const entry = entries.find(entry => entry.settings.connection.options?.().some(option => option.value === value) || matches(entry,value));
      return entry?.settings.connection.optionProvider?.(value) || entry?.provider;
    },
    forProvider:provider => entries.find(entry => entry.provider === provider)?.settings,
    all:() => entries.map(entry => entry.settings),
  };
  const explicit = new Set(["label","detail","optionValue","profileChanged","separateNotifications","saveProfile","backend"]);
  const broadcast = new Set(["restoreAuthorization","renderForm","resetForm","clearSecret","clearConfirmation","clearScionConfirmation","clearLarkConfirmation","clearLarkAuthView","resetLarkSetup","closeLarkControls","cancel","cancelLarkAuth","capabilities","acceptCapabilities"]);
  const names = new Set([...Object.keys(absent), ...entries.flatMap(entry => Object.keys(entry.settings.connection))]);
  for (const name of names) {
    if (name in connection || ["option","channel","onboardingHint"].includes(name)) continue;
    if (broadcast.has(name)) connection[name] = (...args) => {
      const results = entries.map(entry => entry.settings.connection[name]?.(...args));
      return results.some(result => result?.then) ? Promise.all(results) : undefined;
    };
    else connection[name] = (...args) => (explicit.has(name) ? exact(args[0]) : form())?.connection[name]?.(...args);
  }
  Object.defineProperties(connection, {
    notifications:{enumerable:true,get:() => notification()?.notifications},
    channel:{enumerable:true,get:() => notification()?.connection.channel},
    onboardingHint:{enumerable:true,get:() => form()?.connection.onboardingHint || ""},
  });
  return connection;
}
