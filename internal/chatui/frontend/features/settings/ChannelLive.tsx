import { useEffect, useState } from "react";
import {
  Check,
  Copy,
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
  const state = !enabled
    ? "已关闭"
    : offline
      ? "读取失败"
      : ok
        ? "已连接"
        : listening
          ? "回调监听中"
          : warning || status?.worker === "backoff"
            ? "连接异常"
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
  return (
    <div className="ch-live">
      <div className="ch-heading">
        <Radio size={18} />
        <h2>{platform}</h2>
        <span>{id}</span>
        <strong role="status" data-connected={ok}>
          {state}
        </strong>
      </div>
      <div className="ch-line">
        <span>
          服务进程 <b>{process}</b>
        </span>
        <span>
          聊天{" "}
          <b>
            {bindings.length
              ? "已配对 · " + bindings.length
              : !enabled
                ? "未启用"
                : source === "telegram"
                  ? "等待申请"
                  : "待配对"}
          </b>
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
        <p
          className="inline-warning"
          hidden={!offline && !warning && status?.worker !== "backoff"}
        >
          {offline
            ? "状态暂不可用，正在重新读取。"
            : warning || "渠道进程启动失败，正在重试。"}
        </p>
      )}
      {bindings.map((v) => (
        <div className="ch-linked" key={v.space_id}>
          <span>{v.title}</span>
          <Button
            variant="ghost"
            disabled={!v.chat_id || busy}
            onClick={async () => {
              setBusy(true);
              try {
                await loadNavigation();
                openChat(v.chat_id);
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
        </div>
      ))}
      {enabled && source === "telegram" && !bindings.length && (
        <p className="form-hint">向机器人发送 /start，随后在下方批准申请。</p>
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
      {error && (
        <p role="alert" className="inline-warning">
          {error}
        </p>
      )}
    </div>
  );
}
