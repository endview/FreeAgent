# FreeAgent v9.2.0-dev.4

开发预发行版。可从建房 Core 的本机 Web 打开「讨论室 → 外部助手」，启动官方 CLI 的登录流程。

- Codex CLI：显示 ChatGPT 设备码和 OpenAI 验证链接，支持复制、等待授权、取消和断开。
- Claude Code：启动原版 CLI 的订阅登录，由官方页面和 CLI 直接完成授权。本机 Web 不收集授权码。远程 Linux 主机可查看本次回调端口，复制 SSH 转发参数。
- 新建的个人登录按 Core 隔离，仅限本机本人点名。换号后须重新加入，原有 CLI 登录、API Key 和 Antigravity 方式保留。

第三方程序和账号不随包分发。真实 CLI 已验证登录发起和取消，成功登录与换号使用模拟账号验证，未实测个人订阅扣费。

从 v9.2.0-dev.3 升级无需迁移数据库，升级不会重置用户数据。请备份后再切换程序。详见[操作说明](https://github.com/endview/FreeAgent/blob/v9.2.0-dev.4/docs/ROOM_ASSISTANTS.zh-CN.md)。
