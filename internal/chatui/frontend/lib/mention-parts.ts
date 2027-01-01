import type { MentionTag } from "./drafts";

type Part = { text: string; id?: string };
export function splitMentions(draft: string, tags: MentionTag[]) {
  const parts: Part[] = [],
    preview: Part[] = [];
  let index = 0,
    group = 0,
    background = "";
  function add(text: string) {
    if (text) parts.push({ text });
    if (!preview.length) background = text.trim();
    else if (text.trim()) {
      for (let i = group; i < preview.length; i++)
        preview[i].text = text.trim();
      group = preview.length;
    }
  }
  for (const tag of tags) {
    add(draft.slice(index, tag.start));
    parts.push({ id: tag.id, text: "@" + tag.name });
    preview.push({ id: tag.id, text: "" });
    index = tag.start + tag.name.length + 1;
  }
  add(draft.slice(index));
  return { parts, preview, background, revision: tags[0]?.revision };
}

export function editTags(
  tags: MentionTag[],
  before: string,
  after: string,
  caret: number,
) {
  let left = 0;
  while (left < Math.min(caret, before.length) && before[left] === after[left])
    left++;
  const delta = after.length - before.length;
  const right = Math.max(left, caret - delta);
  return tags.flatMap((t) => {
    const next =
      t.start + t.name.length + 1 <= left
        ? t
        : t.start >= right
          ? { ...t, start: t.start + delta }
          : null;
    return next && after.startsWith("@" + next.name, next.start) ? [next] : [];
  });
}
