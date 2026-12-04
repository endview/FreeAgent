# 多 Core v4：实施与隔离验收

2026-12-05。开发分支 `codex/multicore-local-mailbox`，实现基线 `195fed5`。这是本机工作树验收，不是部署或发行记录。范围见[实施计划](MULTI_CORE_DEFAULT_FLOW_V4_PLAN_2026-12-05.md)，操作见[手册](MULTI_CORE_GUIDE.zh-CN.md)。

## 交付与降级

- **本机创建：** 默认 Core 从空主机管理状态进入向导；一个确认驱动八个后台步骤。保存的是请求号、阶段和产物 ID。丢回包重试返回已完成步骤；不能认领的现有目录或初始化状态不明时暂停，保留现场。Provider 配置由目标 Owner 写入，凭据层为 `saved` 生成独立副本，`env` 只复制变量名，`none` 不复制秘密。用户可关闭复用和接单。
- **热激活与多选：** 本机邮箱可以由向导准备。A 首次配对后不退出，未配对的实例不启动邮箱循环。委派仍使用单项原有预览摘要、请求号和持久外发记录；一次确认多个条目，已完成项不重寄。默认只选同机、同邮箱且经预检的接单方。原单目标流程保留。
- **停用：** 关闭目标接单，未决本地工作未核实时停止办理；待可核实后撤销目标成员凭据，确认 Owner 停止。保留目录和委派历史，不修改共享开关或资源授权。停用不是移出。
- **P0 结果：** Windows 与 Debian 测试中，目标有独立 PG；停止 Owner 后，原 postmaster 已退出且原端口不再接受连接。未满足在同一仍运行的 PG 上完成停后复核的条件。因此不开放原地移出、恢复、永久清除，不执行目录搬迁或删除。P0 的移出栅栏与清除中断分项未运行。

## 验收覆盖

| 组 | 实际验证 | 未覆盖 |
| --- | --- | --- |
| G1 创建、委派 | Windows Edge 从只有 A 开始创建 B/C，并一次确认分别带出材料，收到两份真实文件引文；双平台 API 用例验证关闭 C 接单时 B 成功，C 恢复后原号重预览，B 不重复；模型桩计数确认 A 收件不调用模型 | 不把操作次数目标当实测；未跑完整系统路径和自定义目录矩阵 |
| G2 热激活 | Windows、Debian 上 A 的 Owner 代次不变，重复激活后照常收发；源码中未配对不启动 worker，启动按 Owner 串行 | 未做单 Core 运行时连接/查询计数和性能基线 |
| G3 恢复 | `TestWizardKeepsIdentityAndRetriesOnlyUnfinishedStep` 验证失败、刷新、原号和阶段重试；托管 PG 实测回放已完成的创建、复制、建空间、加入、激活步骤 | 未对每个步骤实际杀进程或断电；初始化不明保留人工核对 |
| G4 Linux 凭据准入 | `TestProviderCopyLinuxAdmission` 在隔离 Debian 检查 `0644`、链接、非普通目标、其他账号有写权限的父目录及合格新目标 | 未注入错误属主和并发替换 |
| G5 独立 Key | `TestProviderCopyIsIndependentAndReplayable` 验证独立 ID、相同协议与地址、轮换隔离、原请求重放、env/none；双平台 Provider 桩验证目标凭据实际可用且哨兵不在 API 响应里 | 未查询真实供应商；未跑所有日志和审计输出的扫描 |
| G6 生命周期 | 两平台证实 P0 停机顺序不成立；停用后 B 目录仍在、成员被撤销、C 可用且共享名单不变 | 移出、恢复、清除不开放，其相关用例 NOT_RUN |
| G7 历史 | 停用后 A 的委派号及结果不变，B 不再可接收 | 永久删除标注、同名复建和迟到邮件不属于本期停用验收 |
| G8 公网 | `TestHostHTTPPublicScopeAndSameRequestApproval` 使用已登录公网夹具，验证向导、停用、配对和 attach 操作拒绝，原公网启停申请依然要在本机批准 | 不接生产公网、TG 或外部模型 |

Windows 另复跑原主机管理场景：建/启邮箱、单独创建和启停、配对、入口隔离、移动端导航和请求历史，共 9 项检查。会话与管理界面沿用原工作台组件，检查了桌面及 390px 窄屏。

## 复现

使用锁定 Go 版本与已准备的 PostgreSQL 15 运行时。验收脚本创建自己的私有根、数据库、合成 Provider 和回环 Owner，不使用现有凭据，也不依赖 Hytron。Linux 用非 root 账号，将测试输出和 `TMPDIR` 放到其私有目录，不使用其他账号可写的上级目录。

```powershell
go build -o output/freeagent-multicore-v4.exe ./cmd/freeagent
python scripts/test-multicore-v4.py --engine output/freeagent-multicore-v4.exe --runtime output/postgresql-runtime/windows-amd64/postgresql --output output/playwright/multicore-v4 --browser msedge
python scripts/test-instance-web.py --engine output/freeagent-multicore-v4.exe --runtime output/postgresql-runtime/windows-amd64/postgresql --output output/playwright/instance-web-v4-regression --channel msedge
python scripts/test-postgres.py --runtime output/postgresql-runtime/windows-amd64/postgresql -- go test ./internal/instancehost ./internal/chatui ./internal/harness ./internal/mailbox ./internal/postgres ./cmd/freeagent -count=1 -run 'TestHost|TestWizard|TestProviderCopy|TestMailbox|TestExternalConfigChange|TestManagedRuntime|TestInstance'
```

在 Debian 上以本机二进制和 Linux PG 目录运行同一 v4 脚本，省略 `--browser`；另运行 `go test ./internal/instancehost ./internal/harness -run 'TestWizardKeepsIdentity|TestProviderCopy' -count=1`。前端在 `internal/chatui` 通过类型检查、HTML/令牌 lint、Node 24 测试和生产资源预算检查。浏览器截图及 JSON 验收记录在忽略目录 `output/playwright/`，不随仓库分发。

未更改公网能力、CLI 对等向导、邮箱协议和跨机部署；未更新 Hytron、发送 TG 消息、提交或发布。
