// Real public UI and Core with synthetic credentials. No channel worker is launched.
const { chromium } = require("playwright");
const fs = require("node:fs"),
  path = require("node:path"),
  assert = require("node:assert/strict");
(async () => {
  const origin = process.env.FREEAGENT_PUBLIC_SEARCH_ORIGIN;
  assert.equal(new URL(origin).hostname, "127.0.0.1");
  const browser = await chromium.launch({
    headless: true,
    channel: process.env.FREEAGENT_BROWSER_CHANNEL || "chrome",
  });
  try {
    const p = await browser.newPage({
      ignoreHTTPSErrors: true,
      viewport: { width: 1280, height: 900 },
    });
    p.setDefaultTimeout(10000);
    const shot = process.env.FREEAGENT_UI_ARTIFACTS;
    if (shot) fs.mkdirSync(shot, { recursive: true });
    const btn = (name) => p.getByRole("button", { name, exact: true });
    const select = async (label, item) => {
      await p.getByRole("combobox", { name: label, exact: true }).click();
      await p.getByRole("option", { name: item, exact: true }).click();
    };
    const account = p.locator("form").filter({ hasText: "添加渠道账号" });
    const editor = p.locator("#credential-editor");
    const field = (base, label) => base.getByLabel(label, { exact: true });
    await p.goto(origin);
    await field(p, "管理员密码").fill("public fixture only password");
    await btn("进入工作台").click();
    await btn("讨论室").waitFor();
    await p.goto(origin + "/?view=settings&section=channels");
    await select("渠道平台", "飞书 / Lark");
    await field(account, "App ID").fill("cli_synthetic");
    const secret = field(account, "App Secret");
    assert.equal(await secret.getAttribute("type"), "password");
    await secret.fill("fixture-only-credential");
    for (const width of [1280, 375]) {
      await p.setViewportSize({ width, height: 900 });
      await account.scrollIntoViewIfNeeded();
      assert(
        await account.evaluate((el) => el.scrollWidth <= el.clientWidth + 1),
      );
      if (shot)
        await account.screenshot({
          path: path.join(shot, "lark-" + width + ".png"),
        });
    }
    const onSave = p.waitForResponse(
      (r) =>
        new URL(r.url()).pathname === "/api/channels" &&
        r.request().method() === "PATCH",
    );
    await btn("保存连接").click();
    const res = await onSave;
    assert.equal(res.status(), 200);
    const saved = await res.json();
    assert(
      saved.config.connections.some(
        (c) =>
          c.application_id === "cli_synthetic" &&
          c.source === "lark" &&
          c.enabled,
      ),
    );
    assert(!JSON.stringify(saved).includes("fixture-only-credential"));
    await btn("渠道凭据").click();
    await editor
      .getByText(/cli_synthetic/)
      .first()
      .waitFor();
    await select("凭据平台", "飞书 / Lark");
    await field(editor, "App ID").fill("cli_international");
    await field(editor, "App Secret").fill("discard-me");
    await editor.getByRole("combobox", { name: "应用站点" }).click();
    await p.getByRole("option", { name: "Lark（国际版）" }).click();
    assert.equal(await field(editor, "App Secret").inputValue(), "");
    await field(editor, "App Secret").fill("synthetic-international");
    await btn("保存渠道凭据").click();
    await editor
      .getByText(/cli_international/)
      .first()
      .waitFor();
    await btn("添加渠道").click();
    assert.equal(await field(account, "App ID").inputValue(), "cli_international");
    await btn("渠道凭据").click();
    await editor
      .locator(".setting-line")
      .filter({ hasText: "cli_international" })
      .getByRole("button", { name: "替换 App Secret" })
      .click();
    assert.equal(
      await field(editor, "平台 API 地址").inputValue(),
      "https://open.larksuite.com",
    );
    assert.equal(await field(editor, "App Secret").inputValue(), "");
    console.log(
      "Public Lark: inline save, standalone credentials, mobile layout and regional rotation passed",
    );
  } finally {
    await browser.close();
  }
})().catch((err) => {
  console.error(err.message);
  process.exitCode = 1;
});
