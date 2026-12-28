<h1 align="center">FreeAgent</h1>

<p align="center"><strong>简体中文</strong> · <a href="README.en.md">English</a> · <a href="README.zh-TW.md">繁體中文</a></p>

<p align="center"><strong>本地 AI 工作台。让助手读文件、查资料、写报告，写入前由你确认。</strong></p>

<p align="center">
  <a href="https://github.com/endview/FreeAgent/releases/tag/v9.1.0-dev.10"><img src="docs/showcase/preview.svg" alt="Preview v9.1.0-dev.10"></a>
  <a href="https://github.com/endview/FreeAgent/releases"><img src="docs/showcase/platforms.svg" alt="Windows x64, Linux x64"></a>
  <a href="LICENSE"><img src="docs/showcase/license.svg" alt="AGPL-3.0-only"></a>
</p>

<p align="center">
  <a href="https://github.com/endview/FreeAgent/releases/download/v9.1.0-dev.10/FreeAgent-v9.1.0-dev.10-windows-amd64-portable.zip">Windows x64</a> ·
  <a href="https://github.com/endview/FreeAgent/releases/download/v9.1.0-dev.10/FreeAgent-v9.1.0-dev.10-linux-amd64-portable.tar.gz">Linux x64</a> ·
  <a href="https://github.com/endview/FreeAgent/tree/v9.1.0-dev.10" title="预览版对应源码">源码</a> ·
  <a href="docs/README.md">指南</a>
</p>

![FreeAgent 工作台：对比两版移动端性能，右侧查看工具调用、耗时和上下文用量](docs/showcase/workbench.png)

*示例数据：助手比较两版性能报告，生成 Markdown 文件。右侧可以核对它读了什么、做了什么。*

## 第一次使用

便携包自带 Web 界面和 PostgreSQL，不用安装 Go、Node.js 或数据库。**模型需自行接入**，可以先用一个 Core，不需要配置消息渠道或协作服务。

1. **启动。** Windows 完整解压后双击 `FreeAgent.exe`。Linux 使用普通用户运行下方命令，打开终端输出的本机地址。这个地址包含访问凭据，请勿分享。
2. **选模型。** 在对话页点「配置模型」，填写服务地址和密钥，测试连接后选择模型，或手动输入模型 ID。点「保存并使用模型」。
3. **试一次文件任务。** 在包内 `workspace/` 放一份不含敏感信息的 `notes.md`，然后发送：

> 阅读 notes.md，把已决定的事项和未解决的问题分开，注明对应的原文。先给我预览，确认后再写入 review.md。

首次启动时，内置本地空间默认可读工作区，写入前需确认（`Ask`）。自行新建的空间默认关闭工具（`None`）。接入远端模型时，任务所需的内容可能发给模型服务商。

在 Debian 服务器上常驻运行？使用[原生一键安装](docs/SERVER_DEPLOYMENT.md#一键安装)，默认开启 WebUI，自动创建管理员并设置开机自启。

<details>
<summary>Linux 启动命令与升级注意事项</summary>

```sh
tar -xzf FreeAgent-v9.1.0-dev.10-linux-amd64-portable.tar.gz
cd FreeAgent-v9.1.0-dev.10-linux-amd64-portable
./FreeAgent
```

这是未签名的开发预发行版。请按[发布页](https://github.com/endview/FreeAgent/releases/tag/v9.1.0-dev.10)的 `SHA256SUMS.txt` 校验下载。升级前先备份，解压到新目录，沿用原数据目录并配套更新 Core 与渠道程序。默认分支源码与预发行包可能不同。

</details>

## 和多个 Core 一起工作

同一份报告，可以请一个 Core 核对数据，另一个评估发布风险。在讨论室选成员、附资料，按需开启「本次允许查阅」。**点名决定请谁回复，房间成员都能看到发言和共享资料。** 不点名只记录消息。

![讨论室示例：选中性能分析师和发布评审，两位成员分别给出结论](docs/showcase/discussion.png)

只想让指定 Core 核对它本机的文件？从符合条件的本地对话发起「委派核对」，预览外发材料再确认，结果返回原对话。[多 Core 使用指南](docs/MULTI_CORE_GUIDE.zh-CN.md)

<details>
<summary>FreeAgent 和 OpenClaw 怎么选？</summary>

想在一个工作台查看工具调用、核对文件改动，或请两个 Core 评审同一份报告，可以先试 FreeAgent。若主要想在 WhatsApp、Discord 或 Slack 使用助手，先看 [OpenClaw 的渠道指南](https://docs.openclaw.ai/channels)。FreeAgent 的[渠道指南](docs/CHANNELS.md)介绍 Telegram、飞书和 QQ 的接入方式。

</details>

## 按用途查文档

| 想做什么 | 从这里开始 |
| --- | --- |
| 接入模型，启用联网搜索 | [模型与权限](docs/CONFIGURATION.md) · [搜索服务](docs/WEB_SEARCH.md) |
| 查阅附件、记忆与长对话 | [附件](docs/ATTACHMENTS.md) · [记忆](docs/MEMORY.md) · [上下文](docs/CONTEXT_MANAGEMENT.md) |
| 在服务器或聊天渠道使用 | [服务器部署](docs/SERVER_DEPLOYMENT.md) · [公网 Web](docs/PUBLIC_WEB.md) · [Telegram、飞书和 QQ](docs/CHANNELS.md) |
| 增加工具和扩展 | [浏览器与桌面操作](docs/AUTOMATION_EXTENSIONS.md) · [扩展开发](docs/EXTENSION_DEVELOPMENT_GUIDE.md) · [示例](examples/README.md) |
| 备份、排查或恢复 | [PostgreSQL](docs/POSTGRESQL.md) · [诊断与更新](docs/DIAGNOSIS_AND_UPDATES.md) · [恢复](docs/RECOVERY.md) |

<details>
<summary>在命令行继续已有对话</summary>

在 Windows 便携包目录中运行，第二条命令将示例 ID 换成第一条列出的会话 ID：

```powershell
.\bin\freeagent.exe sessions --data-dir .\data\Harness-pg-v1
.\bin\freeagent.exe chat --data-dir .\data\Harness-pg-v1 --resume '<会话ID>'
```

</details>

[贡献指南](CONTRIBUTING.md) · [安全反馈](SECURITY.md) · [AGPL-3.0-only](LICENSE) · [第三方声明](THIRD_PARTY_NOTICES.md) · [历次发布](https://github.com/endview/FreeAgent/releases) · [旧版完整说明](https://github.com/endview/FreeAgent/blob/v9.1.0-dev.8/README.zh-CN.md)
