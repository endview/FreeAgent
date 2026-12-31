const { chromium } = require("playwright");
const fs = require("node:fs"),
  path = require("node:path"),
  assert = require("node:assert/strict");
(async () => {
  const origin = process.env.FREEAGENT_PUBLIC_SEARCH_ORIGIN;
  const b = JSON.parse(fs.readFileSync(process.env.FREEAGENT_QA_BOOT, "utf8"));
  assert.equal(new URL(origin).hostname, "127.0.0.1");
  assert.equal(new URL(b.origin).hostname, "127.0.0.1");
  async function plugin(action, payload) {
    const res = await fetch(b.origin + "/api/channel-plugin/v1/" + action, {
      method: "POST",
      headers: {
        Authorization: "Bearer " + b.token,
        "X-FreeAgent-Core": b.core_id,
        "X-FreeAgent-Generation": b.generation,
        Origin: b.origin,
        "Content-Type": "application/json",
      },
      body: JSON.stringify(payload),
    });
    assert(res.ok, action + ": " + res.status);
  }
  await plugin("capabilities", {
    version: 4,
    format: "plain/1",
    actions: ["prepare_text", "text"],
  });
  await plugin("observation", { stage: "poll_ok", count: 1 });
  const browser = await chromium.launch({
    headless: true,
    channel: process.env.FREEAGENT_BROWSER_CHANNEL || "chrome",
  });
  try {
    const p = await browser.newPage({
      ignoreHTTPSErrors: true,
      viewport: { width: 1280, height: 900 },
    });
    p.setDefaultTimeout(12000);
    const shot = process.env.FREEAGENT_UI_ARTIFACTS;
    if (shot) fs.mkdirSync(shot, { recursive: true });
    const btn = (name) => p.getByRole("button", { name, exact: true });
    await p.addInitScript(() =>
      Object.defineProperty(navigator, "clipboard", {
        value: {
          writeText: async (t) => {
            window.lastCopy = t;
          },
        },
      }),
    );
    await p.goto(origin);
    await p
      .getByLabel("管理员密码", { exact: true })
      .fill("public fixture only password");
    await btn("进入工作台").click();
    await btn("讨论室").waitFor();
    await p.goto(origin + "/?view=settings&section=channels");
    await p.getByRole("button", { name: /微信 ClawBot/ }).click();
    await btn("生成配对码").click();
    await btn("复制配对命令").click();
    const command = await p.evaluate(() => window.lastCopy);
    assert(/^\/pair [A-F0-9]{10}$/.test(command));
    const section = p.locator(".ch-account");
    for (const width of [1280, 375]) {
      await p.setViewportSize({ width, height: 900 });
      await section.scrollIntoViewIfNeeded();
      assert(
        await section.evaluate((el) => el.scrollWidth <= el.clientWidth + 1),
      );
      if (shot)
        await p.screenshot({
          path: path.join(shot, "channel-" + width + ".png"),
        });
    }
    const msg = {
      id: "first",
      target: {
        source: "weixin",
        application_id: "fixture@im.bot",
        chat_id: "friend@im.wechat",
      },
      person: "weixin:fixture@im.bot:friend@im.wechat",
      message: "first",
      kind: "private",
      trigger: true,
      text: "hello",
    };
    await plugin("inbound", msg);
    await plugin("inbound", {
      ...msg,
      id: "pair",
      message: "pair",
      text: command,
    });
    await btn("打开会话").waitFor();
    await p.locator(".ch-command").waitFor({ state: "detached" });
    await btn("收起").click();
    await btn("打开会话").waitFor();
    if (shot)
      await p.screenshot({ path: path.join(shot, "paired-mobile.png") });
    await btn("打开会话").click();
    await p.waitForURL((url) => !!url.searchParams.get("chat"));
    console.log("paired, refreshed and opened conversation");
  } finally {
    await browser.close();
  }
})().catch((err) => {
  console.error(err.message);
  process.exitCode = 1;
});
