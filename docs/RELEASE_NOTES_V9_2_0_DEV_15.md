# FreeAgent v9.2.0-dev.15 · 共享讨论室、生图、QQ 与微信

- **跨成员续聊**：选「共享房间」后，Core 和获准的外部助手使用同一套历史选择规则。默认取最近 50 条，最多 256 KiB，优先保留最近的完整回答；超过容量时裁剪。可衔接上一窗口的阶段摘要和已授权资料。消息下方显示实际带入的上下文。
- **共享范围**：可在此浏览器记住本房间的授权。成员重新授权或范围改变时重新确认，单轮和私有模式不会读入其他成员的房间历史。
- **图片**：向 Antigravity 或 Codex CLI 提出生图要求，按次确认。图片可放大、下载，使用助手自身的账号能力。消息操作收在底部同一行。
- **渠道**：QQ Bot 支持出站 WebSocket 私聊和群点名，原回调方式仍可用。微信 ClawBot 支持扫码登录和私聊文字。连接和配对分开处理，默认不联网、不授权文件工具。

## 升级提醒

**已有 Core 的数据库需要离线升级至 schema 4。** 等在途任务结束，停止渠道、协作邮箱和 Owner，保留完整备份。先安装新程序，不要直接启动；逐个 Core 运行新版 `store-upgrade` 后再启动。回退需恢复升级前的备份。详见[部署说明](https://github.com/endview/FreeAgent/blob/v9.2.0-dev.15/docs/SERVER_DEPLOYMENT.md)。全新安装直接使用新格式。

Windows x64 下载 ZIP，Linux x64 下载 tar.gz。便携包未签名，请核对 `SHA256SUMS.txt`。外部 CLI 另行安装、登录。

## 验证范围

已用真实 Core 和 Antigravity 验证跨成员续聊、关闭历史后的隔离及 Antigravity 生图。Codex 生图经过协议与浏览器模拟验证，QQ 和微信经过协议与配对测试；尚未用真实账号完成这三项端到端验收。

[讨论室](https://github.com/endview/FreeAgent/blob/v9.2.0-dev.15/docs/ROOM_ASSISTANTS.zh-CN.md) · [渠道接入](https://github.com/endview/FreeAgent/blob/v9.2.0-dev.15/docs/CHANNELS.md) · [版本差异](https://github.com/endview/FreeAgent/compare/v9.2.0-dev.14...v9.2.0-dev.15)
