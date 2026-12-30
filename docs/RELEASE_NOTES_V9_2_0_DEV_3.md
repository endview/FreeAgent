# FreeAgent v9.2.0-dev.3

开发预发行版，适合试用讨论室外部助手。第三方 CLI 不随包分发。

## 讨论室

- 一个 Core 就能建房，同时点名原生 Core、Codex CLI、Claude Code 和 Antigravity。每位助手独立排队、回答和停止。
- 发送前核对外发内容，按助手逐一选择资料。助手不接收整段历史，不开放工作区、命令或自动互相点名。房间成员可见原帖、资料和回答。
- 按原帖与助手去重，中断后不自动重跑可能已计费的请求。重新询问需要再次确认。

## 连接与权限

从本机「讨论室 → 外部助手」加入。程序须安装在建房 Core 所在主机，公网只能使用本机已授权的助手。

- Codex CLI 使用支持隔离工具的官方 app-server；Claude Code 使用精简模式和 Anthropic API Key。
- Antigravity 为实验支持，需要 Linux、bubblewrap 和官方 agy。支持 Google 个人账号登录或 Gemini API Key，两者不自动切换。真实 agy 已验证登录启动、取消和错误处理；成功换码及跨进程复用使用模拟账号验证，尚未实测个人账号授权及付费模型回复。

[操作说明](https://github.com/endview/FreeAgent/blob/v9.2.0-dev.3/docs/ROOM_ASSISTANTS.zh-CN.md)

## 升级

从 v9.2.0-dev.2 升级不需要迁移数据库。停止在途工作、备份后切换程序；使用协作服务时同步更新对应程序。更早的 schema 1 / 2 请先阅读 [schema 3 离线升级说明](https://github.com/endview/FreeAgent/blob/v9.2.0-dev.3/docs/RELEASE_NOTES_V9_2_0_DEV_2.md)。
