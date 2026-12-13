const assert = require("node:assert/strict");
const path = require("node:path");
const { once } = require("node:events");
const { chromium } = require("playwright");
const preview = require("./room-fixture.cjs");

(async () => {
  const browser = await chromium.launch({
    channel: process.env.FREEAGENT_BROWSER_CHANNEL || "chrome",
  });
  const errors = [];
  const shots = path.resolve(__dirname, "../../../output/playwright/room-p1");
  const service = preview(false, true),
    first = preview(true);
  const url = async (s) => {
    s.listen(0, "127.0.0.1");
    await once(s, "listening");
    return "http://127.0.0.1:" + s.address().port + "/?view=";
  };
  try {
    const ready = await url(service),
      empty = await url(first);
    const p = await browser.newPage({
      viewport: { width: 1440, height: 960 },
      colorScheme: "light",
    });
    p.setDefaultTimeout(3500);
    p.on("pageerror", (e) => errors.push(e.message));
    const button = (name) => p.getByRole("button", { name, exact: true });
    const shot = (name) =>
      p.screenshot({ path: path.join(shots, name + ".png") });
    const check = async () => {
      const widths = await p.evaluate(() =>
        [
          ...document.querySelectorAll(
            "html,.room-header,.room-body,.room-toolbar,.room-dock,.settings-content,.cw-columns,[role=dialog]",
          ),
        ]
          .filter((el) => el.scrollWidth > el.clientWidth + 1)
          .map((el) => [el.className, el.scrollWidth, el.clientWidth]),
      );
      assert.deepEqual(widths, []);
    };
    await p.goto(empty + "rooms");
    await button("新建 Core").waitFor();
    await shot("first");
    await button("新建 Core").click();
    assert(!(await p.getByLabel("检查通过后开启只读接单").isChecked()));
    await button("关闭").first().click();
    await button("接入已有 Core").click();
    await button("协作接入").waitFor();
    await p.goto(ready + "cores");
    await p.locator(".cw-instance").filter({ hasText: "性能分析师" }).click();
    await button("点名回复设置").waitFor();
    const avatar = button("更换头像 性能分析师");
    const picker = p.locator(".portrait-dialog");
    // Explicit portraits survive upgrades. Clearing them must not select
    // another illustration merely because a model name matches.
    assert.match(await avatar.locator("img").getAttribute("src"), /claude/);
    await avatar.click();
    await button("恢复默认").click();
    await button("保存头像").click();
    await avatar.locator('[data-avatar="core"]').waitFor();
    await avatar.click();
    await button("数据分析").click();
    await button("保存头像").click();
    await avatar.locator('[data-avatar="analytics"]').waitFor();
    await avatar.click();
    await picker.getByRole("button", { name: "豆包", exact: true }).click();
    await p.waitForFunction(
      () =>
        Array.from(document.querySelectorAll(".portrait-grid img")).filter(
          (i) => i.naturalWidth === 192,
        ).length === 10,
    );
    await picker.screenshot({ path: path.join(shots, "avatar-picker.png") });
    await button("保存头像").click();
    await picker.waitFor({ state: "hidden" });
    assert.match(await avatar.locator("img").getAttribute("src"), /doubao/);
    await check();
    await shot("members");
    await button("进入讨论室").click();
    const draft = p.getByLabel("房间发言");
    const tools = button("本次允许查阅");
    const pick = (name) =>
      p.locator(".member-row").filter({ hasText: name }).click();
    await p.getByText("已搜索房间", { exact: true }).waitFor();
    assert.match(await avatar.locator("img").getAttribute("src"), /claude/);
    await avatar.click();
    await button("恢复默认").click();
    await button("保存头像").click();
    await picker.waitFor({ state: "hidden" });
    assert.match(await avatar.locator("img").getAttribute("src"), /doubao/);
    assert(await tools.isDisabled());
    await pick("性能分析师");
    await tools.click();
    await pick("性能分析师");
    await pick("性能分析师");
    assert.equal(await tools.getAttribute("aria-pressed"), "false");
    await pick("发布评审");
    await draft.fill("补上弱网样本后，应该用哪些标准决定是否全量发布？");
    await avatar.click();
    await button("DeepSeek").click();
    await button("保存头像").click();
    await picker.waitFor({ state: "hidden" });
    assert.match(
      await p.locator(".room-them img.member-mark").first().getAttribute("src"),
      /deepseek/,
    );
    assert.match(await draft.inputValue(), /弱网/);
    await button("添加资料").click();
    const dialog = p.getByRole("dialog");
    await dialog.getByText("移动端回归报告.md").click();
    await button("用于这条消息").click();
    await button("请 2 位回复").click();
    await button("仅共享并发送").waitFor();
    await p.keyboard.press("Escape");
    await dialog.waitFor({ state: "hidden" });
    await tools.click();
    await shot("room");
    await check();
    for (const width of [768, 390, 320]) {
      await p.setViewportSize({ width, height: 844 });
      await button("讨论室成员").click();
      await dialog.getByLabel("搜索成员").fill("评审");
      if (width === 320) {
        await button("更换头像 发布评审").click();
        await picker.getByText("豆包", { exact: true }).waitFor();
        await check();
        await shot("avatar-mobile");
        await picker.getByRole("button", { name: "取消" }).click();
        await picker.waitFor({ state: "hidden" });
      }
      assert.equal(await dialog.locator(".member-row").count(), 1);
      await check();
      await button("完成 (2)").click();
      await check();
      assert.equal(await tools.getAttribute("aria-pressed"), "true");
      assert.match(await draft.inputValue(), /弱网/);
      await shot("room-" + width);
    }
    const sent = [];
    await p.route("**/api/group-room/posts", async (route) => {
      if (route.request().method() !== "POST") return route.continue();
      sent.push(route.request().postDataJSON());
      await route.fulfill({ json: { ok: true } });
    });
    await button("请 2 位回复").click();
    await button("发到房间").waitFor();
    assert.deepEqual(sent[0].targets, ["b", "c"]);
    assert.equal(sent[0].material_id, "perf");
    assert.equal(sent[0].use_tools, true);
    await draft.fill("记录一下");
    await button("发到房间").click();
    await p.waitForFunction(
      () => document.querySelector(".room-composer textarea").value === "",
    );
    assert.equal(sent.length, 2);
    await p.reload();
    await p.locator(".room-them img.member-mark").first().waitFor();
    assert.match(
      await p.locator(".room-them img.member-mark").first().getAttribute("src"),
      /deepseek/,
    );
    assert.deepEqual(sent[1].targets, []);
    assert.equal(sent[1].use_tools, false);
    assert(!sent[1].material_id);
    await draft.fill("@未登记 请核对");
    await draft.press("Enter");
    await button("重新选人").waitFor();
    assert.equal(sent.length, 2);
    await p.keyboard.press("Escape");
    await dialog.waitFor({ state: "hidden" });
    await p.goto(ready + "cores");
    await p.locator(".cw-instance").filter({ hasText: "性能分析师" }).click();
    await check();
    await shot("members-320");
    assert.deepEqual(errors, []);
    console.log(
      "Rooms: onboarding, roster, material, recipients and one-message permissions passed at 1440/768/390/320px",
    );
  } finally {
    await browser.close();
    service.close();
    first.close();
  }
})().catch((e) => {
  console.error(e);
  process.exitCode = 1;
});
