<a name="top"></a>

<h1 align="center"><img src="docs/showcase/mark.svg" width="36" alt=""> FreeAgent</h1>

<p align="center"><strong>简体中文</strong> · <a href="README.en.md">English</a> · <a href="README.zh-TW.md">繁體中文</a></p>

<p align="center"><strong>在一个对话里读文件、查资料、写报告。需要第二份意见时，让两位助手并行核对。</strong></p>

<p align="center">
  <a href="https://github.com/endview/FreeAgent/releases/tag/v9.2.0-dev.19"><img src="docs/showcase/preview.svg" alt="FreeAgent v9.2.0-dev.19"></a>
  <a href="https://github.com/endview/FreeAgent/releases"><img src="docs/showcase/platforms.svg" alt="Windows x64, Linux x64"></a>
  <a href="LICENSE"><img src="docs/showcase/license.svg" alt="AGPL-3.0-only"></a>
</p>

<p align="center"><a href="#start">快速上手</a> · <a href="#members">双人评审</a> · <a href="#cores">多 Core</a> · <a href="#download">下载</a></p>

<p align="center"><img src="docs/showcase/workbench.png" alt="工作台示例：对照两版性能数据，查看工具调用，取回生成的 Markdown 报告。"></p>
<p align="center"><em>工作台示例：对照两版性能数据，查看工具调用，取回生成的 Markdown 报告。</em></p>

<a name="start"></a>

## 第一次使用

从一个默认助手开始。便携包自带 Web 界面和 PostgreSQL，你只需要接入自己的模型。

1. <strong>启动。</strong>完整解压后，Windows 双击 `FreeAgent.exe`，Linux 用普通用户运行 `./FreeAgent`。
2. <strong>接入模型。</strong>在对话页点「配置模型」，填写服务地址和密钥，选择模型后点「保存并使用模型」。
3. <strong>试一次文件任务。</strong>把两份不含敏感信息的报告放进 `workspace/`，然后发送：

```text
对比 report-A.md 和 report-B.md，列出变化并引用原句。先给我预览，确认后再写入 review.md。
```

> 新安装的内置本地空间默认在写入前请求确认。使用远端模型时，任务所需内容可能发送给模型服务商。联网搜索需要模型原生支持或单独的搜索服务。

<a name="members"></a>

## 一个 Core，两位评审

受信本机入口。每位 Agent 都可以有自己的职责、模型和对话，使用同一个 Core 的运行服务。换助手不用重启，也不需要再部署一套数据库。

在本机「设置 → 管理成员」新建代码工程师和测试工程师，开启「多 Agent 协作」。回到主对话输入 `@`，从菜单依次选中两位成员，再写共同任务。也可以在两个标签后分别写任务。

<p align="center"><img src="docs/showcase/members.png" alt="本 Core 成员 · 界面节选，成员名为展示示例。"></p>
<p align="center"><em>本 Core 成员 · 界面节选，成员名为展示示例。</em></p>

```text
规则：满 100 元免运费。
实现：订单金额大于 100 元时免运费。
已有测试：99 元收运费；101 元免运费。
```

核对输入框上方的分工再发送。下面是核对方向示例，完成后可点「汇总已有结果」。

| 成员 | 核对重点 |
| --- | --- |
| 代码工程师 | 恰好 100 元时应当免运费，但当前实现会收费。 |
| 测试工程师 | 补上金额为 100 元的用例，预期运费为 0。 |

<details>
<summary>也可以直接说出分工</summary>

按图中的名称创建两位成员并开启协作后，可以在默认助手的本机普通对话里使用这句中文指令：

```text
让代码工程师查逻辑，让测试工程师看测试
```

识别到明确的双人只读句式后，先生成可编辑草稿，确认发送才会执行。手打或粘贴的 `@姓名` 只是文字。涉及文件时先设置允许访问的工作区子目录，留空时禁用文件工具。

</details>

<a name="arch"></a>

## 一个 Core 如何工作

