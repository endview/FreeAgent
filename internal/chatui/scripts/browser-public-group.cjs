// A loopback management page and the real isolated HTTPS administrator adapter.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { chromium } = require("playwright");

(async () => {
  const origin = process.env.FREEAGENT_PUBLIC_SEARCH_ORIGIN;
  const local = process.env.FREEAGENT_TEST_LOCAL_ORIGIN;
  assert.equal(new URL(origin).hostname, "127.0.0.1");
  assert.equal(new URL(local).hostname, "127.0.0.1");
  const browser = await chromium.launch({
    headless: true,
    channel: process.env.FREEAGENT_BROWSER_CHANNEL || "chrome",
  });
  const shot = process.env.FREEAGENT_UI_ARTIFACTS;
  if (shot) fs.mkdirSync(shot, { recursive: true });
  try {
    const desk = await browser.newPage({
      viewport: { width: 1280, height: 900 },
    });
    const publicContext = await browser.newContext({
      ignoreHTTPSErrors: true,
      viewport: { width: 1280, height: 900 },
    });
    const page = await publicContext.newPage();
    // Keep the test browser off the host clipboard.
    await page.addInitScript(() => {
      Object.defineProperty(navigator, "clipboard", {
        value: { writeText: async text => { window.lastCopied = text; } },
      });
    });
    const errors = [];
    for (const p of [desk, page])
      p.on("pageerror", (e) => errors.push(e.message));
    const button = (p, name) => p.getByRole("button", { name, exact: true });
    async function checkActionRows(messages) {
      assert.equal(await button(messages,"更多操作").count(),0);
      const groups = messages.getByRole("group",{name:"消息操作"});
      assert(await groups.count() > 0);
      assert(await groups.evaluateAll(rows=>rows.every(row=>{
        const centers = [...row.children].map(child=>{
          const {top,height} = child.getBoundingClientRect();
          return height ? top + height / 2 : null;
        }).filter(y=>y!==null);
        return centers.length >= 2 && Math.max(...centers) - Math.min(...centers) <= 1
          && row.scrollWidth <= row.clientWidth + 1;
      })), "Message actions must stay on one line");
    }
    async function checkCopy(post, expected) {
      await button(post,"复制原文").click();
      await button(post,"已复制").waitFor({timeout:5000});
      assert.equal(await page.evaluate(()=>window.lastCopied),expected);
    }
    let unopenedRequests = 0;
    page.on("request", (r) => {
      if (new URL(r.url()).pathname.startsWith("/api/group-room"))
        unopenedRequests++;
    });
    await page.goto(origin);
    await page
      .getByLabel("管理员密码", { exact: true })
      .fill("public fixture only password");
    await button(page, "进入工作台").click();
    await button(page, "讨论室").waitFor();
    assert.equal(unopenedRequests, 0);
    await button(page, "讨论室").click();
    await page.getByText("添加第一位讨论成员", { exact: true }).waitFor();
    await button(page, "外部助手").click();
    const webPicker = page.getByRole("dialog", { name: "外部助手" });
    for (const name of ["Codex CLI", "Claude Code", "Antigravity"])
      await webPicker.getByText(name, { exact: true }).first().waitFor({timeout:5000});
    if (shot) {
      for (const width of [1440,375]) {
        await page.setViewportSize({width,height:900});
        await webPicker.screenshot({path:path.join(shot,"admin-assistants-"+width+".png")});
        assert(await webPicker.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
      }
      await page.setViewportSize({width:1440,height:960});
    }
    await button(webPicker, "取消").click();
    await button(page, "讨论室成员").click();
    await page.getByRole("region", { name: "讨论室成员设置" }).waitFor();
    assert.equal(
      await page.getByRole("button", { name: "启用默认讨论室" }).count(),
      0,
    );

    await desk.goto(
      local +
        "/?view=cores&section=group#key=" +
        encodeURIComponent(process.env.FREEAGENT_TEST_LOCAL_KEY),
    );
    const settings = desk.getByRole("region", { name: "讨论室成员设置" });
    await settings.getByLabel("review", { exact: true }).check();
    await settings.getByLabel("允许已登录的公网管理员读写此讨论室").check();
    await button(settings, "启用默认讨论室").click();
    await settings.getByText("讨论室设置已保存。").waitFor();
    await settings.locator("summary").filter({hasText:"的点名回复"}).click();
    await settings.getByLabel("接收讨论室点名", { exact: true }).check();
    await settings.getByLabel("允许使用房间资料工具", { exact: true }).check();
    await settings
      .getByRole("combobox", { name: "讨论室专用本地空间" })
      .click();
    await desk.getByRole("option", { name: "讨论室专用空间" }).click();
    await button(settings, "保存点名设置").click();
    await settings.getByText("点名回复设置已保存。").waitFor();
    await button(settings, "外部助手").click();
    const picker = desk.getByRole("dialog");
    const authURL = "**/api/group-room/assistants/google";
    const checkURL = "**/api/group-room/assistants";
    const agy = picker.locator("section").filter({hasText:"Antigravity"});
    await desk.route(authURL,async (route)=>{
      const body = route.request().postDataJSON();
      if(body.action==="start")return route.fulfill({json:{id:"demo-only",url:"https://accounts.google.com/o/oauth2/auth"}});
      if(body.action==="finish"){
        assert.equal(body.id,"demo-only");
        assert.equal(body.code,"demo-local-only");
        return route.fulfill({json:{connected:true}});
      }
      return route.fulfill({json:{}});
    });
    await desk.route(checkURL,async route=>{
      if(route.request().postDataJSON().kind!=="agy")return route.continue();
      assert.equal(route.request().postDataJSON().google,true);
      return route.fulfill({json:{ready:true,version:"1.6.2"}});
    });
    await button(agy,"API Key").click();
    await button(agy,"检测 Antigravity").waitFor();
    await button(agy,"Google 个人账号").click();
    await button(agy,"登录 Google").click();
    const otp = agy.getByLabel("Google 授权码");
    await otp.waitFor();
    assert.equal(await otp.getAttribute("type"),"password");
    assert.equal(await button(agy,"完成登录").isDisabled(),true);
    if(shot)await desk.screenshot({path:path.join(shot,"google-login.png")});
    await desk.setViewportSize({width:390,height:844});
    if(shot)await desk.screenshot({path:path.join(shot,"google-mobile.png"),animations:"disabled"});
    const bounds = await picker.boundingBox();
    assert.ok(bounds && bounds.x>=0 && bounds.x+bounds.width<=390,"login outside viewport");
    assert.ok(await picker.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
    await otp.fill("demo-local-only");
    await button(agy,"完成登录").click();
    await button(agy,"加入").click();
    await agy.getByText("已登录",{exact:true}).waitFor();
    await button(agy,"移出").click();
    await button(agy,"退出登录").click();
    await button(agy,"确认退出").click();
    await button(agy,"登录 Google").waitFor();
    await desk.setViewportSize({width:1280,height:900});
    await desk.unroute(authURL);
    await desk.unroute(checkURL);
    for (const name of ["Codex CLI","Claude Code"]) {
      const isCodex=name==="Codex CLI";
      const row=picker.locator("section").filter({hasText:name});
      await button(row,isCodex?"登录 ChatGPT":"启动 Claude Code 登录").click();
      await row.getByRole("link").waitFor();
      const link=await row.getByRole("link").getAttribute("href");
      assert.equal(new URL(link).hostname,isCodex?"auth.openai.com":"claude.ai");
      if(isCodex)await row.getByText("DEMO-ONLY",{exact:true}).waitFor();
      if(shot)await desk.screenshot({path:path.join(shot,isCodex?"codex-login.png":"claude-login.png"),animations:"disabled"});
      await button(row,"加入").click();
      assert.equal(await row.getByLabel("允许公网点名").count(),0);
      await button(row,"移出").click();
      await button(row,"断开登录").click();
      await button(row,"确认断开").click();
      await button(row,isCodex?"登录 ChatGPT":"启动 Claude Code 登录").waitFor();
      await button(row,isCodex?"已有 CLI 登录":"API Key").click();
    }
    for (const name of ["Codex CLI","Claude Code"]) {
      await button(picker,"检测 "+name).click();
      await button(picker,"加入").click();
      const option=picker.locator("section").filter({hasText:name});
      if(name==="Codex CLI"){
        const advanced = option.getByText("上下文与高级设置", { exact: true });
        await advanced.click();
        const reminder = option.getByLabel("超时提醒（秒）");
        assert.equal(await reminder.inputValue(), "3600");
        await reminder.fill("3601");
        assert(await button(picker, "确认修改").isDisabled());
        await reminder.fill("3600");
        assert(await button(picker, "确认修改").isEnabled());
        await advanced.click();
        await option.getByRole("combobox",{name:"Codex 模型",exact:true}).click();
        await desk.getByRole("option",{name:"gpt-test",exact:true}).click();
        await option.getByRole("combobox",{name:"Codex 思考强度",exact:true}).click();
        await desk.getByRole("option",{name:"高",exact:true}).click();
      }
      await option.getByLabel("允许公网点名").check();
      if(name==="Codex CLI")await option.getByLabel("可接收资料").check();
    }
    if(shot)await desk.screenshot({path:path.join(shot,"room-assistants.png")});
    await button(picker,"确认修改").click();
    await picker.waitFor({state:"hidden"});
    if (shot)
      await desk.screenshot({ path: path.join(shot, "group-settings.png") });
    await page.reload();
    await button(page, "进入讨论室").click();
    const messages = page.getByRole("list", { name: "房间消息" });
    await page.getByLabel("房间发言").fill("先记一条，不点名。");
    await button(page, "发到房间").click();
    await messages.getByText("先记一条，不点名。").waitFor();
    await button(page, "点名成员").click();
    await page.getByRole("dialog").locator(".member-row").filter({hasText:"本 Core"}).click();
    await button(page, "完成 (1)").click();
    await page.getByLabel("房间发言").fill("请回复这个问题。");
    await button(page, "请 1 位回复").click();
    await messages.getByText("已收到讨论室点名。").waitFor();
    await page.reload();
    await messages.getByText("已收到讨论室点名。").waitFor();
    assert.equal(await messages.getByText("请回复这个问题。").count(), 1);
    assert.equal(await messages.locator(".room-byline button").count(), 0);
    await checkCopy(messages.locator(".room-me").last(), "请回复这个问题。");
    await checkCopy(messages.locator(".room-them").last(), "已收到讨论室点名。");
    await button(page,"成员设置").click();
    await button(page,"成员改名").click();
    const rename=page.getByRole("dialog");
    await rename.getByLabel("成员显示名").fill("资料核对员");
    await button(rename,"保存显示名").click();
    await page.getByText("成员显示名已保存。").waitFor();
    const card=page.getByRole("article",{name:"Codex",exact:true});
    await button(card,"更换头像 Codex").click();
    await page.getByRole('dialog').getByRole('button',{name:"GPT",exact:true}).click();
    await button(page.getByRole('dialog'),"保存头像").click();
    await page.getByRole('dialog').waitFor({state:"hidden"});
    await card.locator("img").waitFor();
    await button(card,"设为默认").click();
    await button(card,"默认回复").waitFor();
    if(shot)await page.screenshot({path:path.join(shot,"room-roster.png")});
    await button(page,"进入讨论室").click();
    await messages.getByText("资料核对员",{exact:true}).waitFor();
    await page.reload();
    await messages.getByText("资料核对员",{exact:true}).waitFor();
    await page.getByLabel("房间发言").fill("native-test case-42 查询文档");
    await button(page,"请 1 位回复").click();
    assert.equal(await page.getByPlaceholder("输入关键词，留空不联网").count(),0);
    await button(page.getByRole("dialog"),"确认发送").click();
    await messages.getByText("已联网搜索",{exact:true}).waitFor();
    // An ordinary remembered grant cannot start a billable image turn.
    await page.getByLabel("房间发言").fill("case-42 生图验收，帮我画一张色卡");
    await page.locator(".room-send").click();
    const imageConfirm=page.getByRole("dialog",{name:"确认生成图片"});
    await button(imageConfirm,"确认生图").click({timeout:5000});
    const imagePreview=button(messages,"查看原图");
    await imagePreview.waitFor({timeout:15000});
    await page.reload();
    await imagePreview.waitFor({timeout:10000});
    await imagePreview.click();
    const enlarged=page.getByRole("dialog",{name:/生成的图片/});
    await enlarged.getByRole("img").waitFor();
    assert.equal(await enlarged.getByRole("img").evaluate(async img=>{await img.decode();return img.naturalWidth}),512);
    await page.keyboard.press("Escape");
    const imageFile=page.waitForEvent("download");
    await messages.getByRole("link",{name:"下载原图"}).click();
    assert.equal(fs.readFileSync(await (await imageFile).path()).subarray(1,4).toString(),"PNG");
    if (shot) {
      for(const width of [1440,375]){
        await page.setViewportSize({width,height:900});
        await imagePreview.scrollIntoViewIfNeeded();
        assert(await page.locator(".room-scroll").evaluate(el=>el.scrollWidth<=el.clientWidth+1));
        await page.screenshot({path:path.join(shot,"room-image-"+width+".png")});
      }
      await page.setViewportSize({width:1440,height:960});
    }
    await page.getByLabel("房间发言").fill("native-test case-42 继续查询并整理成文档");
    await page.getByLabel("生成文档名称").fill("搜索成果");
    await button(page,"请 1 位回复").click();
    await messages.getByText("已联网搜索",{exact:true}).nth(1).waitFor();
    await messages.getByRole("button",{name:/搜索成果.md.*v1/}).click();
    const doc=page.getByRole("dialog");
    const download=page.waitForEvent("download");
    await button(doc,"下载").click();
    assert.equal((await download).suggestedFilename(),"搜索成果.md");
    await button(doc,"继续完善").click();
    await page.getByLabel("房间发言").fill("native-test case-42 补充细节");
    await button(page,"请 1 位回复").click();
    await doc.getByLabel(/同时发送/).check();
    await button(doc,"确认发送").click();
    await messages.getByRole("button",{name:/搜索成果.md.*v2/}).click();
    if(shot)await page.screenshot({path:path.join(shot,"room-document.png")});
    await button(doc,"上一版").click();
    await doc.getByText("v1",{exact:true}).waitFor();
    await page.keyboard.press("Escape");
    await checkActionRows(messages);
    await button(messages.locator(".room-them").last(),"保存为资料").click();
    await doc.getByLabel("文档名称").fill("手动整理.md");
    await doc.getByLabel("文档正文").fill("可复核的资料");
    await button(doc,"保存到资料库").click();
    await messages.getByText("已保存资料：手动整理.md",{exact:true}).waitFor();
    if(shot)await page.screenshot({path:path.join(shot,"room-auto-search.png")});
    await button(page, "添加资料").click();
    const material = page.getByRole("dialog");
    await material
      .getByLabel("选择文本文件")
      .setInputFiles({
        name: "验收报告.md",
        mimeType: "text/markdown",
        buffer: Buffer.from("case-42：已通过，样本数 17。unshared-attachment-body", "utf8"),
      });
    assert.equal(
      await messages.getByText("验收报告.md", { exact: true }).count(),
      0,
      "selecting a file shared it before sending",
    );
    await page.getByLabel("房间发言").fill("@资料核对员 请查一下本次验收结果，附来源。");
    await button(page, "本次允许查阅").click();
    await button(page, "请 1 位回复").click();
    await messages
      .getByText("验收记录：case-42 已通过。", { exact: true })
      .waitFor();
    await messages.getByText("已读取资料", { exact: true }).waitFor();
    await page.getByRole('button',{name:'点名成员',exact:true}).getByText("Codex",{exact:true}).waitFor();
    await messages.getByText("已搜索房间", { exact: true }).waitFor();
    await button(page, "共享资料").click();
    await material.getByRole("button", { name: /验收报告.md/ }).click();
    await material
      .getByText("case-42：已通过，样本数 17。unshared-attachment-body", { exact: true })
      .waitFor();
    await button(material, "用于这条消息").click();
    await button(page, "移除资料 验收报告.md").click();
    assert.equal(await button(page,"外部助手").count(),1);
    await button(page,"共享资料").click();
    await material.getByRole("button",{name:/验收报告.md/}).click();
    await button(material,"用于这条消息").click();
    await page.getByLabel("房间发言").fill("@Codex @Claude 分别评审");
    await button(page,"请 2 位回复").click();
    const consent=page.getByRole("dialog");
    const share=consent.getByLabel(/同时发送/);
    assert.equal(await share.count(),1);
    assert(!(await share.isChecked()));
    await share.check();
    if(shot)await page.screenshot({path:path.join(shot,"room-consent.png")});
    await button(consent,"确认发送").click();
    await messages.getByText("Codex received case-42",{exact:true}).waitFor();
    await messages.getByText("Claude received text only",{exact:true}).waitFor();
    const workPage = await publicContext.newPage();
    let autoSent=false;
    workPage.on("request", req => {
      if (req.url().endsWith("/submit")) autoSent=true;
    });
    await workPage.goto(page.url());
    const workPost=workPage.getByRole("list",{name:"房间消息"}).getByRole("listitem").filter({hasText:"Claude received text only"}).last();
    await button(workPost,"转为工作任务").click({timeout:10000});
    const work=workPage.getByRole("dialog",{name:"转为工作任务"});
    await work.getByLabel("子任务要求").fill("核对该建议的适用范围");
    if(shot)await work.screenshot({path:path.join(shot,"room-work.png")});
    await button(work,"打开工作草稿").click();
    const draft=workPage.getByRole("textbox",{name:"消息",exact:true});
    await draft.waitFor({timeout:10000});
    await workPage.waitForFunction(()=>document.querySelector('textarea[aria-label="消息"]')?.value.includes("Claude received text only"),undefined,{timeout:5000});
    assert.match(await draft.inputValue(),/Claude received text only/);
    assert.equal(autoSent,false);
    await workPage.close();
    if (shot)
      await page.screenshot({ path: path.join(shot, "group-desktop.png") });
    await page.setViewportSize({ width: 375, height: 812 });
    await button(page, "打开导航").click();
    await button(page.getByRole("dialog"), "讨论室").click();
    await messages.getByText("先记一条，不点名。").waitFor();
    assert(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth + 1,
      ),
    );
    if (shot)
      await page.screenshot({ path: path.join(shot, "group-mobile.png") });
    // Show a running reminder, then an actual interruption on the same post.
    const historyURL="**/api/group-room/posts?**";
    const notesURL="**/api/group-room/assistant-search";
    let simulatedState = "running";
    let hasDraft = false;
    const fullReply = "已核对的来源\n\n" + "这是用于验证完整保存的内容。\n\n".repeat(480) + "完整结束标记";
    await page.route("**/api/group-room/answer",route=>route.fulfill({json:{text:fullReply,bytes:Buffer.byteLength(fullReply)}}));
    let waiting = false, overdue = true;
    await page.route(historyURL,async route=>{
      const response=await route.fetch(),data=await response.json();
      const post=data.posts.find(p=>p.recipients?.length);
      const seat=post.recipients[0].id;
      post.progress = { [seat]: simulatedState };
      if (simulatedState === "running") {
        post.overdue = { [seat]: overdue };
        post.waiting = { [seat]: waiting };
        post.streams = { [seat]: "正在核对来源：\nhttps://example.org/" + "source".repeat(200) };
      }
      post.search={[seat]:hasDraft?{completed:52,failed:0,saved:52,partial:true,sample:true}:{completed:68,failed:0,saved:68}};
      const answer=data.posts.find(p=>p.assistant);
      answer.answer_bytes=Buffer.byteLength(fullReply);
      answer.text="已核对的来源…";
      await route.fulfill({response,json:data});
    });
    const warning = messages.getByRole("status").filter({ hasText: "已超时，仍在运行" });
    await warning.waitFor({ timeout: 10000 });
    const progress = messages.locator(".assistant-progress").filter({ has: page.locator(".assistant-overdue") });
    const stopButton = button(progress, "停止");
    assert(await stopButton.isEnabled());
    for (const width of [1280, 375]) {
      await page.setViewportSize({ width, height: 812 });
      await warning.scrollIntoViewIfNeeded();
      assert(await progress.locator(".assistant-stream").evaluate(el =>
        el.scrollWidth <= el.clientWidth + 1 && ["start", "left"].includes(getComputedStyle(el).textAlign)));
      assert(await page.locator(".room-scroll").evaluate(el => el.scrollWidth <= el.clientWidth + 1));
      const stopBounds = await stopButton.boundingBox();
      assert(stopBounds && stopBounds.x >= 0 && stopBounds.x + stopBounds.width <= width);
      if (shot) await page.screenshot({ path: path.join(shot, "room-overdue-" + width + ".png"), animations: "disabled" });
    }
    waiting = true;
    overdue = false;
    const idle = messages.getByRole("status").filter({ hasText: "等待助手响应" });
    await idle.waitFor({ timeout: 10000 });
    assert(await stopButton.isEnabled());
    assert.doesNotMatch(await idle.innerText(), /已超时|重试/);
    await idle.scrollIntoViewIfNeeded();
    if (shot) await page.screenshot({ path: path.join(shot, "room-waiting.png"), animations: "disabled" });
    waiting = false;
    await idle.waitFor({ state: "hidden", timeout: 10000 });
    assert(await button(messages.locator(".assistant-progress").filter({ has: page.locator(".assistant-stream") }), "停止").isEnabled());
    waiting = overdue = true;
    await messages.getByRole("status").filter({ hasText: "已超时，等待助手响应" }).waitFor({ timeout: 10000 });
    for (const [state, label] of [
      ["idle_timeout", "长时间无响应，已停止"],
      ["oversized_link", "检测到超长链接，已停止"],
      ["repeated_output", "检测到连续重复输出，已停止"],
    ]) {
      simulatedState = state;
      const row = messages.locator(".assistant-progress").filter({ hasText: label });
      await row.waitFor({ timeout: 10000 });
      assert.equal(await idle.count(), 0);
      assert.equal(await button(row, "停止").count(), 0);
      assert(await button(row, "重新询问").isVisible());
      assert(await row.getByRole("button", { name: /查看摘录/ }).isVisible());
      if (shot && state === "repeated_output") {
        await row.scrollIntoViewIfNeeded();
        await page.screenshot({ path: path.join(shot, "room-guard.png"), animations: "disabled" });
      }
    }
    await warning.waitFor({ state: "hidden", timeout: 10000 });
    simulatedState = "authorization_changed";
    const authRow = messages.locator(".assistant-progress").filter({hasText:"请重新授权"});
    await button(authRow,"重新授权").click({timeout:10000});
    const renewDialog = page.getByRole("dialog", {name:/重新授权/});
    await button(renewDialog,"确认重新授权").waitFor({timeout:10000});
    assert(await renewDialog.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
    if (shot) await page.screenshot({path:path.join(shot,"room-reauthorize-mobile.png"),animations:"disabled"});
    await button(renewDialog,"确认重新授权").click();
    await authRow.getByText("授权已更新").waitFor({timeout:10000});
    await page.setViewportSize({width:1280,height:900});
    await button(authRow,"重新授权").click();
    await button(renewDialog,"确认重新授权").waitFor();
    if (shot) await page.screenshot({path:path.join(shot,"room-reauthorize-desktop.png"),animations:"disabled"});
    await button(renewDialog,"取消").click();
    await page.setViewportSize({width:375,height:812});
    simulatedState = "repeated_output";
    await messages.getByText(/检测到连续重复输出/).waitFor({timeout:10000});
    await page.route(notesURL,route=>route.fulfill({json:{completed:hasDraft?52:68,failed:0,excerpts:Array.from({length:hasDraft?52:68},(_,i)=>"示例来源 "+(i+1)),...(hasDraft?{partial:"已核实的部分结论",sample:"异常样本，仅限排查"}:{})}}));
    await page.getByRole("button",{name:/查看摘录/}).click({timeout:10000});
    await page.getByRole("dialog").getByText(/已保存 68 条/).waitFor();
    assert(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));
    if(shot)await page.screenshot({path:path.join(shot,"room-search-recovery.png")});
    const savedNotes=page.waitForEvent("download");
    await button(page.getByRole("dialog"),"下载摘录").click();
    assert.match((await savedNotes).suggestedFilename(),/搜索摘录\.txt$/);
    await page.keyboard.press("Escape");
    const longPost=messages.locator(".room-them").filter({has:button(page,"展开全文")});
    await checkActionRows(messages);
    await checkCopy(longPost,fullReply);
    assert.equal(await messages.getByText("完整结束标记",{exact:true}).count(),0);
    await button(messages,"展开全文").click();
    await messages.getByText("完整结束标记",{exact:true}).waitFor({timeout:5000});
    const fullDownload=page.waitForEvent("download");
    await button(messages,"下载全文").click();
    assert.equal(fs.readFileSync(await (await fullDownload).path(),"utf8"),fullReply);
    await button(messages,"收起全文").click();
    assert.equal(await messages.getByText("完整结束标记",{exact:true}).count(),0);
    hasDraft=true;
    await button(messages,"查看中断详情").click({timeout:10000});
    const recovery=page.getByRole("dialog");
    await recovery.getByText(/已核实的部分结论/).waitFor();
    await recovery.getByText(/异常片段/).click();
    assert(await recovery.getByText(/异常样本，仅限排查/).isVisible());
    assert(await recovery.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
    const dialogBounds = await recovery.boundingBox();
    for(const action of ["下载成果","重新整理"]) {
      const bounds = await button(recovery, action).boundingBox();
      assert(bounds && bounds.y + bounds.height <= dialogBounds.y + dialogBounds.height && bounds.y + bounds.height <= 812);
    }
    if(shot)await page.screenshot({path:path.join(shot,"room-draft-mobile.png"),animations:"disabled"});
    let sent=0;
    await page.route("**/api/group-room/assistant-organize",route=>{
      const data=route.request().postDataJSON();
      assert.deepEqual(Object.keys(data).sort(),["confirmed","group_id","post","request_id","revision","seat"]);
      assert.equal(data.confirmed,true);
      sent++;
      return route.fulfill({json:{id:"organized"}});
    });
    await button(recovery,"重新整理").click();
    assert.equal(sent,0);
    await page.setViewportSize({width:1280,height:900});
    await recovery.getByText(/不重新搜索/).waitFor();
    if(shot)await page.screenshot({path:path.join(shot,"room-organize.png"),animations:"disabled"});
    await button(recovery,"确认整理").click();
    await recovery.waitFor({state:"hidden"});
    assert.equal(sent,1);
    await page.setViewportSize({width:375,height:812});
    hasDraft=false;
    simulatedState = "interrupted";
    await messages.getByText(/搜索中断，未生成最终回答/).waitFor({ timeout: 10000 });
    await page.unroute(notesURL);
    await page.unroute(historyURL);
    await button(page, "暂停讨论").click();
    await button(page, "恢复讨论").waitFor();
    assert(await page.getByLabel("房间发言").isDisabled());
    await button(page, "恢复讨论").click();
    await button(page, "暂停讨论").waitFor();
    // The separate local view must reload the new revision before changing access.
    await desk.reload();
    await settings.getByLabel("允许已登录的公网管理员读写此讨论室").uncheck();
    await button(settings, "保存成员与可见性").click();
    await settings.getByText("讨论室设置已保存。").waitFor();
    await button(page, "刷新讨论室").click();
    await page
      .getByText("当前入口无法访问讨论室", { exact: true })
      .waitFor();
    assert.equal(await messages.count(), 0);
    assert.deepEqual(errors, []);
    console.log(
      "Public group: local opt-in, chat-only reply, sharing, real search/read tool execution, attachment reuse, mobile, pause and revocation passed.",
    );
  } finally {
    await browser.close();
  }
})().catch((e) => {
  console.error(e);
  process.exitCode = 1;
});
