import { useEffect, useState } from "react";
import {
  Check,
  Copy,
  ChevronDown,
  MessagesSquare,
  KeyRound,
  Radio,
  RefreshCw,
} from "lucide-react";
import { Button } from "@/components/ui/button";
import { api } from "@/lib/api/client";
import { loadNavigation } from "@/lib/store/runtime";
import "./channel-live.css";

export type Binding = {
  space_id: string;
  chat_id: string;
  title: string;
  kind: string;
};
export type ChannelHealth = {
  id: string;
  running: boolean;
  online?: boolean;
  worker?: string;
  diagnostic?: {
    platform?: string;
    problem?: string;
    last_inbound?: string;
    last_delivery?: string;
    delivery_state?: string;
  };
  pair_until?: string;
};
export type LiveChannels = {
  connections: ChannelHealth[];
  bindings: Record<string, Binding[]>;
};
const issues: Record<string, string> = {
  auth_failed: "账号验证失败，请核对账号和渠道凭据。",
  lark_bot_missing:
    "此应用未启用机器人能力（11205）。请在开放平台添加「机器人」。",
  poll_failed: "平台同步失败，正在重试。",
  gateway_failed: "网关连接中断，正在重连。",
  input_failed: "消息未被接收，正在重试。",
  cursor_failed: "无法读写同步记录，请检查服务目录。",
  token_expired: "微信登录已过期，请重新扫码。",
  account_busy: "此账号正在由其他进程接收消息。",
};
const delivery: Record<string, string> = {
  sent: "发送成功",
  failed: "发送失败",
  unknown: "结果未知",
  cancelled: "已取消",
};
export type ChannelStateKind =
  | "online"
  | "attention"
  | "connecting"
  | "disabled";