Agent 是负责工作的助手，Core 是它们共用的运行环境。一个 Core 就能做双人评审。要请另一个独立环境核对它自己的资料时，再接入其他 Core。

<p align="center"><img src="docs/showcase/architecture.svg" alt="同一 Core 内按成员授权，跨 Core 时另行确认外发内容。"></p>
<p align="center"><em>同一 Core 内按成员授权，跨 Core 时另行确认外发内容。</em></p>

<details>
<summary>谁能管理另一个 Core？</summary>

在同一台主机上，目标 Core 先授权来源，来源方才能在 Full 权限的本机对话中核对差异、确认切换目标的默认模型。主 Core 只是当前浏览器的选择偏好，没有额外管理权。

</details>

<a name="cores"></a>

## 和多个 Core 一起工作

讨论室适合共同评审。比如把一份性能报告发给房间，点名性能分析师核对数据，再请发布评审判断风险。

<p align="center"><img src="docs/showcase/discussion.png" alt="多 Core 讨论室 · 同一份报告，两种评审视角"></p>
<p align="center"><em>多 Core 讨论室 · 同一份报告，两种评审视角</em></p>

<strong>点名决定请谁回复，不是私发。</strong>房间成员都能看到发言与共享资料。需要独立核对时，从受信本机普通对话发起委派，按目标预览材料，结果回到原对话。

<details>
<summary>本 Core 讨论和跨 Core 委派的区别</summary>

本地房间未设默认回复成员时，不点名只保存发言，房间回复不继承个人文件工具。跨 Core 委派需另行配对和开启接单，回执不自动触发模型。本机授权管理在设置中；Web 点名不改变聊天渠道的权限。[主对话协作手册](docs/MULTI_CORE_GUIDE.zh-CN.md#主对话协作)

</details>

<a name="download"></a>

## 下载与升级

[Windows x64](https://github.com/endview/FreeAgent/releases/download/v9.2.0-dev.19/FreeAgent-v9.2.0-dev.19-windows-amd64-portable.zip) · [Linux x64](https://github.com/endview/FreeAgent/releases/download/v9.2.0-dev.19/FreeAgent-v9.2.0-dev.19-linux-amd64-portable.tar.gz) · [查看源码](https://github.com/endview/FreeAgent/tree/v9.2.0-dev.19) · [发布记录](https://github.com/endview/FreeAgent/releases)

便携包未签名，下载后请核对发布页的 `SHA256SUMS.txt`。

在 Debian 服务器上常驻运行？使用[原生一键安装](docs/SERVER_DEPLOYMENT.md#一键安装)，默认开启 WebUI，自动创建管理员并设置开机自启。

<details>
<summary>Linux 启动命令与升级注意事项</summary>

```sh
./FreeAgent
```

完整解压后，在便携包目录中以普通用户运行。升级前等待任务结束并核对备份；回退时使用升级前的兼容副本。

</details>

<a name="docs"></a>

## 指南与参考

| 主题 | 文档 |
| --- | --- |
| 模型与文件 | [模型与权限](docs/CONFIGURATION.md) · [附件](docs/ATTACHMENTS.md) · [联网搜索](docs/WEB_SEARCH.md) |
| 团队与渠道 | [多 Core 与讨论室](docs/MULTI_CORE_GUIDE.zh-CN.md) · [消息渠道](docs/CHANNELS.md) |
| 接入与维护 | [服务器部署](docs/SERVER_DEPLOYMENT.md) · [公网 Web](docs/PUBLIC_WEB.md) · [备份与恢复](docs/POSTGRESQL.md) |
| 扩展能力 | [浏览器与桌面工具](docs/AUTOMATION_EXTENSIONS.md) · [扩展开发](docs/EXTENSION_DEVELOPMENT_GUIDE.md) |

---

[贡献指南](CONTRIBUTING.md) · [安全反馈](SECURITY.md) · [AGPL-3.0-only](LICENSE) · [第三方声明](THIRD_PARTY_NOTICES.md) · [回到顶部](#top)
