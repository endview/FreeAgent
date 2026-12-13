// Loopback-only synthetic workbench for inspecting the production bundle.
const path = require("node:path");
const fs = require("node:fs");
const http = require("node:http");
const { snapshot } = require("../test/fixtures/core-contract.json");
const chat = { ...snapshot.view.conversation, title: "移动端性能复盘" };
const members = ["a", "b", "c"];
const names = { a: "主工作站", b: "性能分析师", c: "发布评审" };
const report = { id: "perf", name: "移动端回归报告.md", bytes: 864 };
const posts = [
  {
    owner: "a",
    kind: "human",
    targets: ["b", "c"],
    material: report,
    use_tools: true,
    text: "对比两次测试的数据，首屏速度达标了吗？还有哪些发布风险？",
  },
  {
    owner: "b",
    kind: "agent",
    text: "**首屏达标了。** 最新一轮 LCP 从 3.42 秒降到 2.18 秒，比目标快 0.32 秒。\n\n| 指标 | 上一版 | 当前版 |\n| --- | ---: | ---: |\n| LCP | 3.42 s | 2.18 s |\n| INP | 242 ms | 166 ms |",
    used_tools: ["room_material_read"],
  },
  {
    owner: "c",
    kind: "agent",
    text: "建议先做小流量发布。报告只给了整体数据，缺少弱网和低端机的分组样本，暂时不能判断这两组是否达标。",
    used_tools: ["room_search", "room_material_read"],
  },
].map((p, i) => ({ ...p, sequence: i + 1, id: String(i + 1) }));

function fixture(empty = false, legacyPortraits = false) {
  const ids = empty ? ["a"] : members;
  return {
    environment: {
      environment: "studio",
      workspace: chat.workspace,
      default_model: "echo",
      models: { echo: { model: "示例模型", capabilities: {} } },
    },
    spaces: [
      { id: "local", source: "local", title: "工作空间", permission: "ask" },
      {
        id: "discussion",
        source: "local",
        title: "讨论空间",
        permission: "ask",
      },
    ],
    chats: { items: [chat], has_more: false },
    ["chats/" + chat.id]: snapshot,
    "attach/inputs": { entries: [] },
    "attach/coordination": {
      enabled: true,
      rooms: true,
      room_tools: true,
      space_id: "discussion",
      revision: 1,
    },
    "group-room": empty
      ? { state: "unpaired" }
      : {
          state: "ready",
          group_id: "team",
          revision: 1,
          self: "a",
          owner: "a",
          members,
          paired: members,
          member_names: names,
          member_avatars: legacyPortraits ? { a: "gpt", b: "claude", c: "gemini" } : {},
        },
    "group-room/posts": {
      posts: structuredClone(posts),
      revision: 1,
      more: false,
    },
    "group-room/materials": { items: [report] },
    instances: {
      local: true,
      enabled: true,
      supported: true,
      requests: [],
      revision: 1,
      settings: { workspace_root: "D:/Workspace", public_names: [] },
      defaults: {
        model_id: "示例模型",
        model_source: "local",
        workspace_root: "D:/Workspace",
        suggested_name: "review",
      },
      instances: ids.map((id, i) => ({
        core_id: id,
        name: ["default", "performance", "review"][i],
        display_name: names[id],
        avatar_id: legacyPortraits
          ? ["gpt", "claude", "gemini"][i]
          : ["", "analytics", "review"][i],
        state: "running",
        model: ["GPT-5", "Sonnet 4.5", "Gemini 3 Pro"][i],
        paired: !empty,
        receiving: i === 1,
        named: i !== 0,
        current: i === 0,
      })),
    },
  };
}

function preview(empty = false, legacyPortraits = false) {
  const data = fixture(empty, legacyPortraits);
  const server = http.createServer((req, res) => {
    const url = new URL(req.url, "http://127.0.0.1");
    const p = url.pathname;
    res.setHeader("Cache-Control", "no-store");
    if (p === "/browser-check.js") {
      res.setHeader("Content-Type", "text/javascript");
      return res.end();
    }
    if (
      p === "/" ||
      p === "/favicon.svg" ||
      /^\/assets\/[\w-]+\.[\w.-]+$/.test(p)
    ) {
      const file = path.join(
        __dirname,
        "../dist",
        p === "/" ? "index.html" : p,
      );
      res.setHeader(
        "Content-Type",
        {
          ".js": "text/javascript",
          ".css": "text/css",
          ".html": "text/html; charset=utf-8",
          ".svg": "image/svg+xml",
          ".webp": "image/webp",
        }[path.extname(file)] || "application/octet-stream",
      );
      return fs
        .createReadStream(file)
        .on("error", () => {
          res.statusCode = 404;
          res.end();
        })
        .pipe(res);
    }
    if (p === "/api/events") {
      res.writeHead(200, { "Content-Type": "text/event-stream" });
      return res.write(": demo\n\n");
    }
    res.setHeader("Content-Type", "application/json");
    const roomAvatar =
      p === "/api/group-room/member-avatar" && req.method === "PUT";
    if (roomAvatar || (p === "/api/instances" && req.method === "POST")) {
      let raw = "";
      req.on("data", (part) => {
        if (raw.length < 4096) raw += part;
      });
      return req.on("end", () => {
        let body;
        try {
          body = JSON.parse(raw);
        } catch {}
        const room = data["group-room"];
        const host = data.instances.instances.find(
          (i) => i.core_id === body?.id,
        );
        if (
          !body ||
          ![
            "",
            "station",
            "code",
            "analytics",
            "research",
            "review",
            "writing",
            "gpt",
            "claude",
            "gemini",
            "deepseek",
            "grok",
            "qwen",
            "glm",
            "kimi",
            "minimax",
            "doubao",
          ].includes(body.avatar_id) ||
          (roomAvatar
            ? !room.members?.includes(body.member_id) ||
              body.avatar_revision !== (room.avatar_revision ?? 0)
            : !host ||
              body.action !== "avatar" ||
              body.revision !== (host.avatar_revision ?? 0))
        ) {
          res.statusCode = 409;
          return res.end(
            JSON.stringify({ error: "仅支持预览头像，请刷新后重试。" }),
          );
        }
        if (roomAvatar) {
          room.member_avatars[body.member_id] = body.avatar_id;
          room.avatar_revision = (room.avatar_revision ?? 0) + 1;
          data["group-room/posts"].avatar_revision = room.avatar_revision;
          return res.end(JSON.stringify(room));
        }
        host.avatar_id = body.avatar_id;
        host.avatar_revision = (host.avatar_revision ?? 0) + 1;
        res.end('{"saved":true}');
      });
    }
    if (req.method !== "GET" && p !== "/api/attach/coordination") {
      res.statusCode = 403;
      return res.end(JSON.stringify({ error: "本地预览，未连接真实 Core。" }));
    }
    if (p === "/api/group-room/materials" && url.searchParams.has("id"))
      return res.end(
        JSON.stringify({
          ...report,
          text: "移动端回归报告\nLCP 3.42 s → 2.18 s\nINP 242 ms → 166 ms",
        }),
      );
    res.end(JSON.stringify(data[p.slice(5)] ?? {}));
  });
  return server;
}
module.exports = preview;
if (require.main === module) {
  const port = Number(process.argv[2] || 13421);
  preview().listen(port, "127.0.0.1");
  preview(true).listen(port + 1, "127.0.0.1");
}
