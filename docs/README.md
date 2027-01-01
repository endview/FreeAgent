# FreeAgent 使用指南

[返回首页](../README.md) · [下载便携包](https://github.com/endview/FreeAgent/releases/tag/v9.2.0-dev.19) · [本版变化](https://github.com/endview/FreeAgent/blob/v9.2.0-dev.19/docs/RELEASE_NOTES_V9_2_0_DEV_19.md) · [常见问题](#常见问题)

以下操作以 **v9.2.0-dev.19 开发预览版**为准。在解压目录执行 `./bin/freeagent --version`（Windows 用 `.\bin\freeagent.exe --version`）可核对实际版本。

## 从一个任务开始

1. **打开工作台。** [Windows](PORTABLE.md) 解压后双击 `FreeAgent.exe`；[Linux](LINUX_PORTABLE.md) 用普通用户运行 `./FreeAgent`。两者都自带数据库。
2. **接入模型。** 对话页点「配置模型」，或进入「设置 → 工作台设置 → 模型与 Key」。填好服务地址、Key 和模型，点「保存并使用模型」。[配置参考](CONFIGURATION.md)
3. **核对一份文件。** 把不含敏感信息的文本放进工作区，试试[只读审阅示例](../examples/README.md)。如要找网络资料，另查[联网搜索](WEB_SEARCH.md)。

## 按场景查找

| 你想做什么 | 从哪里操作 | 详细说明 |
| --- | --- | --- |
| 让助手读文件、生成结果 | 在对话里添加附件，或授权工作区内的路径 | [附件与导出](ATTACHMENTS.md) · [文件工具](CONFIGURATION.md#file-tools) |
| 管理多轮对话 | 选择对话、整理空间、查看本轮详情 | [会话与回收站](CONVERSATION_MANAGEMENT.md) · [上下文](CONTEXT_MANAGEMENT.md) · [记忆](MEMORY.md) |
| 在当前对话请人协作 | [输入 @ 选择成员、分工、接力或转入房间](MULTI_CORE_GUIDE.zh-CN.md#主对话协作) |
| 请多个助手评审同一份资料 | 讨论室中点名。**整个房间都能看到消息与资料** | [开通讨论室与点名](MULTI_CORE_GUIDE.zh-CN.md#讨论室) |
| 单独核对另一个 Core 的文件 | 在本地对话点「委派核对」，预览要发出的内容 | [三个 Core 实操](MULTI_CORE_GUIDE.zh-CN.md#三-core-实操) · [同机 CLI](MULTI_CORE_LOCAL.md) |
| 从聊天软件或浏览器使用 | 渠道连接和公网登录分别配置 | [渠道](CHANNELS.md) · [投递授权](REPLY_DELIVERY.md) · [服务器部署](SERVER_DEPLOYMENT.md) · [公网 Web](PUBLIC_WEB.md) |
| 扩展能力 | 设置 → 能力管理 | [MCP](CONFIGURATION.md#mcp) · [浏览器与桌面](AUTOMATION_EXTENSIONS.md) · [扩展开发](EXTENSION_DEVELOPMENT_GUIDE.md) |

## 常见问题

| 现象 | 先做什么 |
| --- | --- |
| 可以聊天，但读不到工作区里的文件 | 先选内置本地空间。自行新建的空间默认是 `None`，请核对[权限与文件范围](CONFIGURATION.md#file-tools) |
| 可以聊天，但搜不到网页 | 「自动」不附送搜索服务。[核对模型和搜索连接](WEB_SEARCH.md#设置) |
| 成员已加入，点名却没回复 | 去目标 Core 核对点名回复和专用空间；文件接单是另一个开关。[成员排查](MULTI_CORE_GUIDE.zh-CN.md#故障排查) |
| 运行中断，结果未知 | 先核对外部结果，避免重复写入或发送。[未确认操作](UNRESOLVED_OPERATIONS.md) · [恢复流程](RECOVERY.md) |
| 换机器、更新或无法启动 | [启动诊断](DIAGNOSIS_AND_UPDATES.md) → [备份、验证和恢复](POSTGRESQL.md#在线备份与恢复)。单独保护工作区和凭据 |

## 开发与维护

[贡献指南](../CONTRIBUTING.md) · [安全反馈](../SECURITY.md) · [模型协议](PROVIDER_CONTRACT.md) · [命令生命周期](COMMAND_SESSIONS.md) · [扩展工具包](../extension-kit/README.md)

需要查某个版本的变化，请看[发布记录](https://github.com/endview/FreeAgent/releases)。带有 `PLAN`、`VALIDATION`、`IMPLEMENTATION` 或日期的文件记录当时的计划、测试或实现；它们不代表当前默认行为。
