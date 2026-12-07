# 首用验收：从没配模型到完成任务

日期：2026-12-07。基线：`ed787cf`。本记录针对开发分支，未发布。

## 用户实际走过的路径

| 任务 | 验收结果 |
| --- | --- |
| 接入第一个模型 | 在空白对话点「配置模型」，用 390 px 浏览器填写地址、测试连接。更换地址会清除上一地址探测出的模型。点「保存并使用模型」回到对话，保存不发模型请求。 |
| 读取工作区文件 | 首条消息实际调用 `file_read` 并读到样本内容，无需改权限、无需批准。 |
| 写入工作区文件 | 显示目标文件及写入预览。在用户批准前文件不存在；批准后内容与预览一致。旧测试也验证拒绝不写入。 |
| 联网搜索 | 从新对话进入「联网搜索设置」，用页面接入测试搜索服务，首个连接一步设为默认；保存沿用已选的搜索方式且不探测。回到对话后实际调用 `web_search`，搜索服务收到一次查询，回答的来源链接可点开。 |

浏览器为本机 Edge，桌面 1440 px、窄屏 390 px。使用全新 Core、独立 PostgreSQL、回环模型和模拟 SearXNG 服务；没有预置模型、打开命令或访问生产实例。

## 并行回归

- 隔离 PostgreSQL 下，CLI 初始化、首用权限、禁止越权、写入确认、设置修订冲突、搜索路由和公网权限上限相关 Go 用例通过。
- 前端格式、类型、lint 和生产构建通过。搜索设置及工具核心的浏览器回归通过。
- `provider` 组只有「切出设置页后仍保留未保存的 Key」未通过；基线同样未通过。非敏感草稿、导入模型、思考设置和删除流程通过。
- `settings-navigation` 组仍按旧侧栏结构期望 1 个入口，实际匹配 3 个；基线同样失败于同一断言，未将该组记为通过。

## 复跑

在已安装前端依赖、Go、Python、Edge 且有测试用 PostgreSQL 运行时的 Windows 上执行：

```powershell
go build -o output/freeagent-first-use.exe ./cmd/freeagent
python scripts/test-frontend.py --engine output/freeagent-first-use.exe --runtime output/postgresql-runtime/windows-amd64/postgresql --channel msedge --only first-use --output output/playwright/first-use
```

`first-use` 组不种入 Echo，单独执行。也可单独跑 `--only search`、`--only tool-core`。

## 适用范围

上述默认值仅作用于新 Core 的本地空间，不迁移现有实例，也不扩大渠道、命令或目录外授权。搜索仍需支持原生联网的模型或用户配置的搜索服务；本次未验收第三方服务、Linux 发行包、生产公网或真实 Telegram。
