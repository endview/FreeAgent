const assert = require("node:assert/strict");
const fs = require("node:fs");
const http = require("node:http");
const path = require("node:path");
const { chromium } = require("playwright");

const root = process.env.FREEAGENT_UI_TEST_ROOT;
const artifacts = process.env.FREEAGENT_UI_ARTIFACTS;
if (!root || !artifacts)
  throw new Error("Run test-frontend.py --only first-use.");

const inputFile = "notes.txt";
const inputContent = "FIRST_USE_READ_PROOF";
const outputFile = "summary.txt";
const outputContent = "FIRST_USE_WRITE_PROOF";
const searchQuery = "freeagent fixture query";
const source = "https://example.org/first-use";
const prompts = {
  read: "读取工作区中的 notes.txt。",
  write: "在工作区创建 summary.txt。",
  search: "联网搜索 FreeAgent 示例并给出来源。",
};
const scenarios = {
  [prompts.read]: {
    name: "file_read",
    args: { path: inputFile },
    proof: inputContent,
    answer: "已读取样本文件。",
  },
  [prompts.write]: {
    name: "file_create",
    args: { path: outputFile, content: outputContent },
    proof: outputFile,
    answer: "已创建摘要文件。",
  },
  [prompts.search]: {
    name: "web_search",
    args: { query: searchQuery, count: 1 },
    proof: source,
    answer: `已找到来源：[样本结果](${source})。`,
  },
};

function createFixture(checks) {
  return http.createServer(async (req, res) => {
    const url = new URL(req.url, "http://127.0.0.1");
    const json = (body, code = 200) => {
      res.writeHead(code, { "Content-Type": "application/json" });
      res.end(JSON.stringify(body));
    };
    if (
      url.pathname === "/outdated/v1/models" ||
      url.pathname === "/v1/models"
    ) {
      const id = url.pathname.startsWith("/outdated")
        ? "outdated-model"
        : "fixture-model";
      return json({ object: "list", data: [{ id, object: "model" }] });
    }
    if (url.pathname === "/search") {
      checks.searchRequests++;
      const valid =
        url.searchParams.get("q") === searchQuery &&
        url.searchParams.get("format") === "json";
      return valid
        ? json({
            results: [
              {
                title: "样本结果",
                url: source,
                content: "Synthetic search evidence.",
              },
            ],
          })
        : json({ error: "unexpected query" }, 400);
    }
    if (url.pathname !== "/v1/chat/completions") return json({}, 404);
    try {
      let raw = "";
      for await (const chunk of req) raw += chunk;
      const body = JSON.parse(raw);
      const messages = body.messages || [];
      const last = messages.at(-1);
      const prompt = [...messages]
        .reverse()
        .find((m) => m.role === "user")?.content;
      const scenario = scenarios[prompt];
      checks.modelRequests++;
      const tools = (body.tools || []).map((tool) => tool.function?.name);
      if (!scenario || body.model !== "fixture-model")
        return json({ error: "unexpected model request" }, 400);
      const message =
        last?.role === "tool"
          ? {
              role: "assistant",
              content: JSON.stringify(last.content).includes(scenario.proof)
                ? scenario.answer
                : "测试工具没有返回预期结果。",
            }
          : tools.includes(scenario.name)
            ? {
                role: "assistant",
                tool_calls: [
                  {
                    index: 0,
                    id: `first-use-${scenario.name}`,
                    type: "function",
                    function: {
                      name: scenario.name,
                      arguments: JSON.stringify(scenario.args),
                    },
                  },
                ],
              }
            : {
                role: "assistant",
                content: `测试模型未收到工具：${scenario.name}`,
              };
      const finish = message.tool_calls ? "tool_calls" : "stop";
      const usage = {
        prompt_tokens: 50,
        completion_tokens: 20,
        total_tokens: 70,
      };
      if (!body.stream)
        return json({
          choices: [{ index: 0, message, finish_reason: finish }],
          usage,
        });
      res.writeHead(200, { "Content-Type": "text/event-stream" });
      res.write(
        "data: " +
          JSON.stringify({
            choices: [{ index: 0, delta: message, finish_reason: null }],
          }) +
          "\n\n",
      );
      res.write(
        "data: " +
          JSON.stringify({
            choices: [{ index: 0, delta: {}, finish_reason: finish }],
            usage,
          }) +
          "\n\n",
      );
      res.end("data: [DONE]\n\n");
    } catch {
      if (!res.headersSent) json({ error: "invalid fixture request" }, 400);
      else res.end();
    }
  });
}

