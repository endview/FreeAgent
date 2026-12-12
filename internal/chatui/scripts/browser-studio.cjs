// Production bundle, isolated HTTP fixtures. No running Core or database required.
const assert = require("node:assert/strict");
const { chromium } = require("playwright");
const path = require("node:path");
const fs = require("node:fs");
const snapshot = structuredClone(
  require("../test/fixtures/core-contract.json").snapshot,
);
const chat = snapshot.view.conversation;
const run = snapshot.view.turns[0];
const file = {
  id: "sample",
  name: "分析.md",
  mime: "text/markdown",
  bytes: 100,
};
run.attachments = [file];
run.messages[1].raw = "## 结论\n\n本轮完成";
run.sources = [{ title: "工作区记录" }];
run.activity = Array.from({ length: 6 }, (_, i) => ({
  key: "op-" + i,
  kind: "tool",
  name: "file_read",
  target: "report-" + i + ".md",
  sequence: i + 1,
  status: "finished",
  duration_ms: 75,
  text: "证据 " + i,
}));
const origin = "http://127.0.0.1:8094";
const endpoint = origin + "/?chat=" + chat.id;
const outgoing = [0, 1].map((i) => ({
  target: "执行方 " + i,
  request_key: "task-" + i,
  task: { instructions: "核对第 " + i + " 份报告" },
  state: "pending",
  delivered: i === 1,
}));
const data = {
  "group-room": {
    state: "ready",
    group_id: "sample",
    revision: 1,
    self: "a",
    owner: "a",
    members: ["a", "b"],
    member_names: { a: "工作站 A", b: "校对助手" },
  },
  keys: { profiles: [], presets: [], revision: 1 },
  skills: { skills: [] },
  extensions: { extensions: [] },
  mcp: { servers: [] },
  instances: { supported:true,local:true,enabled:true,instances:[],requests:[],mailboxes:[],revision:1 },
  "group-room/materials":{items:[]},
  "group-room/posts": {
    revision: 1,
    posts: [
      {
        id: "one",
        sequence: 1,
        owner: "a",
        kind: "human",
        targets: ["b"],
        text: "请复核移动端的性能对比数据。",
      },
      {
        id: "two",
        sequence: 2,
        owner: "b",
        kind: "agent",
        text: "首屏加载时间缩短 1.24 秒，三项核心指标均已达标。",
        used_tools: ["room_search"],
      },
    ],
  },
  environment: {
    environment: "studio",
    default_model: "echo",
    workspace: chat.workspace,
    models: { echo: { model: "测试模型", capabilities: {} } },
  },
  chats: { items: [chat], has_more: false },
  spaces: [
    { id: "local", source: "local", title: "工作空间", permission: "ask" },
  ],
  ["chats/" + chat.id]: snapshot,
  ["chats/" + chat.id + "/activity"]: {
    items: run.activity,
    run_id: run.key,
    total: 6,
  },
  "attach/context": { window: { tokens: 128000, byte_limit: 512000 } },
  "attach/inputs": { entries: [] },
  "attach/unresolved": [],
  "attach/deliveries": [],
  "attach/mailbox": {
    settings: { revision: 1 },
    outgoing,
    members: [],
    bindings: [],
  },
};
(async () => {
  const browser = await chromium.launch({
    channel: process.env.FREEAGENT_BROWSER_CHANNEL || undefined,
  });
  const errors = [];
  try {
    const p = await browser.newPage({ colorScheme: "light" });
    p.setDefaultTimeout(3500);
    p.on("pageerror", (e) => errors.push(e.message));
    await p.route("**/*", async (route) => {
      const url = new URL(route.request().url()),
        name = url.pathname;
      if (url.origin !== origin) return route.abort();
      if (
        name === "/" ||
        /^\/assets\/[\w.-]+$/.test(name) ||
        name === "/favicon.svg"
      )
        return route.fulfill({
          path: path.resolve(
            __dirname,
            "../dist",
            name === "/" ? "index.html" : name.slice(1),
          ),
        });
      if (name === "/browser-check.js")
        return route.fulfill({ body: "", contentType: "text/javascript" });
      if (name === "/api/events")
        return route.fulfill({
          body: ": fixture\n\n",
          contentType: "text/event-stream",
        });
      if (name === "/api/attachments/sample")
        return route.fulfill({
          body: "# 性能报告\n\n<script>alert(1)</script>",
          contentType: "text/markdown",
        });
      if (route.request().method() !== "GET") {
        const allowed = {
          "/api/attach/mailbox": "status",
          "/api/attach/coordination": "settings",
        };
        if (
          !allowed[name] ||
          route.request().postDataJSON()?.action !== allowed[name]
        )
          errors.push(name);
      }
      return route.fulfill({ json: data[name.slice(5)] ?? {} });
    });
    const byName = (name) => p.getByRole("button", { name, exact: true });
    const input = p.getByRole("textbox", { name: "消息", exact: true });
    const checkEmptyList = async (section) => {
      const pane = p.locator('[data-section="' + section + '"]');
      await pane.locator(".provider-editor").waitFor();
      const offsets = await pane.evaluate((root) => {
        const left = root.querySelector(".settings-heading").getBoundingClientRect().left;
        const editor = root.querySelector(".provider-editor");
        const offsets = [
          editor.getBoundingClientRect().left - left,
          parseFloat(getComputedStyle(editor).borderLeftWidth),
          root.querySelector(".provider-list").offsetWidth,
        ];
        const message = editor.querySelector(":scope > .form-hint");
        if (message) offsets.push(message.getBoundingClientRect().left - left);
        const field = root.querySelector(".inline-form input")?.getBoundingClientRect();
        const button = root.querySelector(".inline-form button")?.getBoundingClientRect();
        if (field && button && button.left >= field.right)
          offsets.push(button.top - field.top, button.bottom - field.bottom);
        return offsets;
      });
      assert(offsets.every((n) => Math.abs(n) < 1), section + " offsets: " + offsets);
    };
    const checkFit = async () => {
      const issues = await p.evaluate(() =>
        [
          ...document.querySelectorAll(
            "html,.settings-detail,.settings-content,.settings-savebar,.settings-space-tabs,.workspace-header,.composer-tools,.trace-field,.artifact-tools,.trace-canvas,.chain-toolbar,.trace-inspector,.reading-column,.turn-overview,[role=dialog]",
          ),
        ]
          .filter((n) => n.clientWidth > 0 && n.scrollWidth > n.clientWidth + 2)
          .map((n) => n.className + ":" + (n.scrollWidth - n.clientWidth)),
      );
      assert.deepEqual(issues, []);
    };
    const out = process.env.FREEAGENT_UI_ARTIFACTS;
    if (out) fs.mkdirSync(out, { recursive: true });
    const shot = async (label) => {
      if (out)
        await p.screenshot({
          path: path.join(out, label + ".png"),
          animations: "disabled",
        });
    };
    await p.goto(endpoint);
    await p.locator(".turn .markdown").first().waitFor();
    assert(await p.locator("html.dark").count());
    await byName("查找对话").click();
    await p.getByRole("textbox", { name: "搜索对话" }).waitFor();
    await byName("切换主题").click();
    await p.locator("html:not(.dark)").waitFor();
    await byName("切换主题").click();
    await byName("查找对话").click();
    for (const [width, height] of [
      [1440, 940],
      [1060, 768],
      [768, 1024],
      [390, 844],
      [320, 650],
    ]) {
      await p.setViewportSize({ width, height });
      await input.fill("保留草稿 " + width);
      await checkFit();
      await shot("A-" + width);
      await byName("展开").click();
      await p.locator(".artifact-sheet h2").waitFor();
      await byName("返回对话").click();
      await p.locator(".attachment-chip").last().click();
      await p.locator(".artifact-sheet h1").waitFor();
      assert.equal(await p.locator(".artifact-sheet script").count(), 0);
      await checkFit();
      await shot("B-" + width);
      await byName("原文").click();
      assert.match(
        await p.locator(".artifact-sheet pre").innerText(),
        /# 性能报告/,
      );
      await byName("来源 1").click();
      await p.locator(".source-row").waitFor();
      await byName("查看本轮执行图").click();
      await p.locator(".trace-node").first().waitFor();
      await checkFit();
      await shot("C-" + width);
      await p.locator(".trace-node").nth(2).click();
      assert.match(await p.locator(".trace-detail").innerText(), /证据 2/);
      await byName("时间线").click();
      assert.equal(await p.locator(".chain-record").count(), 6);
      await p.keyboard.press("Escape");
      await byName("返回对话").click();
      assert.equal(await input.inputValue(), "保留草稿 " + width);
      console.log("studio", width, "passed");
    }
    for(const width of [1440,390]){
      await p.setViewportSize({width,height:844});
      if(width<761)await byName("打开导航").click();
      await byName("设置").click();
      if(width<761)await byName("模型与 Key").click();
      await p.getByRole("textbox",{name:"名称",exact:true}).waitFor();
      await checkFit();
      if(width<761)await byName("返回设置列表").click();
      await p.getByRole("textbox",{name:"查找设置"}).fill("skill");
      await byName("Skill").click();
      await checkEmptyList("skills");
      await checkFit();
      if(width<761)await byName("返回设置列表").click();
      await byName("清除设置搜索").click();
      await byName("返回对话").click();
      await input.waitFor();
      assert.equal(await input.inputValue(),"保留草稿 320");
    }
    for (const width of [1440, 390]) {
      await p.setViewportSize({ width, height: 844 });
      for (const section of ["extensions", "mcp", "providers"]) {
        await p.goto(endpoint + "&view=settings&section=" + section);
        await checkEmptyList(section);
        await checkFit();
      }
    }
    data.skills.skills = [{name: "sample", source:"workspace", enabled:false}];
    await p.setViewportSize({ width: 1440, height: 900 });
    await p.goto(endpoint + "&view=settings&section=skills");
    await p.locator(".provider-list button").first().waitFor();
    assert(await p.locator(".provider-editor").evaluate(
      (el) => parseFloat(getComputedStyle(el).borderLeftWidth) > 0,
    ));
    await p.setViewportSize({ width: 320, height: 650 });
    await p.goto(origin+"/?view=cores");
    await byName("管理请求").click();
    await p.getByText("暂无管理请求",{exact:true}).waitFor();
    await checkFit();
    console.log("settings navigation and instance management passed");
    data.environment.mailbox_paired = true;
    await p.goto(endpoint + "&paired=1");
    await byName("协作图").click();
    await p.locator(".trace-fan").waitFor();
    assert.equal(await p.locator(".trace-node").count(), 2);
    await p.locator(".trace-node").first().click();
    assert.match(
      await p.locator(".trace-detail").innerText(),
      /对方未确认取件/,
    );
    await checkFit();
    await byName("返回委派卡片").click();
    await p.locator(".collaboration-dialog").waitFor({ state: "hidden" });
    await p.goto(origin + "/?view=rooms");
    await byName("共享资料").click();
    await p.locator(".room-sources-dialog").waitFor();
    await p.keyboard.press("Escape");
    await byName("协作图").click();
    await p.locator(".trace-detail").waitFor();
    assert.match(await p.locator(".trace-detail").innerText(), /room_search/);
    await checkFit();
    assert.deepEqual(errors, []);
    console.log("collaboration passed");
  } finally {
    await browser.close();
  }
})().catch((e) => {
  console.error(e);
  process.exitCode = 1;
});
