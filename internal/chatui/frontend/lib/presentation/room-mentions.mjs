// Only whole, unambiguous names from the visible roster become recipients.
// Keep email addresses, unknown names and shortened identity labels literal.
export function roomMentions(text, members, label) {
  const aliases = new Map();
  for (const id of members) {
    const name = label(id);
    if (!name || /[\s…]/u.test(name)) continue;
    aliases.set(
      name,
      aliases.has(name) && aliases.get(name) !== id ? null : id,
    );
  }
  const matches = [];
  for (const m of text.matchAll(
    /(^|[\s（(，。！？、:：;；])[@＠]([\p{L}\p{N}_-]+)/gu,
  )) {
    const id = members.includes(m[2]) ? m[2] : aliases.get(m[2]);
    if (id)
      matches.push({
        id,
        start: m.index + m[1].length,
        end: m.index + m[0].length,
      });
  }
  return matches;
}
