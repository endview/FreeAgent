// Real HTTPS, administrator session, host journal and managed PostgreSQL.
const assert = require("node:assert/strict");
const { chromium } = require("playwright");

(async () => {
  const origin = process.env.FREEAGENT_PUBLIC_SEARCH_ORIGIN;
  assert(origin, "isolated HTTPS fixture required");
  const browser = await chromium.launch({
    headless: true,
    channel: process.env.FREEAGENT_BROWSER_CHANNEL || "chrome",
  });
  try {
    const page = await browser.newPage({
      ignoreHTTPSErrors: true, // Self-signed certificate from the fixture only.
      viewport: { width: 1440, height: 960 },
    });
    page.setDefaultTimeout(30_000);
    const errors = [];
    page.on("pageerror", (err) => errors.push(err.message));
    const button = (name, parent = page) =>
      parent.getByRole("button", { name, exact: true });
    const responseFor = (action) =>
      page.waitForResponse((r) =>
        r.url() === origin + "/api/instances" &&
        r.request().method() === "POST" &&
        r.request().postDataJSON().action === action,
      );
    const snapshot = async () => {
      const response = await page.request.get(origin + "/api/instances");
      assert(response.ok());
      return response.json();
    };

    await page.goto(origin + "/?view=settings&section=public");
    await page.getByLabel("管理员密码", { exact: true }).fill("public fixture only password");
    await button("进入工作台").click();
    await page.getByRole("heading", { name: "管理账号", exact: true }).waitFor();
    await button("Core 管理请求").click();
    await page.getByRole("heading", { name: "暂无管理请求", exact: true }).waitFor();
    assert.equal(new URL(page.url()).searchParams.get("section"), "requests");

    await button("申请创建 Core").click();
    await page.getByLabel("实例名称", { exact: true }).fill("browser-review");
    let response = responseFor("preview");
    await button("预览操作").click();
    const preview = await (await response).json();
    assert.equal(preview.status, "preview");
    response = responseFor("submit");
    await button("提交请求").click();
    const submitted = await (await response).json();
    assert.equal(submitted.id, preview.id);
    assert.equal(submitted.hash, preview.hash);
    assert.equal(submitted.status, "pending");
    await page.getByText("待确认创建 ·", { exact: false }).last().waitFor();

    await page.reload();
    const confirmation = page.getByRole("dialog", { name: "确认创建 Core" });
    await button("确认创建").click();
    await confirmation.getByText(preview.id, { exact: true }).waitFor();
    for (const width of [1440, 768, 375, 320]) {
      await page.setViewportSize({ width, height: 844 });
      assert(await confirmation.evaluate((el) => {
        const box = el.getBoundingClientRect();
        return box.left >= -1 && box.right <= innerWidth + 1 &&
          el.scrollWidth <= el.clientWidth + 1;
      }), "confirmation dialog overflows at " + width);
    }

    // Simulate only the expiry response to exercise the recovery UX without a
    // 10-minute delay. Password verification and the successful approve are real.
    let firstDecision;
    const expire = async (route) => {
      if (route.request().method() !== "POST") return route.continue();
      firstDecision = route.request().postDataJSON();
      assert.equal(firstDecision.action, "approve");
      await route.fulfill({ status: 403, json: {
        code: "reauthentication_required",
        error: "此操作需要重新验证当前密码。",
      } });
    };
    await page.route("**/api/instances", expire);
    response = responseFor("approve");
    await button("确认创建", confirmation).click();
    assert.equal((await response).status(), 403);
    await page.unroute("**/api/instances", expire);
    const reauth = page.getByRole("dialog", { name: "再次验证管理员密码" });
    await reauth.getByLabel("当前密码", { exact: true }).fill("public fixture only password");
    await button("验证", reauth).click();
    await button("返回核对").click();
    await confirmation.getByText(preview.id, { exact: true }).waitFor();
    assert.equal((await snapshot()).requests[0].status, "pending");

    response = responseFor("approve");
    await button("确认创建", confirmation).click();
    const approved = await response;
    assert.deepEqual(approved.request().postDataJSON(), firstDecision);
    assert(approved.ok());
    assert.equal((await approved.json()).status, "done");
    await page.getByText("Core 已创建，保持停止。尚未接入讨论室。", { exact: true }).waitFor();
    const after = await snapshot();
    assert.equal(after.requests.length, 1);
    assert.equal(after.requests[0].id, preview.id);
    assert.equal(after.requests[0].status, "done");
    assert.equal(after.instances.length, 1);
    assert(after.instances[0].current);
    await button("Core 成员").click();
    await button("成员改名").click();
    const rename = page.getByRole("dialog", {name:"成员改名"});
    await rename.getByLabel("成员显示名").fill("站长");
    await button("保存显示名",rename).click();
    await page.getByRole("heading",{name:"站长",exact:true}).waitFor();
    await page.reload();
    await page.getByRole("heading",{name:"站长",exact:true}).waitFor();
    const renamed=(await snapshot()).instances[0];
    assert.equal(renamed.display_name,"站长");
    assert.equal(renamed.name,after.instances[0].name);
    assert.equal(renamed.core_id,after.instances[0].core_id);
    assert.deepEqual(errors, []);
    console.log("Administrator shortcut, pending request, password verification and original confirmation passed at 1440/768/375/320px.");
  } finally {
    await browser.close();
  }
})().catch((err) => {
  console.error(err);
  process.exitCode = 1;
});
