// Only whole, unambiguous names from the visible roster become recipients.
// Keep email addresses, unknown names and shortened identity labels literal.
export function roomMentions(text, members, label, unknown = []) {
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
    const alias = aliases.get(m[2]);
    const id = members.includes(m[2]) && alias === undefined ? m[2] : alias;
    if (!id || (members.includes(m[2]) && id !== m[2])) {
      unknown.push(m[2]);
      continue;
    }
    if (id)
      matches.push({
        id,
        start: m.index + m[1].length,
        end: m.index + m[0].length,
      });
  }
  return matches;
}
