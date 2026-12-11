// A fragment keeps navigation inside the current origin and Space. Both parts
// identify the saved Room; a name or a reused room_id alone is insufficient.
export function parseRoomLink(href) {
  if (typeof href !== "string" || href.length > 2048) return null;
  const match = /^#room\/([^/?#]+)\/([a-f0-9]{32})$/.exec(href);
  if (!match) return null;
  try {
    const room_id = decodeURIComponent(match[1]);
    if (!room_id || /[\u0000-\u001f\u007f]/.test(room_id)) return null;
    return { room_id, room_instance: match[2] };
  } catch { return null; }
}
