// Isolated HTTPS fixture, real Owners, mailbox and PostgreSQL. No mocked responses.
const assert = require("node:assert/strict");
const path = require("node:path");
const { chromium } = require("playwright");

(async () => {
  const origin = process.env.FREEAGENT_PUBLIC_SEARCH_ORIGIN;
  assert.equal(new URL(origin).hostname, "127.0.0.1");
  const browser = await chromium.launch({
    headless: true,
    channel: process.env.FREEAGENT_BROWSER_CHANNEL || "msedge",
  });
  const page = await browser.newPage({
    ignoreHTTPSErrors: true,
    viewport: { width: 1300, height: 860 },
  });
  const errors = [];
  const button = (name) => page.getByRole("button", { name, exact: true });
  const snapshot = async () =>
    (await page.request.get(origin + "/api/instances")).json();
  const shot = async (name) => {
    const out = process.env.FREEAGENT_UI_ARTIFACTS;
    if (out) await page.screenshot({ path: path.join(out, name + ".png") });
  };
  page.setDefaultTimeout(16000);
  page.on("pageerror", (e) => errors.push(e.message));
  try {
    await page.goto(origin);
    await page
      .getByLabel("管理员密码", { exact: true })
      .fill("public fixture only password");
    await button("进入工作台").click();
    await button("讨论室").click();
    await button("添加讨论成员").click();
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel("实例名称").fill("dd");
    await dialog.getByLabel("成员职责").fill("核对变更和测试");
    await button("审核").click();
    await shot("enroll");
    await button("预览接入设置").click();
    await button("确认创建并接入").waitFor();
    for (const width of [375, 320, 1300]) {
      await page.setViewportSize({ width, height: 840 });
      assert(
        await dialog.evaluate(
          (el) =>
            el.scrollWidth <= el.clientWidth + 1 &&
            el.getBoundingClientRect().right <= innerWidth + 1,
        ),
      );
      if (width === 375) await shot("enroll-mobile");
    }
    const preview = (await snapshot()).enrollment.plans[0];
    assert.equal(preview.step, 0);
    assert.equal(preview.first_room, true);
    assert.equal(preview.input.name, "dd");
    // Discard one real response after the server has durably created the member.
    let interrupted = false;
    await page.route("**/api/instances", async (route) => {
      const req = route.request();
      if (
        req.method() === "POST" &&
        req.postDataJSON().action === "enroll.step" &&
        !interrupted
      ) {
        const result = await route.fetch();
        assert.equal((await result.json()).step, 1);
        interrupted = true;
        return route.abort("failed");
      }
      return route.continue();
    });
    await button("确认创建并接入").click();
    await dialog.getByRole("alert").waitFor({ timeout: 60000 });
    assert(interrupted);
    await page.reload();
    await button("添加讨论成员").click();
    await button("继续接入").click();
    await button("发送测试点名").waitFor({ timeout: 90000 });
    const done = await snapshot();
    const record = done.enrollment.plans[0];
    assert.equal(record.id, preview.id);
    assert.equal(record.step, 8);
    const members = done.enrollment.members.filter((m) => m.name === "dd");
    assert.equal(members.length, 1);
    assert.equal(members[0].core_id, record.core_id);
    assert.equal(members[0].avatar_id, "review");
    assert.equal(members[0].responsibility, "核对变更和测试");
    assert.equal(done.instances.length, 1);
    assert(!JSON.stringify(done.enrollment).includes("workspace_root"));
    await button("发送测试点名").click();
    const success = dialog.getByText(/试答成功/);
    await success.waitFor({ timeout: 75000 });
    assert.match(await success.innerText(), /接入测试，请回复编号 [a-f0-9]{8}/);
    await shot("enrolled");
    await button("完成").click();
    await page.reload();
    await page.locator('.member-row [data-avatar="review"]').first().waitFor();
    const existing = done.enrollment.members.find((m) => m.name === "existing");
    assert.equal(existing.state, "stopped");
    await button("添加讨论成员").click();
    await dialog.getByRole("combobox").selectOption(existing.core_id);
    await button("预览接入设置").click();
    await button("确认接入").click();
    await button("发送测试点名").waitFor({ timeout: 90000 });
    const second = await snapshot();
    assert.equal(second.enrollment.plans[0].core_id, existing.core_id);
    assert.equal(second.enrollment.members.length, 2);
    assert.equal(second.instances.length, 1);
    await button("完成").click();
    await page.locator('.member-row [data-avatar="core"]').first().waitFor();
    await shot("members");
    assert.equal(errors.length, 0);
    console.log(
      "public room create, interrupted request, resume, member identity, explicit reply: passed",
    );
  } catch (e) {
    await shot("enrollment-error");
    console.error(
      "page:",
      (await page.locator("body").innerText()).slice(-600),
    );
    throw e;
  } finally {
    await browser.close();
  }
})().catch((e) => {
  console.error(e.message);
  process.exitCode = 1;
});