async function main() {
  const data = path.join(root, "data");
  const workspace = path.join(root, "workspace");
  const { origin } = JSON.parse(
    fs.readFileSync(path.join(data, "engine.json"), "utf8"),
  );
  const key = fs.readFileSync(path.join(data, "chat.secret"), "utf8").trim();
  const checks = { modelRequests: 0, searchRequests: 0 };
  const pageErrors = [];
  const fixture = createFixture(checks);
  let browser,
    page,
    stage = "isolated fixture";
  fs.mkdirSync(artifacts, { recursive: true });
  fs.writeFileSync(path.join(workspace, inputFile), inputContent);
  await new Promise((resolve) => fixture.listen(0, "127.0.0.1", resolve));
  const endpoint = "http://127.0.0.1:" + fixture.address().port;
  async function readState(route) {
    const response = await fetch(origin + "/api/" + route, {
      headers: { Origin: origin, "X-FreeAgent-Key": key },
    });
    assert(response.ok, route + " " + response.status);
    return response.json();
  }
  try {
    const channel = process.env.FREEAGENT_BROWSER_CHANNEL;
    browser = await chromium.launch({
      headless: true,
      ...(channel ? { channel } : {}),
    });
    page = await browser.newPage({ viewport: { width: 1440, height: 960 } });
    page.setDefaultTimeout(12000);
    page.on("pageerror", (error) => pageErrors.push(error.name));
    const button = (name) => page.getByRole("button", { name, exact: true });
    const input = (name) => page.getByRole("textbox", { name, exact: true });
    const choose = async (label, option) => {
      await page.getByRole("combobox", { name: label, exact: true }).click();
      await page.getByRole("option", { name: option, exact: true }).click();
    };
    const shot = async (name) => {
      assert(
        await page.evaluate(
          () =>
            document.documentElement.scrollWidth <=
            document.documentElement.clientWidth + 1,
        ),
        "Unexpected horizontal overflow: " + name,
      );
      await page.screenshot({ path: path.join(artifacts, name + ".png") });
    };
    const send = async (text) => {
      await input("消息").fill(text);
      await button("发送消息").click();
    };
    const status = (text) => page.getByRole("status").filter({ hasText: text });
    stage = "cold start";
    await page.goto(origin + "/#key=" + encodeURIComponent(key));
    await button("配置模型").waitFor();
    assert(await button("发送消息").isDisabled());
    assert.equal(
      Object.keys((await readState("environment")).models || {}).length,
      0,
    );
    await shot("first-use-empty-desktop");
    await page.setViewportSize({ width: 390, height: 844 });
    await shot("first-use-empty-mobile");

    stage = "configure first model";
    await button("配置模型").click();
    await input("名称").fill("Local model fixture");
    await input("服务地址").fill(endpoint + "/outdated/v1");
    await page
      .getByRole("checkbox", { name: "无需 Key（仅回环服务）", exact: true })
      .check();
    await button("测试连接").click();
    await status("连接成功").waitFor();
    assert.equal(await input("首个模型").inputValue(), "outdated-model");
    await input("服务地址").fill(endpoint + "/v1");
    assert.equal(await input("首个模型").inputValue(), "");
    await button("测试连接").click();
    await status("连接成功").waitFor();
    assert.equal(await input("首个模型").inputValue(), "fixture-model");
    await button("保存并使用模型").scrollIntoViewIfNeeded();
    await shot("first-use-provider-mobile");
    await button("保存并使用模型").click();
    await button("联网搜索设置").waitFor();
    const environment = await readState("environment");
    const model = environment.models[environment.default_model];
    assert(
      model?.model === "fixture-model" && model.provider_enabled !== false,
    );
    assert.equal(
      checks.modelRequests,
      0,
      "saving must not dispatch a model request",
    );
    checks.firstModelReady = true;

    stage = "workspace read and previewed write";
    await page.setViewportSize({ width: 1440, height: 960 });
    await send(prompts.read);
    await page
      .getByText(scenarios[prompts.read].answer, { exact: true })
      .waitFor();
    assert.equal(
      await page
        .getByRole("region", { name: "待确认操作", exact: true })
        .count(),
      0,
    );
    checks.readWithoutApproval = true;
    await send(prompts.write);
    const approval = page.getByRole("region", {
      name: "待确认操作",
      exact: true,
    });
    await approval.waitFor();
    await approval
      .locator(".approval-preview")
      .filter({ hasText: outputFile })
      .waitFor();
    assert(!fs.existsSync(path.join(workspace, outputFile)));
    await shot("first-use-write-preview");
    await button("批准并继续").click();
    await page
      .getByText(scenarios[prompts.write].answer, { exact: true })
      .waitFor();
    assert.equal(
      fs.readFileSync(path.join(workspace, outputFile), "utf8"),
      outputContent,
    );
    checks.writeAfterApproval = true;

    stage = "first search connection";
    await button("新对话").click();
    await button("联网搜索设置").click();
    await page
      .getByRole("heading", { level: 1, name: "联网搜索", exact: true })
      .waitFor();
    assert.equal((await readState("settings/web-search")).config.mode, "auto");
    await choose("默认搜索方式", "指定搜索 API");
    await choose("搜索服务", "SearXNG（自托管）");
    await button("新增搜索 Key").click();
    await input("Key 名称").fill("Local search fixture");
    await input("服务地址").fill(endpoint);
    await button("保存 Key").click();
    await status("搜索 Key 已保存").waitFor();
    await input("连接名称").fill("fixture-search");
    await button("保存为默认连接").click();
    await status("搜索设置已保存").waitFor();
    let policy = (await readState("settings/web-search")).config;
    assert.equal(policy.default_connection, "fixture-search");
    assert.equal(
      policy.mode,
      "api",
      "saving must preserve the selected search mode",
    );
    assert.equal(
      checks.searchRequests,
      0,
      "saving must not probe the search service",
    );
    checks.searchSavedWithoutProbe = true;

    stage = "search from chat";
    await choose("默认搜索方式", "自动");
    await input("连接名称").fill("next-connection");
    await button("保存搜索设置").click();
    await status("搜索设置已保存").waitFor();
    assert.equal(await input("连接名称").inputValue(), "next-connection");
    policy = (await readState("settings/web-search")).config;
    assert.equal(policy.mode, "auto");
    await button("返回对话").click();
    await send(prompts.search);
    await page.getByRole("link", { name: "样本结果", exact: true }).waitFor();
    assert.equal(
      await page
        .getByRole("link", { name: "样本结果", exact: true })
        .getAttribute("href"),
      source,
    );
    assert.equal(checks.searchRequests, 1);
    assert.equal(checks.modelRequests, 6);
    await shot("first-use-search-desktop");
    await page.setViewportSize({ width: 390, height: 844 });
    await shot("first-use-search-mobile");
    assert.deepEqual(pageErrors, []);
    checks.searchWithCitedSource = true;
  } catch (error) {
    await page
      ?.screenshot({ path: path.join(artifacts, "first-use-failure.png") })
      .catch(() => {});
    throw new Error(stage + ": " + error.message.replaceAll(key, "[redacted]"));
  } finally {
    fs.writeFileSync(
      path.join(artifacts, "first-use-results.json"),
      JSON.stringify(checks, null, 2),
    );
    console.log(JSON.stringify(checks));
    await browser?.close();
    await new Promise((resolve) => fixture.close(resolve));
  }
}

main().catch((error) => {
  console.error(error.message);
  process.exitCode = 1;
});
