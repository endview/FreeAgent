// Isolated real Owner/PG/HTTP protocol and real browser; no production bot.
const { chromium } = require("playwright");
const fs = require("node:fs"),
  path = require("node:path"),
  assert = require("node:assert/strict");

// Only this page sees the synthetic fleet. The following tests use the live fixture.
async function overview(browser, url, artifacts) {
  const p = await browser.newPage({ colorScheme: "dark" });
  p.setDefaultTimeout(7000);
  const connections = [
    "qq",
    "telegram",
    "weixin",
    "lark",
    "telegram",
    "qq",
  ].map((source, i) => ({
    source,
    id: source + "-" + ["main", "main", "main", "team", "alerts", "lab"][i],
    application_id: String(2001 + i),
    enabled: i !== 5,
    credential: "fixture-" + i,
  }));
  const health = connections.map(({ id, enabled }, i) => ({
    id,
    running: enabled && i !== 4,
    online: enabled && i !== 4,
    diagnostic:
      i === 4
        ? { problem: "auth_failed" }
        : i === 0
          ? {}
          : { last_delivery: "2026-12-31T10:28:00Z", delivery_state: "sent" },
  }));
  const bindings = Object.fromEntries(
    connections.slice(0, 3).map(({ id }, i) => [
      id,
      [
        {
          space_id: "sample-" + i,
          chat_id: "chat-" + i,
          title: ["产品讨论", "日常助手", "研发小组"][i],
          kind: "group",
        },
      ],
    ]),
  );
  await p.route("**/api/channels", (r) =>
    r.fulfill({
      json: {
        config: { connections },
        connections: health,
        expected_revisions: {},
      },
    }),
  );
  await p.route("**/api/channels?status=1", (r) =>
    r.fulfill({ json: { connections: health, bindings } }),
  );
  await p.goto(url);
  const rows = p.locator(".ch-account:visible");
  await p.getByText("研发小组", { exact: true }).waitFor();
  assert.equal(await rows.count(), 6);
  assert.match(await rows.first().innerText(), /telegram-alerts/);
  assert.equal(await rows.getByRole("button", { name: "打开会话" }).count(), 3);
  assert.equal(await p.locator(".channel-search:visible").count(), 0);
  assert.equal(
    await p
      .locator(
        ".ch-live:visible, #credential-editor:visible, #channel-add:visible",
      )
      .count(),
    0,
  );
  for (const width of [2560, 1920, 1440, 768, 390, 320]) {
    await p.setViewportSize({ width, height: 844 });
    const area = p.locator(".settings-detail");
    if (width > 760) {
      const title = await area.locator(".settings-heading").boundingBox();
      const crumb = await p
        .locator(".workspace-header .breadcrumb")
        .boundingBox();
      assert(
        Math.abs(title.x - crumb.x) < 2,
        "misaligned heading: " + width + " " + title.x + " vs " + crumb.x,
      );
      assert(
        title.width > (await area.boundingBox()).width - 80,
        "unused channel width",
      );
    }
    assert(
      await area.evaluate((el) => el.scrollWidth <= el.clientWidth + 1),
      "channel overflow: " + width,
    );
    await p.screenshot({
      path: path.join(artifacts, "overview-" + width + ".png"),
    });
  }
  await p.getByRole("button", { name: "搜索和筛选渠道" }).click();
  for (const [filter, count] of [
    ["在线", 4],
    ["异常", 1],
    ["待配对", 2],
    ["已停用", 1],
    ["全部", 6],
  ]) {
    await p
      .locator(".channel-filters button")
      .filter({ hasText: filter })
      .click();
    assert.equal(await rows.count(), count, filter);
  }
  const field = p.getByLabel("搜索渠道、账号或连接 ID");
  await field.fill("研发小组");
  assert.equal(await rows.count(), 1);
  await rows.first().getByRole("button", { name: "更多", exact: true }).click();
  await field.fill("未找到");
  await p.locator(".channel-empty").waitFor();
  await field.fill("");
  await p.getByRole("button", { name: /飞书/ }).click();
  assert.equal(await p.locator(".ch-live:visible").count(), 1);
  await p.unroute("**/api/channels");
  const mainAccounts = [
    connections[0],
    connections[2],
    connections[3],
    connections[1],
  ];
  const chats = ["个人助理", "日常记录", "产品讨论组", "项目通知"];
  for (const [i, conn] of mainAccounts.entries()) {
    bindings[conn.id] = [
      {
        space_id: "s" + i,
        chat_id: "chat" + i,
        title: chats[i],
        kind: i > 1 ? "group" : "private",
      },
    ];
  }
  await p.route("**/api/channels", (r) =>
    r.fulfill({
      json: {
        config: { connections: mainAccounts },
        connections: health,
        expected_revisions: {},
      },
    }),
  );
  await p.goto("about:blank");
  await p.goto(url);
  await p.getByText("个人助理", { exact: true }).waitFor();
  assert.equal(await rows.count(), 4);
  assert.equal(await p.locator(".ch-live:visible").count(), 0);
  assert.equal(
    await p.getByRole("button", { name: "打开会话", exact: true }).count(),
    4,
  );
  for (const width of [1920, 1440, 390, 320]) {
    await p.setViewportSize({ width, height: 900 });
    const actions = p.locator(".channel-actions");
    assert(
      await actions.evaluate((el) => el.offsetHeight < 65),
      "action bar wrapped: " + width,
    );
    await p.screenshot({
      path: path.join(artifacts, "channel-a-" + width + ".png"),
    });
  }
  bindings[mainAccounts[0].id].push({
    space_id: "sample-2",
    chat_id: "chat-2",
    title: "第二个聊天",
    kind: "group",
  });
  await p.reload();
  const qq = p.locator(".ch-account").filter({ hasText: "QQ 官方机器人" });
  await qq.getByRole("button", { name: "查看会话", exact: true }).click();
  assert.equal(
    await qq.getByRole("button", { name: "打开会话", exact: true }).count(),
    2,
  );
  await p.close();
}

