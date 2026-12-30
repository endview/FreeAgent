const assert = require("node:assert/strict");
const { chromium } = require("playwright");

(async () => {
  const origin = process.env.FREEAGENT_TEST_LOCAL_ORIGIN;
  assert.equal(new URL(origin).hostname, "127.0.0.1");
  const browser = await chromium.launch({
    channel: process.env.FREEAGENT_BROWSER_CHANNEL || "chrome",
  });
  try {
    const page = await browser.newPage();
    page.setDefaultTimeout(9000);
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    await page.goto(origin);
    await page
      .getByLabel("管理员密码", { exact: true })
      .fill("only-a-fixture-for-webui");
    await page.getByRole("button", { name: "进入工作台", exact: true }).click();
    await page.getByRole("button", { name: "讨论室", exact: true }).waitFor();
    assert.equal(
      await page.evaluate(() => sessionStorage.getItem("freeagent-key")),
      null,
    );
    assert.equal((await page.context().cookies()).length, 0);
    assert.deepEqual(errors, []);
  } finally {
    await browser.close();
  }
})().catch((e) => {
  console.error(e.message);
  process.exitCode = 1;
});
