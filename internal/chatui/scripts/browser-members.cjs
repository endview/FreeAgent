// Real isolated Owner and PostgreSQL; Echo makes no external requests.
const fs = require("node:fs"),
  path = require("node:path");
const { chromium } = require("playwright");
const root = process.env.FREEAGENT_UI_TEST_ROOT;
const evidence = process.env.FREEAGENT_MEMBER_EVIDENCE === "1";
if (!root) throw Error("Run through scripts/test-frontend.py");
(async () => {
  const { origin } = JSON.parse(
    fs.readFileSync(path.join(root, "data/engine.json"), "utf8"),
  );
  const key = fs
    .readFileSync(path.join(root, "data/chat.secret"), "utf8")
    .trim();
  const browser = await chromium.launch({
    channel: process.env.FREEAGENT_BROWSER_CHANNEL || undefined,
  });
  const page = await browser.newPage({
    viewport: { width: 1440, height: 980 },
  });
  page.setDefaultTimeout(6500);
  const button = (name) => page.getByRole("button", { name, exact: true });
  async function openMembers(){
    const input=page.getByRole("textbox",{name:"消息",exact:true})
    await input.fill("")
    await input.press("@")
    await button("管理成员").click()
  }
  const panel = page.locator(".member-panel");
  try {
    await page.goto(origin + "/#key=" + key);
    await page
      .getByRole("textbox", { name: "消息", exact: true })
      .fill("review fixture");
    await button("发送消息").click();
    await page.locator(".assistant-message").first().waitFor();
    await openMembers();
    for (const name of ["dd", "verify"]) {
      await button("新建成员").click();
      await page.getByLabel("成员名称").fill(name);
      await page.getByLabel("职责与指令").fill(name + " review");
      if (evidence) await page.getByLabel("工作区目录").fill(".");
      await button("预览变更").click();
      await button("确认保存").click();
      await button("编辑 " + name).waitFor();
    }
    await button("开启多 Agent 协作").click();
    await button("确认保存").click();
    for (const name of ["dd", "verify"])
      await page.getByLabel("选择 " + name, { exact: true }).check();
    await page.getByLabel("两位成员共同收到的材料").fill(evidence?"named-evidence":"review fixture");
    await button("确认只读分工").click();
    await panel.getByRole("region", { name: "核对结果" }).waitFor();
    await panel.screenshot({ path: path.join(root, "browser/members.png") });
    await page.setViewportSize({ width: 390, height: 844 });
    await panel.screenshot({ path: path.join(root, "browser/mobile.png") });
    if (await panel.evaluate((n) => n.scrollWidth > n.clientWidth))
      throw Error("overflow");
    await page.reload();
    await openMembers();
    await panel.getByRole("region", { name: "核对结果" }).waitFor();
    if(evidence) for(const name of ["logic.txt","tests.txt"])
      await panel.getByText(name,{exact:true}).waitFor();
    await button("汇总结果").click();
    await panel.waitFor({ state: "hidden" });
    await openMembers();
    await button("与 dd 新建对话").click();
    await panel.waitFor({ state: "hidden" });
    await page.setViewportSize({ width: 1440, height: 960 });
    await page.goto(origin + "/?view=rooms");
    await button("本 Core 讨论").click();
    for (const name of ["dd", "verify"])
      await page.getByLabel("点名 " + name).check();
    await page.getByLabel("本地发言").fill("room review");
    await button("发送并点名 2 人").click();
    await panel.getByText("verify", { exact: true }).waitFor();
    await panel.screenshot({ path: path.join(root, "browser/room.png") });
    await page.reload();
    await button("本 Core 讨论").click();
    await panel.getByText("dd", { exact: true }).waitFor();
  } catch (e) {
    await page.screenshot({path:path.join(root,"member-failure.png")});
    console.error(
      (await panel.innerText({ timeout: 500 }).catch(() => "")).slice(0, 260),
    );
    throw e;
  } finally {
    await browser.close();
  }
})().catch((e) => {
  console.error(e.message.split("\n").slice(0,9).join("\n"));
  process.exitCode = 1;
});
