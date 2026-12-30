// Match validSpaceID and the canonical unpadded encoding of 32 random bytes.
export function validShareFragment(value) {
  return typeof value === "string" && /^v1\.[0-9a-f]{32}\.[A-Za-z0-9_-]{42}[AEIMQUYcgkosw048]$/.test(value);
}

const key = "teamx.share-login";
export function rememberShare(fragment) {
  try {
    sessionStorage.removeItem(key);
    if (!validShareFragment(fragment)) return false;
    sessionStorage.setItem(key, JSON.stringify({fragment, until:Date.now() + 5 * 60_000}));
    return true;
  } catch { return false; }
}

export function resumeShare() {
  try {
    const saved = sessionStorage.getItem(key);
    sessionStorage.removeItem(key);
    const entry = JSON.parse(saved);
    if (entry?.until > Date.now() && validShareFragment(entry.fragment)) return entry.fragment;
  } catch { /* A missing target must never fall through to personal entry. */ }
  return "";
}
