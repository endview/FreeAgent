# FreeAgent v9.2.0-dev.16 · 渠道自动连接与配对修复

- QQ Bot：兼容含特殊字符的消息编号，回复时保留平台原始编号。
- 微信 ClawBot：修复先发普通消息再配对时，后续消息被前一条回执阻塞的问题。
- Linux 和桌面：按账号启动与回收渠道进程，单个账号断开后独立重试。未启用渠道时不运行渠道子进程。
- Web：区分服务、平台和配对状态，展示最近收发与故障原因。配对命令支持倒计时和复制，成功后直接打开已有会话。Telegram 仍需管理员批准。

**升级提示**：dev.15 用户无需迁移数据库。以前单独部署了渠道服务的用户，请先停止对应旧渠道进程并保留同步记录，再切换新版本。更早的 Core 请先确认 schema 4 升级要求。

[渠道指南](https://github.com/endview/FreeAgent/blob/v9.2.0-dev.16/docs/CHANNELS.md) · [部署与升级](https://github.com/endview/FreeAgent/blob/v9.2.0-dev.16/docs/SERVER_DEPLOYMENT.md) · [版本差异](https://github.com/endview/FreeAgent/compare/v9.2.0-dev.15...v9.2.0-dev.16)

Windows 和 Linux x64 便携包未签名，下载后请核对 SHA256SUMS.txt。
