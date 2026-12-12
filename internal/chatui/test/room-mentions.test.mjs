import assert from "node:assert/strict";
import test from "node:test";
import { roomMentions } from "../frontend/lib/presentation/room-mentions.mjs";
test("room mentions use only whole visible names or exact IDs", () => {
  const names = { a: "review", b: "核对", c: "same", d: "same", e: "123…" };
  const text =
    "写给 x@review.com，@review：请和 ＠核对 一起看。 @same @review-more @unknown @a";
  const matches = roomMentions(text, Object.keys(names), (id) => names[id]);
  assert.deepEqual(
    matches.map((m) => m.id),
    ["a", "b", "a"],
  );
  assert.deepEqual(
    matches.map((m) => text.slice(m.start, m.end)),
    ["@review", "＠核对", "@a"],
  );
});
test("ambiguous aliases and alias/ID collisions require an explicit choice", () => {
  const names = { a: "B", b: "c", c: "same", d: "same" };
  const unknown = [];
  assert.deepEqual(
    roomMentions(
      "@c @same @missing mail@example.org",
      Object.keys(names),
      (id) => names[id],
      unknown,
    ),
    [],
  );
  assert.deepEqual(unknown, ["c", "same", "missing"]);
});