(async () => {
  const root = process.env.FREEAGENT_UI_TEST_ROOT,
    artifacts = process.env.FREEAGENT_UI_ARTIFACTS;
  if (!root || !artifacts)
    throw Error("Use test-frontend.py with an isolated Core");
  fs.mkdirSync(artifacts, { recursive: true });
  const data = path.join(root, "data"),
    info = JSON.parse(fs.readFileSync(path.join(data, "engine.json"), "utf8")),
    key = fs.readFileSync(path.join(data, "chat.secret"), "utf8").trim();
  async function api(route, body, method) {
    const r = await fetch(info.origin + "/api/" + route, {
      method: method || (body ? "POST" : "GET"),
      headers: {
        "X-FreeAgent-Key": key,
        Origin: info.origin,
        "Content-Type": "application/json",
      },
      body: body ? JSON.stringify(body) : undefined,
    });
    const v = await r.json();
    assert(r.ok, route + ": " + r.status + " " + JSON.stringify(v));
    return v;
  }
  await api("channels/credentials", {
    name: "Synthetic channel",
    protocol: "telegram",
    base_url: "http://127.0.0.1:1",
    source: "saved",
    secret: "1:ISOLATED_FIXTURE_ONLY",
  });
  const credential = (await api("channels/credentials")).find(
    (item) => item.name === "Synthetic channel",
  );
  assert(credential);
  const config = await api("channels");
  await api(
    "channels",
    {
      connections: [
        {
          id: "fixture",
          source: "telegram",
          application_id: "1",
          credential: credential.id,
          enabled: true,
        },
      ],
      expected_revisions: config.expected_revisions,
    },
    "PATCH",
  );
  const boot = JSON.parse(
    fs.readFileSync(path.join(data, "channel-runtime", "fixture.json"), "utf8"),
  );
  assert.equal(boot.version, 4);
  async function observe(body) {
    const r = await fetch(info.origin + "/api/channel-plugin/v1/observation", {
      method: "POST",
      headers: {
        Authorization: "Bearer " + boot.token,
        "X-FreeAgent-Core": boot.core_id,
        "X-FreeAgent-Generation": boot.generation,
        "Content-Type": "application/json",
      },
      body: JSON.stringify(body),
    });
    assert.equal(r.status, 200);
  }
  await observe({ stage: "connected", count: 1, can_read_all: false });
  await observe({
    stage: "received",
    count: 2,
    target: { source: "telegram", application_id: "1", chat_id: "-100" },
  });
  const groupTarget = {
    source: "telegram",
    application_id: "1",
    chat_id: "-100",
  };
  await api("channels/telegram/access", {
    target: groupTarget,
    kind: "group",
    enabled: true,
    members: ["telegram:user:7"],
    whole_group: false,
  });
  const browser = await chromium.launch({
    headless: true,
    ...(process.env.FREEAGENT_BROWSER_CHANNEL
      ? { channel: process.env.FREEAGENT_BROWSER_CHANNEL }
      : {}),
  });
  const page = await browser.newPage();
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  try {
    await overview(
      browser,
      info.origin + "/?view=settings&section=channels#key=" + key,
      artifacts,
    );
    await page.goto(
      info.origin + "/?view=settings&section=channels#key=" + key,
    );
    const channelOverview = page.locator(".channel-overview");
    const summary = channelOverview.getByRole("button", {
      name: /Telegram.*fixture/,
    });
    await summary.waitFor();
    assert.equal(await summary.getAttribute("aria-expanded"), "false");
    await summary.click();
    assert.equal(
      await page.locator(".channel-account-list .ch-account").count(),
      1,
    );
    await page.getByText("接收与投递诊断", { exact: true }).click();
    await page.getByText("聊天 -100", { exact: true }).click();
    await observe({
      stage: "received",
      count: 1,
      target: { source: "telegram", application_id: "1", chat_id: "-100" },
    });
    await observe({ stage: "inbound_retry", count: 1 });
    await observe({ stage: "inbound_retry", count: 1 });
    await page.getByRole("button", { name: "刷新诊断", exact: true }).click();
    await page
      .locator(".channel-diagnostics div")
      .filter({ hasText: "收到平台更新" })
      .first()
      .getByText("3", { exact: true })
      .waitFor();
    const ingressStatus = page
      .getByRole("status")
      .filter({ hasText: "入站：" });
    await ingressStatus.getByText("入站：等待确认", { exact: true }).waitFor();
    assert.match(
      await ingressStatus.textContent(),
      /已等待 .+ · 连续重试 2 次/,
    );
    assert(
      (
        await page
          .getByText("全局隐私模式：已开启", { exact: false })
          .textContent()
      ).includes("不会授予工具权限"),
    );
    await page.getByText("Telegram 管理", { exact: true }).click();
    const confirmers = page.getByRole("textbox", {
      name: "设置确认人员（每行一个 TG 数字用户 ID）",
      exact: true,
    });
    await confirmers.fill("7\n9");
    await page
      .getByRole("button", { name: "保存确认名单", exact: true })
      .click();
    await page
      .getByRole("status")
      .filter({ hasText: "确认名单已保存" })
      .waitFor();
    let people = (await api("channels/telegram/confirmers")).bots[0].state;
    assert.equal(people.revision, 1);
    assert.deepEqual(people.members, ["telegram:user:7", "telegram:user:9"]);
    await confirmers.fill("7\n8");
    await api("channels/telegram/confirmers", {
      bot: "1",
      members: ["7"],
      expected_revision: 1,
      operation_id: "another-owner-update",
    });
    const stale = page.waitForResponse(
      (r) =>
        new URL(r.url()).pathname === "/api/channels/telegram/confirmers" &&
        r.request().method() === "POST",
    );
    await page
      .getByRole("button", { name: "保存确认名单", exact: true })
      .click();
    assert.equal((await stale).status(), 409);
    assert.equal(await confirmers.inputValue(), "7\n8");
    await page
      .getByRole("button", { name: "放弃草稿并读取当前名单", exact: true })
      .click();
    await page
      .getByRole("status")
      .filter({ hasText: "已读取保存的名单" })
      .waitFor();
    assert.equal(await confirmers.inputValue(), "7");
    await page.getByText("群回复与背景", { exact: true }).click();
    const groupPanel = page
      .getByText("群回复与背景", { exact: true })
      .locator("xpath=ancestor::details[1]");
    const replyAll = groupPanel.getByRole("checkbox").nth(0),
      background = groupPanel.getByRole("checkbox").nth(1);
    assert.equal(await replyAll.isChecked(), false);
    assert.equal(await background.isChecked(), false);
    await replyAll.check();
    await background.check();
    await groupPanel
      .getByRole("button", { name: "保存群设置", exact: true })
      .click();
    await groupPanel
      .getByRole("status")
      .filter({ hasText: "群设置已保存" })
      .waitFor();
    const groupRoute = "channels/telegram/groups?bot=1&chat=-100";
    let groupState = (await api(groupRoute)).state;
    assert.equal(groupState.reply_all, true);
    assert.equal(groupState.save_background, true);
    await background.uncheck();
    await api("channels/telegram/groups", {
      target: groupTarget,
      action: "save",
      reply_all: false,
      save_background: true,
      expected_revision: groupState.revision,
      operation_id: "concurrent-group-change",
    });
    const groupConflict = page.waitForResponse(
      (r) =>
        new URL(r.url()).pathname === "/api/channels/telegram/groups" &&
        r.request().method() === "POST",
    );
    await groupPanel
      .getByRole("button", { name: "保存群设置", exact: true })
      .click();
    assert.equal((await groupConflict).status(), 409);
    assert.equal(await background.isChecked(), false);
    assert.equal(await replyAll.isChecked(), true);
    await groupPanel
      .getByRole("button", { name: "放弃草稿并读取当前值", exact: true })
      .click();
    await groupPanel
      .getByRole("status")
      .filter({ hasText: "已读取当前群设置" })
      .waitFor();
    assert.equal(await replyAll.isChecked(), false);
    assert.equal(await background.isChecked(), true);
    for (const [width, height] of [
      [1440, 1024],
      [768, 1024],
      [390, 844],
    ]) {
      await page.setViewportSize({ width, height });
      await ingressStatus.screenshot({
        path: path.join(artifacts, "ingress-wait-" + width + ".png"),
      });
      await confirmers.scrollIntoViewIfNeeded();
      assert(
        await page.evaluate(
          () => document.documentElement.scrollWidth <= innerWidth + 1,
        ),
        "page overflow at " + width,
      );
      await page.screenshot({
        path: path.join(artifacts, "channels-" + width + ".png"),
        fullPage: true,
      });
      await confirmers.locator("xpath=ancestor::form[1]").screenshot({
        path: path.join(artifacts, "confirmers-" + width + ".png"),
      });
      await groupPanel.scrollIntoViewIfNeeded();
      await groupPanel.screenshot({
        path: path.join(artifacts, "group-policy-" + width + ".png"),
      });
    }
    await observe({ stage: "inbound_advanced", count: 1 });
    await page.getByRole("button", { name: "刷新诊断", exact: true }).click();
    await ingressStatus
      .getByText("入站：无待确认更新", { exact: true })
      .waitFor();
    const advance = await ingressStatus
      .locator("time")
      .getAttribute("datetime");
    assert(Number.isFinite(Date.parse(advance)));
    assert.doesNotMatch(await ingressStatus.textContent(), /连续重试/);
    const grants = (await api("channels/telegram/access")).access;
    const groupSpace = grants.find(
      (grant) => grant.target.chat_id === "-100",
    ).space_id;
    const defaultRoute = "spaces/capabilities?space=" + groupSpace;
    const initial = await api(defaultRoute);
    assert.equal(initial.state.configured, false);
    await page.goto(info.origin + "/?view=settings&section=spaces#key=" + key);
    const spaceSection = page.locator("section.settings-section").filter({
      has: page.getByRole("heading", { name: "Telegram -100", exact: true }),
    });
    await spaceSection
      .getByRole("button", { name: "Telegram -100", exact: true })
      .click();
    const defaultPanel = spaceSection.locator("details").filter({
      has: page.getByText("新会话的默认能力", { exact: true }),
    });
    await defaultPanel.getByText("新会话的默认能力", { exact: true }).click();
    const saveDefaults = defaultPanel.getByRole("button", {
      name: "保存空间默认能力",
      exact: true,
    });
    await saveDefaults.waitFor();
    await api("spaces/capabilities", {
      space_id: groupSpace,
      selection: { search: "off" },
      expected_revisions: initial.expected_revisions,
    });
    const staleDefaults = page.waitForResponse(
      (r) =>
        new URL(r.url()).pathname === "/api/spaces/capabilities" &&
        r.request().method() === "POST",
    );
    await saveDefaults.click();
    assert.equal((await staleDefaults).status(), 409);
    const saved = (await api(defaultRoute)).state;
    assert.equal(saved.selection.search, "off");
    await defaultPanel
      .getByRole("button", { name: "放弃草稿并读取默认能力", exact: true })
      .click();
    await defaultPanel
      .getByRole("status")
      .filter({ hasText: "已读取当前默认能力" })
      .waitFor();
    await saveDefaults.click();
    await defaultPanel
      .getByRole("status")
      .filter({ hasText: "空间默认能力已保存" })
      .waitFor();
    for (const width of [1440, 768, 390]) {
      await page.setViewportSize({ width, height: 844 });
      assert(
        await page.evaluate(
          () => document.documentElement.scrollWidth <= innerWidth + 1,
        ),
        "space settings overflow at " + width,
      );
      await defaultPanel.screenshot({
        path: path.join(artifacts, "space-defaults-" + width + ".png"),
      });
    }
    assert.equal(errors.length, 0);
    console.log(
      JSON.stringify({
        diagnostic_refresh: true,
        ingress_wait_and_advance: true,
        privacy: true,
        group_scope: true,
        confirmers_save: true,
        conflict_preserves_draft: true,
        explicit_readback: true,
        group_policy_save_conflict_readback: true,
        space_defaults_save_conflict_readback: true,
        widths: [1440, 768, 390],
        errors,
      }),
    );
  } finally {
    await browser.close();
  }
})().catch((e) => {
  console.error(e);
  process.exitCode = 1;
});
