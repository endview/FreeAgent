// Real HTTPS fixture with admin cookies, no local Owner credential.
const { chromium } = require("playwright");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");

(async () => {
  const origin = process.env.FREEAGENT_PUBLIC_SEARCH_ORIGIN;
  const artifacts = process.env.FREEAGENT_PUBLIC_SEARCH_ARTIFACTS;
  const chat = process.env.FREEAGENT_TEST_SPACE_CHAT;
  assert(origin && artifacts && chat);
  fs.mkdirSync(artifacts, { recursive: true });
  const browser = await chromium.launch({
    headless: true, channel: process.env.FREEAGENT_BROWSER_CHANNEL || "chrome",
  });
  const page = await browser.newPage({ ignoreHTTPSErrors: true, viewport: { width: 1440, height: 960 } });
  page.setDefaultTimeout(10000);
  const errors = [];
  page.on("pageerror", (error) => errors.push(error.message));
  page.on("dialog", (dialog) => dialog.accept());
  const choice = (name) => page.getByRole("combobox", { name, exact: true });
  const button = (name) => page.getByRole("button", { name, exact: true });
  async function choose(name, value) {
    await choice(name).click();
    await page.getByRole("option", { name: value, exact: true }).click();
  }
  function saved(method, route) {
    return page.waitForResponse((r) => r.request().method() === method && r.url().endsWith(route));
  }
  try {
    const url = origin + "/?chat=" + chat;
    await page.goto(url);
    await page.getByLabel("管理员密码", { exact: true }).fill("public fixture only password");
    await button("进入工作台").click();
    await choice("当前权限").filter({ hasText: "修改前确认" }).waitFor();
    await choose("当前权限", "完全访问");
    const dialog = page.getByRole("dialog", { name: "启用完全访问" });
    await dialog.getByText("Core 上限", { exact: true }).waitFor();
    await dialog.getByText("公网上限", { exact: true }).waitFor();
    for (const width of [1440, 320]) {
      await page.setViewportSize({ width, height: 850 });
      await dialog.screenshot({ path: path.join(artifacts, "full-" + width + ".png") });
      assert(await dialog.evaluate((el) => el.scrollWidth <= el.clientWidth + 1));
    }
    await button("取消").click();
    await page.setViewportSize({ width: 1440, height: 960 });
    await page.reload();
    await choice("当前权限").filter({ hasText: "修改前确认" }).waitFor();
    await choose("当前权限", "完全访问");
    let save = saved("POST", "/api/spaces");
    await button("确认并应用").click();
    assert.equal((await save).status(), 200);
    await page.reload();
    await choice("当前权限").filter({ hasText: "完全访问" }).waitFor();
    const cap = button("公网上限：完全访问");
    await cap.waitFor();
    for (const width of [1440, 390, 320]) {
      await page.setViewportSize({ width, height: 850 });
      assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1));
      await page.locator(".composer-meta").screenshot({ path: path.join(artifacts, "permissions-" + width + ".png") });
    }
    await page.setViewportSize({ width: 1440, height: 960 });
    await cap.click();
    await choose("公网最高权限", "修改前确认");
    save = saved("PUT", "/api/public-settings");
    await button("保存公网设置").click();
    assert.equal((await save).status(), 200);
    await page.goto(url);
    await button("启用完全访问").click();
    await dialog.getByText("公网上限", { exact: true }).waitFor();
    assert.equal(await dialog.getByText("Core 上限", { exact: true }).count(), 0);
    save = saved("POST", "/api/spaces");
    await button("确认并应用").click();
    assert.equal((await save).status(), 200);
    await button("公网上限：完全访问").waitFor();
    await choice("当前权限").filter({ hasText: "完全访问" }).waitFor();
    await page.goto(origin + "/");
    await choice("当前权限").filter({ hasText: "完全访问" }).waitFor();
    save = saved("POST", "/api/spaces");
    await choose("当前权限", "工作区可写");
    assert.equal((await save).status(), 200);
    await page.reload();
    await choice("当前权限").filter({ hasText: "工作区可写" }).waitFor();
    save = saved("POST", "/api/spaces");
    await choose("当前权限", "继承 Core");
    assert.equal((await save).status(), 200);
    await page.reload();
    await choice("当前权限").filter({ hasText: "继承 Core" }).waitFor();
    await page.getByText("下一轮：完全访问", { exact: true }).waitFor();
    assert.deepEqual(errors, []);
    console.log("Administrator changed independent space and Web limits, verified reload and unsent conversation.");
  } catch (error) {
    await page.screenshot({ path: path.join(artifacts, "permission-failure.png") }).catch(() => {});
    throw error;
  } finally {
    await browser.close();
  }
})().catch((error) => { console.error(error); process.exitCode = 1; });
