# FreeAgent v9.2.0-dev.8 · 项目上下文与 Web 操作修复

- 普通项目现在能正确追问、读取用户上传的文本和图片。按真实空间来源选择历史、摘要和成员指令，保留渠道隐私和工具权限。
- 普通与配套恢复在写入前检查身份冲突。停止原实例及其托管数据库，保留安全备份并将原数据目录完整归档后，恢复到已登记的原路径；不要删除实例索引。不支持复制同一 Core 身份启动。
- 停止等待、上游结果未知和暂停队列分别提示。会话列表按实际入口显示与筛选，历史证据不足时显示未细分。
- 分支编辑支持多行。Memory 有空状态及应用内确认，离开前提示未保存的密钥，退出前保护草稿。诊断页展示应用版本与提交。
- HTTPS 会话检查失败时可重试；不延长会话或绕过认证。公网扩大网络权限仍需本机确认。

新装 Debian 12 AMD64：

```sh
curl -fsSL --proto '=https' --proto-redir '=https' https://github.com/endview/FreeAgent/releases/download/v9.2.0-dev.8/install.sh | sudo sh
```

现有实例先核对任务并备份，再使用发行包内安装器升级。详见[部署说明](https://github.com/endview/FreeAgent/blob/v9.2.0-dev.8/docs/SERVER_DEPLOYMENT.md)和[验收范围](https://github.com/endview/FreeAgent/blob/v9.2.0-dev.8/docs/VALIDATION_V9_2_0_DEV_8.md)。本版为预发行，不代表全部 130 项 Web 场景均已验收。
