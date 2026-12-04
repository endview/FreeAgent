// Uses the real local UI and API. Start with scripts/test-multicore-v4.py.
const { chromium } = require("playwright");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");

(async () => {
  const root = process.env.FREEAGENT_UI_TEST_ROOT;
  assert(root, "An isolated fixture is required");
  const artifacts = process.env.FREEAGENT_UI_ARTIFACTS;
  fs.mkdirSync(artifacts, { recursive: true });
  const data = path.join(root, "data");
  const info = JSON.parse(fs.readFileSync(path.join(data, "engine.json"), "utf8"));
  const key = fs.readFileSync(path.join(data, "chat.secret"), "utf8").trim();
  const browser = await chromium.launch({
    channel: process.env.FREEAGENT_BROWSER_CHANNEL || undefined, headless: true
  });
  try {
    const page = await browser.newPage({ viewport: { width: 1280, height: 850 } });
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.name));
    page.setDefaultTimeout(45000);
    await page.goto(info.origin + "/?view=cores#key=" + encodeURIComponent(key));
    const button = (name) => page.getByRole("button", { name, exact: true });
    for (const name of ["review-b", "review-c"]) {
      await button("创建 Core").click();
      await page.getByLabel("实例名称", { exact: true }).fill(name);
      await page.getByLabel("新实例工作区根目录", { exact: true }).fill(path.join(root, "workspaces"));
      await button("预览创建设置").click();
      await button("确认创建并接入").waitFor();
      if (name === "review-b") await page.screenshot({ path: path.join(artifacts, "v4-create-preview.png") });
      await button("确认创建并接入").click();
      await page.getByRole("heading", { name: "Core 已创建" }).waitFor();
      await button("完成").click();
    }
    await page.getByRole("button", { name: "review-c 独立实例" }).waitFor();
    await page.screenshot({ path: path.join(artifacts, "v4-cores-desktop.png") });
    await page.setViewportSize({ width: 390, height: 844 });
    assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
    await page.screenshot({ path: path.join(artifacts, "v4-cores-mobile.png") });
    await page.setViewportSize({ width: 1280, height: 850 });
    // Use a real conversation and one confirmation for both independent tasks.
    const response = await page.request.post(info.origin + "/api/attach/conversation", {
      headers: { "X-FreeAgent-Key": key, Origin: info.origin },
      data: { title: "Browser delegation preview", space_id: "local" },
    });
    assert.equal(response.status(), 201, "Unable to create fixture conversation");
    const chat = await response.json();
    await page.goto(info.origin + "/?chat=" + encodeURIComponent(chat.id) + "#key=" + encodeURIComponent(key));
    await button("交给 Core 核对").click();
    const dialog = page.getByRole("dialog");
    for (const name of ["review-b", "review-c"]) {
      assert(await dialog.getByRole("checkbox", { name: name + " · 可接收" }).isChecked());
    }
    await dialog.getByLabel("核对任务", { exact: true }).fill("Read the sample in the browser acceptance");
    await dialog.getByLabel("准备交出的材料").fill("Browser acceptance");
    for (const [name, text] of [["review-b", "B only"], ["review-c", "C only"]]) {
      const row = dialog.locator("details").filter({ hasText: name });
      await row.locator("summary").click();
      await row.getByLabel("此 Core 的材料").fill(text);
    }
    await button("逐项预览确切材料").click();
    await button("一次确认并发出").waitFor();
    await page.screenshot({ path: path.join(artifacts, "v4-delegation-preview.png") });
    await page.setViewportSize({ width: 390, height: 844 });
    assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
    const bounds = await dialog.boundingBox();
    assert(bounds.x >= 0 && bounds.x + bounds.width <= 390);
    await page.screenshot({ path: path.join(artifacts, "v4-delegation-mobile.png") });
    await button("一次确认并发出").click();
    await page.getByText("Fixture read completed.", { exact: true }).nth(1).waitFor();
    assert.deepEqual(errors, []);
    console.log(JSON.stringify({ create_in_browser: true, two_results_from_one_confirmation: true, desktop_and_mobile: true }));
  } finally {
    await browser.close();
  }
})().catch((error) => {
  // Playwright's error trace can include the private launch URL.
  console.error(String(error.message).split("#key=")[0]);
  process.exitCode = 1;
});