export function channelStateKind(
  enabled: boolean,
  status?: ChannelHealth,
  offline = false,
): ChannelStateKind {
  if (!enabled) return "disabled";
  if (offline || status?.diagnostic?.problem || status?.worker === "backoff")
    return "attention";
  if (status?.online) return "online";
  return "connecting";
}
function stamp(s?: string) {
  return s
    ? new Date(s).toLocaleString("zh-CN", {
        month: "2-digit",
        day: "2-digit",
        hour: "2-digit",
        minute: "2-digit",
        hour12: false,
      })
    : "暂无";
}
type Pair = { code: string; expires_at: string };
export function ChannelLive({
  id,
  platform,
  source,
  enabled,
  status,
  bindings,
  refresh,
  openChat,
  offline,
  bindingsReady,
  expanded,
  onToggle,
}: {
  id: string;
  platform: string;
  source: string;
  enabled: boolean;
  status?: ChannelHealth;
  bindings: Binding[];
  refresh: () => Promise<void>;
  openChat: (id: string) => void;
  offline: boolean;
  bindingsReady: boolean;
  expanded: boolean;
  onToggle: () => void;
}) {
  const [pair, setPair] = useState<Pair>();
  const [remaining, setRemaining] = useState(0);
  const [copied, setCopied] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const diagnostic = status?.diagnostic;
  const ok = !!status?.online && !offline && enabled;
  const listening =
    enabled &&
    !offline &&
    status?.running &&
    diagnostic?.platform === "listening";
  const warning = diagnostic?.problem && issues[diagnostic.problem];
  const process = !enabled
    ? "已停用"
    : offline
      ? "未知"
      : status?.running
        ? "运行中"
        : status?.worker === "backoff"
          ? "重试中"
          : status?.worker === "running"
            ? "正在接入"
            : "启动中";
  const kind = channelStateKind(enabled, status, offline);
  const state = !enabled
    ? "已停用"
    : offline
      ? "状态未知"
      : kind === "attention"
        ? "连接异常"
        : ok
          ? "已连接"
          : listening
            ? "回调监听中"
            : "连接中";
  const command = pair ? "/pair " + pair.code : "";
  useEffect(() => {
    if (!pair) return;
    const tick = () => {
      const left = Math.max(
        0,
        Math.ceil((Date.parse(pair.expires_at) - Date.now()) / 1000),
      );
      setRemaining(left);
      if (!left) setPair(undefined);
    };
    tick();
    const timer = setInterval(tick, 1000);
    return () => clearInterval(timer);
  }, [pair]);
  useEffect(() => {
    if (!pair || offline) return;
    if (
      !enabled ||
      !status?.pair_until ||
      Date.parse(status.pair_until) !== Date.parse(pair.expires_at)
    )
      setPair(undefined);
  }, [status?.pair_until, enabled, offline]);
  async function generate() {
    setBusy(true);
    setError("");
    setCopied(false);
    try {
      const next = await api<Pair>(
        "channels/" + source + "?connection=" + encodeURIComponent(id),
        {},
      );
      setPair(next);
      await refresh();
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  }
  const onlyChat = bindings.length === 1 ? bindings[0] : undefined;
  const last = diagnostic?.last_delivery;
  const failed =
    diagnostic?.delivery_state === "failed" ||
    diagnostic?.delivery_state === "unknown";
  const recent =
    last && new Date(last).toDateString() === new Date().toDateString()
      ? "今天 " +
        new Date(last).toLocaleTimeString("zh-CN", {
          hour: "2-digit",
          minute: "2-digit",
          hour12: false,
        })
      : stamp(last);
  function chatButton(binding: Binding) {
    return (
      <Button
        type="button"
        variant="ghost"
        disabled={!binding.chat_id || busy}
        onClick={async () => {
          setBusy(true);
          setError("");
          try {
            await loadNavigation();
            openChat(binding.chat_id);
          } catch (e) {
            setError((e as Error).message);
          } finally {
            setBusy(false);
          }
        }}
      >
        <MessagesSquare size={15} />
        打开会话
      </Button>
    );
  }
  return (
    <>
      <button
        type="button"
        className="ch-summary"
        aria-expanded={expanded}
        onClick={onToggle}
      >
        <Radio size={18} aria-hidden="true" />
        <strong>{platform}</strong>
        <span className="ch-id" title={id}>
          {id}
        </span>
        <span className={`ch-state ch-state-${kind}`}>{state}</span>
      </button>
      <div className="ch-glance">
        <span className="ch-chat">
          {!bindingsReady ? (
            offline ? (
              "配对状态未知"
            ) : (
              "读取配对中…"
            )
          ) : bindings.length ? (
            <>
              已配对{" "}
              <b title={onlyChat?.title}>
                {onlyChat
                  ? onlyChat.title || "1 个聊天"
                  : bindings.length + " 个聊天"}
              </b>
            </>
          ) : !enabled ? (
            "未启用"
          ) : source === "telegram" ? (
            "等待申请"
          ) : (
            "待配对"
          )}
        </span>
        {enabled && (
          <span className="ch-recent">
            最近回复{" "}
            <b className={failed ? "ch-state-attention" : undefined}>
              {failed && delivery[diagnostic.delivery_state!] + " · "}
              {recent}
            </b>
          </span>
        )}
        <div className="ch-quick">
          {onlyChat && bindingsReady && chatButton(onlyChat)}
          <Button
            type="button"
            variant="ghost"
            aria-expanded={expanded}
            onClick={onToggle}
          >
            {expanded ? "收起" : bindings.length > 1 ? "查看会话" : "更多"}
            <ChevronDown size={15} />
          </Button>
        </div>
      </div>
      {kind === "attention" && !offline && !expanded && (
        <p className="ch-summary-warning">{warning || "请检查连接诊断"}</p>
      )}
      {error && (
        <p role="alert" className="inline-warning">
          {error}
        </p>
      )}
      {expanded && (
        <div className="ch-live">
          <div className="ch-line">
            <span>
              服务进程 <b>{process}</b>
            </span>
          </div>
          {enabled && (
            <div className="ch-line">
              <span>
                最近收件 <b>{stamp(diagnostic?.last_inbound)}</b>
              </span>
              <span>
                最近回复{" "}
                <b>
                  {delivery[diagnostic?.delivery_state ?? ""]}{" "}
                  {stamp(diagnostic?.last_delivery)}
                </b>
              </span>
            </div>
          )}
          {enabled && (
            <p className="inline-warning" hidden={kind !== "attention"}>
              {offline
                ? "状态暂不可用，正在重新读取。"
                : warning ||
                  (status?.worker === "backoff"
                    ? "渠道进程启动失败，正在重试。"
                    : "请检查连接诊断。")}
            </p>
          )}
          {!onlyChat &&
            bindings.map((v) => (
              <div className="ch-linked" key={v.space_id}>
                <span>{v.title}</span>
                {chatButton(v)}
              </div>
            ))}
          {enabled && source === "telegram" && !bindings.length && (
            <p className="form-hint">
              向机器人发送 /start，随后在 Telegram 管理中批准申请。
            </p>
          )}
          {enabled && source !== "telegram" && (
            <>
              {pair && remaining > 0 && (
                <div className="ch-command">
                  <code>{command}</code>
                  <time>
                    {Math.floor(remaining / 60)}:
                    {String(remaining % 60).padStart(2, "0")}
                  </time>
                  <Button
                    variant="ghost"
                    title="复制配对命令"
                    aria-label="复制配对命令"
                    onClick={async () => {
                      try {
                        await navigator.clipboard.writeText(command);
                        setCopied(true);
                      } catch {
                        setError("无法访问剪贴板，请选择上方命令复制。");
                      }
                    }}
                  >
                    {copied ? <Check size={16} /> : <Copy size={16} />}
                  </Button>
                </div>
              )}
              <div className="ch-pair">
                <Button
                  variant={pair || bindings.length ? "outline" : "default"}
                  disabled={busy || (!ok && !listening)}
                  onClick={() => void generate()}
                >
                  {pair ? <RefreshCw size={15} /> : <KeyRound size={15} />}
                  {pair
                    ? "重新生成"
                    : bindings.length
                      ? "配对其他聊天"
                      : "生成配对码"}
                </Button>
                {pair && (
                  <span>
                    {source === "weixin"
                      ? "在微信私聊中发送"
                      : "在目标聊天中发送，群聊需点名机器人"}
                  </span>
                )}
              </div>
            </>
          )}
        </div>
      )}
    </>
  );
}
