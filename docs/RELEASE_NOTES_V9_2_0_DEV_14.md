# FreeAgent v9.2.0-dev.14 · 讨论室协作、长回复与中断恢复

本次预发行汇总了自 `v9.2.0-dev.9` 以来的讨论室更新。搜索完成后即使生成中断，也可以用已有材料继续整理。

## 主要变化

- **长回复**：讨论室的 Core 和外部助手回复超过 16 KiB 时显示预览，支持展开和下载全文。完整回帖上限为 8 MiB，共享资料仍为 64 KiB。
- **中断恢复**：Antigravity 不再只保留前 32 条可用搜索摘录。重复生成或链接异常时可查看草稿和异常片段。选择「重新整理」并确认后，由原助手根据原问题、草稿和摘录回答，不重新搜索，也不发送异常片段。会产生新的模型调用。
- **执行保护**：连续 6 分钟无有效进展时显示「等待助手响应」，15 分钟仍无进展才停止。总时长默认 60 分钟仅提醒，已有提醒设置沿用。重复输出和超长链接单独拦截。
- **原地重新授权**：升级 Codex CLI、Claude Code 或 Antigravity 后，从失败消息或「接入助手」核对程序版本并确认，保留原成员、头像、模型和权限。不会自动重发消息。
- **房间协作**：可设置默认回复成员、选择上下文和资料范围、配置外部助手模型及思考强度。支持原生搜索、把成果保存为版本化文档和在授权范围内查阅资料。

## 下载与升级

Windows x64 下载 `.zip`，Linux x64 下载 `.tar.gz`。便携包未签名，请用 `SHA256SUMS.txt` 校验。外部 CLI 需单独安装并登录。

全新安装 Debian 12 x86_64：

```sh
curl -fsSL --proto '=https' --proto-redir '=https' https://github.com/endview/FreeAgent/releases/download/v9.2.0-dev.14/install.sh | sudo sh
```

已有实例请先等待任务结束、备份数据，再按[部署说明](https://github.com/endview/FreeAgent/blob/v9.2.0-dev.14/docs/SERVER_DEPLOYMENT.md)升级。使用独立协作邮箱时也要更新邮箱程序。旧版未保存的摘录和已截断的正文无法自动补回。

[外部助手与讨论室](https://github.com/endview/FreeAgent/blob/v9.2.0-dev.14/docs/ROOM_ASSISTANTS.zh-CN.md) · [公网 Web](https://github.com/endview/FreeAgent/blob/v9.2.0-dev.14/docs/PUBLIC_WEB.md) · [版本差异](https://github.com/endview/FreeAgent/compare/v9.2.0-dev.9...v9.2.0-dev.14)
