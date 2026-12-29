import { useEffect, useMemo, useRef, useState } from "react";
import {
  Blocks,
  Globe,
  FileText,
  LoaderCircle,
  Clock3,
  AlertCircle,
  BookOpen,
  ChevronRight,
  Folder,
  ListTree,
  Plug,
  SlidersHorizontal,
  Activity as Pulse,
  Cpu,
  ArrowDownLeft,
  ArrowUpRight,
  ArrowRight,
  Radio,
  ShieldCheck,
  Wrench,
  X,
} from "lucide-react";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import type { ContextState, Turn } from "@/lib/api/types";
import { api } from "@/lib/api/client";
import { useRuntime } from "@/lib/store/runtime";
import {
  activityLabels,
  activityState,
  activityTitle,
  turnMetrics,
  recentActivity,
  trackActivityUpdates,
} from "@/lib/presentation/activity.mjs";

const toolNames = {
  file: "工作区文件",
  network: "网络工具",
  command_run: "命令执行",
  memory: "记忆工具",
};

export const permissionLabels = {
  none: "仅聊天",
  ask: "修改前确认",
  workspace: "工作区可写",
  full: "完全访问",
};
export function TurnOverview({
  chat,
  turn,
  permission,
  nextModel,
  historical,
  onLatest,
  visible,
  mobile,
  onClose,
  onMobileClose,
  onChain,
  onContext,
  onSettings,
  onGoToTurn,
}: {
  chat: string;
  turn?: Turn;
  permission: keyof typeof permissionLabels;
  nextModel: string;
  historical: boolean;
  onLatest: () => void;
  visible: boolean;
  mobile: boolean;
  onClose: () => void;
  onMobileClose: () => void;
  onChain: (key?: string) => void;
  onContext: () => void;
  onSettings: (section: string) => void;
  onGoToTurn: () => void;
}) {
  const runtime = useRuntime();
  const [context, setContext] = useState<ContextState | null>(null),
    [contextError, setContextError] = useState("");
  useEffect(() => {
    setContext(null);
    setContextError("");
  }, [chat]);
  useEffect(() => {
    if (!chat) return;
    const controller = new AbortController();
    api<ContextState>(
      `attach/context?conversation_id=${encodeURIComponent(chat)}`,
      undefined,
      undefined,
      controller.signal,
    )
      .then((value) => {
        if (!controller.signal.aborted) {
          setContext(value);
          setContextError("");
        }
      })
      .catch((e) => {
        if (!controller.signal.aborted) setContextError(e.message);
      });
    return () => controller.abort();
  }, [chat, runtime.contextRevision]);
  const tracked = useRef<{
    run: string;
    updates: ReturnType<typeof trackActivityUpdates>;
  }>({ run: "", updates: trackActivityUpdates([]) });
  const metrics = useMemo(() => (turn ? turnMetrics(turn) : null), [turn]);
  const activities = metrics?.items ?? [];
  const recent = useMemo(() => {
    const updates = trackActivityUpdates(
      activities,
      tracked.current.run === turn?.key ? tracked.current.updates : undefined,
    );
    tracked.current = { run: turn?.key || "", updates };
    return recentActivity(activities, turn?.state || "", updates);
  }, [turn?.key, activities, turn?.state]);
  const pending = metrics?.waiting ?? 0;
  const selection = turn?.capabilities;
  const groups = [
    {
      id: "tools",
      name: "内置工具",
      Icon: Wrench,
      count: turn?.enabled_tools?.length,
    },
    {
      id: "skills",
      name: "Skill",
      Icon: BookOpen,
      count: selection?.skills?.length,
    },
    {
      id: "mcp",
      name: "MCP",
      Icon: Plug,
      count: selection?.mcp_servers?.length,
    },
    {
      id: "extensions",
      name: "扩展",
      Icon: Blocks,
      count: selection?.extensions?.length,
    },
  ];
  const modelAttempt = turn?.activity
    .filter((item) => item.kind === "model")
    .at(-1);
  const actualModels = [
    ...new Set(
      [
        ...(turn?.activity
          .filter((item) => item.kind === "model")
          .map((item) => item.model_name || item.name) || []),
        ...(turn?.messages
          .filter((item) => item.role === "assistant")
          .map((item) => item.model_name || item.model_id) || []),
      ].filter(Boolean),
    ),
  ];
  const reasoning = modelAttempt?.requested_reasoning || turn?.reasoning;
  const reasoningLabel =
    reasoning?.effort ||
    {
      enabled: "开启",
      disabled: "关闭",
      on: "开启",
      off: "关闭",
      auto: "自动",
      inherit: "Provider 默认",
    }[reasoning?.mode || ""] ||
    "Provider 默认";
  const occupancy = context?.last_request?.occupancy_percent;
  const content = (
    <>
      <div className="overview-heading">
        <Pulse size={17} aria-hidden="true" />
        <strong>
          {turn ? (historical ? "历史轮次" : "本轮运行") : "运行环境"}
        </strong>
        {historical && (
          <button className="back-live" onClick={onLatest}>
            回到最新
          </button>
        )}
        <button
          aria-label="收起本轮概览"
          onClick={mobile ? onMobileClose : onClose}
        >
          <X size={16} />
        </button>
      </div>
      {turn && metrics ? (
        <>
          {historical && (
            <p className="run-caption">
              {turn.messages
                .find((m) => m.role === "user")
                ?.raw.slice(0, 100) || turn.key}
            </p>
          )}
          <section className="overview-section run-summary">
            {metrics.partial && <p>仅已加载记录</p>}
            <dl className="run-stats">
              <div>
                <dt>耗时 / 秒</dt>
                <dd>{(turn.elapsed_ms / 1000).toFixed(1)}</dd>
              </div>
              <div>
                <dt>模型调用</dt>
                <dd>{metrics.models}</dd>
              </div>
              <div>
                <dt>工具调用</dt>
                <dd>{metrics.tools}</dd>
              </div>
            </dl>
          </section>
          <section className="overview-section">
            <div className="overview-label">
              <strong>执行轨迹</strong>
              <span>
                {pending
                  ? `待处理 ${pending}${turn.attention_count === undefined && turn.activity_has_earlier ? "+" : ""}`
                  : `共 ${turn.steps} 步`}
              </span>
            </div>
            <ol className="recent-activities" aria-label="最近执行动态">
              {recent.map((item) => {
                const status = activityState(item, turn.state);
                const Icon =
                  status === "running"
                    ? LoaderCircle
                    : status === "waiting"
                      ? Clock3
                      : ["failed", "unknown"].includes(status)
                        ? AlertCircle
                        : item.kind === "model"
                          ? Cpu
                          : item.name?.startsWith("file_")
                            ? FileText
                            : item.name?.startsWith("web_")
                              ? Globe
                              : Wrench;
                return (
                  <li
                    key={item.key}
                    className={`activity-${status}`}
                    data-activity={item.key}
                  >
                    <button
                      onClick={() => onChain(item.key)}
                      title={[
                        activityTitle(item),
                        item.target || item.model_name,
                        activityLabels[status],
                      ]
                        .filter(Boolean)
                        .join(" · ")}
                    >
                      <span className="trace-symbol">
                        <Icon
                          size={15}
                          className={status === "running" ? "spin" : ""}
                        />
                      </span>
                      <span className="activity-title">
                        {activityTitle(item)}
                        {(item.target || item.model_name) && (
                          <span className="activity-target">
                            {item.target || item.model_name}
                          </span>
                        )}
                      </span>
                      {item.duration_ms !== undefined && (
                        <time>
                          {item.duration_ms < 1000
                            ? `${item.duration_ms} ms`
                            : `${(item.duration_ms / 1000).toFixed(1)} s`}
                        </time>
                      )}
                      <span
                        className={
                          status === "done" && item.duration_ms !== undefined
                            ? "sr-only"
                            : "activity-status"
                        }
                      >
                        {activityLabels[status]}
                      </span>
                    </button>
                  </li>
                );
              })}
            </ol>
            {!recent.length && <p>本轮尚无工具或模型执行记录。</p>}
            <button className="expand-chain" onClick={() => onChain()}>
              <ListTree size={15} />
              <span>展开完整链条</span>
              <ChevronRight size={13} />
            </button>
            {turn.state === "awaiting_approval" && (
              <button className="overview-action" onClick={onGoToTurn}>
                前往确认卡片
                <ChevronRight size={13} />
              </button>
            )}
          </section>
          {metrics.models > 0 && (
            <section className="overview-section">
              <div className="overview-label">
                <strong>Token 用量</strong>
                <span className="token-total">
                  {metrics.total?.toLocaleString() ??
                    (metrics.partial ? "历史不完整" : "总量未回显")}
                </span>
              </div>
              <div className="usage-pair">
                <span>
                  <ArrowDownLeft size={15} />
                  输入 <b>{metrics.input?.toLocaleString() ?? "—"}</b>
                </span>
                <span>
                  <ArrowUpRight size={15} />
                  输出 <b>{metrics.output?.toLocaleString() ?? "—"}</b>
                </span>
              </div>
              {metrics.input !== undefined &&
                metrics.output !== undefined &&
                metrics.input + metrics.output > 0 && (
                  <div className="usage-ratio" aria-hidden="true">
                    <span
                      style={{
                        width: `${(100 * metrics.input) / (metrics.input + metrics.output)}%`,
                      }}
                    />
                  </div>
                )}
              {metrics.reasoning !== undefined && (
                <p>推理 {metrics.reasoning.toLocaleString()}</p>
              )}
              {metrics.cache !== undefined && (
                <p>读取缓存 {metrics.cache.toLocaleString()}</p>
              )}
            </section>
          )}
        </>
      ) : (
        <section className="overview-section">
          <div className="overview-label">
            <strong>当前连接</strong>
            <Radio size={15} />
          </div>
          <dl className="run-facts">
            <div>
              <dt>Core</dt>
              <dd>
                {runtime.environment?.public_entry ? "远程" : "本机"} ·{" "}
                {runtime.connected ? "已连接" : "正在连接"}
              </dd>
            </div>
            <div>
              <dt>下一轮权限</dt>
              <dd>{permissionLabels[permission]}</dd>
            </div>
          </dl>
          <button
            className="capability-summary-row setup-choice"
            onClick={() => onSettings("providers")}
          >
            <Cpu size={15} />
            <span>模型</span>
            <b>{nextModel || "未配置"}</b>
            <ArrowRight size={14} />
          </button>
          <button
            className="capability-summary-row"
            onClick={() => onSettings("files")}
          >
            <ShieldCheck size={15} />
            <span>文件范围</span>
            <ChevronRight size={14} />
          </button>
        </section>
      )}
      {!turn && runtime.environment?.enabled_tools && (
        <section className="overview-section">
          <div className="overview-label">
            <strong>内置工具</strong>
            <span>全局开关</span>
          </div>
          {Object.entries(toolNames).map(([id, name]) => (
            <button
              key={id}
              onClick={() => onSettings("tools")}
              className="capability-summary-row"
            >
              <span>{name}</span>
              <span
                className={
                  runtime.environment?.enabled_tools?.[id]
                    ? "enabled-indicator"
                    : ""
                }
              >
                {runtime.environment?.enabled_tools?.[id] ? "已开启" : "未开启"}
              </span>
              <ChevronRight size={13} />
            </button>
          ))}
        </section>
      )}
      {chat && (
        <section className="overview-section">
          <div className="overview-label">
            当前对话上下文
            <button onClick={onContext} disabled={!chat}>
              查看
              <ChevronRight size={13} />
            </button>
          </div>
          {context ? (
            <>
              <div className="overview-usage">
                <strong>
                  {occupancy === undefined ? "—" : Math.round(occupancy)}
                  <small>%</small>
                </strong>
                <span>
                  {context.last_request
                    ? (context.window.tokens
                        ? context.last_request.estimated_input_tokens
                        : context.last_request.bytes
                      ).toLocaleString()
                    : "待请求"}{" "}
                  /{" "}
                  {(
                    context.window.tokens || context.window.byte_limit
                  ).toLocaleString()}{" "}
                  {context.window.tokens ? "tokens" : "字节保护"}
                </span>
              </div>
              {occupancy !== undefined && (
                <progress
                  aria-label="上下文占用"
                  max={100}
                  value={Math.min(100, occupancy || 0)}
                />
              )}
              <p>
                {context.automatic
                  ? `自动压缩 ${context.window.automatic_percent}% 触发`
                  : "自动压缩未开启"}
                {context.automatic_paused ? " · 已暂停" : ""}
                {context.compaction_state === "running" ? " · 压缩中" : ""}
              </p>
            </>
          ) : (
            <p>
              {contextError
                ? "上下文状态暂不可用，点击查看重试。"
                : chat
                  ? "正在读取上下文…"
                  : "新对话尚无历史。"}
            </p>
          )}
        </section>
      )}
      {turn && (
        <section className="overview-section">
          <div className="overview-label">
            本轮配置
            <SlidersHorizontal size={14} />
          </div>
          <dl className="run-facts">
            <div>
              <dt>模型</dt>
              <dd data-turn-model>
                {actualModels.join(" → ") ||
                  turn.model_name ||
                  turn.model_id ||
                  "未记录"}
              </dd>
            </div>
            <div>
              <dt>思考</dt>
              <dd>{reasoningLabel}</dd>
            </div>
            <div>
              <dt>权限</dt>
              <dd>
                {turn.permission
                  ? permissionLabels[turn.permission.mode]
                  : "未记录"}
              </dd>
            </div>
          </dl>
        </section>
      )}
      <section className="overview-section capability-scope">
        <div className="overview-label">
          <strong>{turn ? "本轮可用能力" : "扩展能力"}</strong>
          {!turn && <span>全局已启用</span>}
        </div>
        {groups
          .filter((g) => turn || g.id !== "tools")
          .map(({ id, name, Icon, count }) => (
            <button
              key={id}
              className="capability-summary-row"
              onClick={() => onSettings(id)}
              title={`管理${name}，本轮记录保持不变`}
            >
              <Icon size={15} />
              <span>{name}</span>
              <span className="capability-count">
                {turn
                  ? selection || id === "tools"
                    ? `${count || 0} 项`
                    : "未记录"
                  : runtime.environment?.capabilities
                    ? `${runtime.environment.capabilities[id === "skills" ? "skills" : id === "mcp" ? "mcp_servers" : "extensions"].filter((entry) => entry.enabled).length} 项`
                    : "未读取"}
              </span>
              <ChevronRight size={12} />
            </button>
          ))}
      </section>
      <div className="overview-workspace">
        <Folder size={15} />
        <span title={runtime.environment?.workspace}>
          {runtime.environment?.workspace?.split(/[\\/]/).pop() || "工作区"}
        </span>
      </div>
    </>
  );
  return (
    <>
      <aside
        className={`turn-overview ${visible ? "" : "overview-hidden"}`}
        aria-label="本轮概览"
      >
        {content}
      </aside>
      <Dialog
        open={mobile}
        onOpenChange={(open) => {
          if (!open) onMobileClose();
        }}
      >
        <DialogContent className="overview-dialog">
          <DialogHeader className="sr-only">
            <DialogTitle>本轮概览</DialogTitle>
            <DialogDescription>
              当前选择的轮次、执行动态与上下文。
            </DialogDescription>
          </DialogHeader>
          {content}
        </DialogContent>
      </Dialog>
    </>
  );
}
