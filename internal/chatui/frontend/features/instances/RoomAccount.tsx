import { useEffect, useState } from "react";
import { Check, Copy, ExternalLink, LogIn, LogOut, X } from "lucide-react";
import { Button } from "@/components/ui/button";
import { api, remote } from "@/lib/api/client";

type Kind = "codex" | "claude";
type Challenge = {
  callback_port?: number;
  state: "absent" | "waiting" | "saved";
  id?: string;
  url?: string;
  user_code?: string;
};
const request = (kind: Kind, action: string, id?: string) =>
  api<Challenge>(remote ? "group-room/admin/assistants/account" : "group-room/assistants/account", { kind, action, id });

export function RoomAccount({
  kind,
  account,
  joined,
  locked,
  onMode,
  onReady,
  onBusy,
}: {
  kind: Kind;
  account: boolean;
  joined: boolean;
  locked: boolean;
  onMode: (account: boolean) => void;
  onReady: () => void;
  onBusy: (pending: boolean) => void;
}) {
  const [saved, setSaved] = useState(false);
  const [busy, setBusy] = useState(false);
  const [session, setSession] = useState<Challenge>();
  const [problem, setProblem] = useState("");
  const [confirm, setConfirm] = useState(false);
  const [copied, setCopied] = useState(false);
  const codex = kind === "codex";
  const label = codex ? "ChatGPT 设备码" : "Claude 订阅";
  const other = codex ? "已有 CLI 登录" : "API Key";
  useEffect(() => {
    let live = true;
    if (account)
      void request(kind, "status")
        .then((r) => {
          if (live) setSaved(r.state === "saved");
        })
        .catch((e) => {
          if (live) setProblem(e.message);
        });
    return () => {
      live = false;
    };
  }, [account, kind]);
  useEffect(() => {
    if (!session?.id) return;
    let live = true;
    let timer: ReturnType<typeof setTimeout>;
    const poll = async () => {
      try {
        const state = await request(kind, "poll", session.id);
        if (!live) return;
        if (state.state === "saved") {
          setSession(undefined);
          setSaved(true);
          onBusy(false);
          onReady();
        } else timer = setTimeout(poll, 2000);
      } catch (e) {
        if (live) {
          setProblem((e as Error).message);
          setSession(undefined);
          onBusy(false);
        }
      }
    };
    timer = setTimeout(poll, 1500);
    return () => {
      live = false;
      clearTimeout(timer);
      void request(kind, "cancel", session.id).catch(() => {});
    };
  }, [session, kind]);
  const manage = async (action: "start" | "disconnect") => {
    setProblem("");
    setBusy(true);
    setCopied(false);
    onBusy(true);
    setConfirm(false);
    try {
      const r = await request(kind, action);
      if (r.state === "waiting") {
        if (
          !r.id ||
          !r.url ||
          new URL(r.url).origin !==
            (codex ? "https://auth.openai.com" : "https://claude.ai")
        )
          throw Error("官方授权地址无效。");
        setSession(r);
      } else {
        setSaved(r.state === "saved");
        onBusy(false);
        if (r.state === "saved") onReady();
        else onMode(true);
      }
    } catch (e) {
      setProblem((e as Error).message);
      onBusy(false);
    } finally {
      setBusy(false);
    }
  };
  return (
    <div className="agy-auth">
      <div className="agy-line">
        {joined ? (
          <span>{account ? label : other}</span>
        ) : (
          <div
            role="group"
            className="agy-method"
            aria-label={kind + " 登录方式"}
          >
            {[true, false].map((v) => (
              <button
                key={String(v)}
                type="button"
                disabled={busy || locked || !!session}
                aria-pressed={account === v}
                onClick={() => {
                  setProblem("");
                  setConfirm(false);
                  onMode(v);
                }}
              >
                {v ? label : other}
              </button>
            ))}
          </div>
        )}
        {!joined &&
          account &&
          !session &&
          (!saved ? (
            <Button
              type="button"
              variant="outline"
              disabled={busy || locked}
              onClick={() => void manage("start")}
            >
              <LogIn />
              {busy
                ? "正在启动…"
                : codex
                  ? "登录 ChatGPT"
                  : "启动 Claude Code 登录"}
            </Button>
          ) : (
            <Button
              type="button"
              disabled={busy || locked}
              variant="ghost"
              onClick={() => setConfirm(true)}
            >
              <LogOut />
              断开登录
            </Button>
          ))}
      </div>
      {confirm && (
        <div className="agy-line">
          清除此 Core 的本地登录？
          <Button
            type="button"
            variant="ghost"
            onClick={() => setConfirm(false)}
          >
            返回
          </Button>
          <Button type="button" onClick={() => void manage("disconnect")}>
            确认断开
          </Button>
        </div>
      )}
      {session && (
        <div className="assistant-auth-flow">
          {session.callback_port && (
            <div className="agy-line">
              <small>SSH 回调端口：{session.callback_port}</small>
              <Button
                type="button"
                variant="ghost"
                onClick={() =>
                  void navigator.clipboard
                    .writeText(
                      `-L 127.0.0.1:${session.callback_port}:127.0.0.1:${session.callback_port}`,
                    )
                    .then(() => setCopied(true))
                    .catch(() =>
                      setProblem("无法访问剪贴板，请按端口手动设置转发。"),
                    )
                }
              >
                {copied ? <Check /> : <Copy />}
                {copied ? "已复制" : "复制 SSH 参数"}
              </Button>
            </div>
          )}
          {session.user_code && (
            <div className="agy-line">
              <code>{session.user_code}</code>
              <Button
                type="button"
                variant="ghost"
                onClick={() =>
                  void navigator.clipboard
                    .writeText(session.user_code!)
                    .then(() => setCopied(true))
                    .catch(() =>
                      setProblem("无法访问剪贴板，请手动复制设备码。"),
                    )
                }
              >
                {copied ? <Check /> : <Copy />}
                {copied ? "已复制" : "复制设备码"}
              </Button>
            </div>
          )}
          <div className="agy-line">
            <a href={session.url} rel="noreferrer noopener" target="_blank">
              {codex ? "打开 OpenAI 验证页" : "打开 Claude 官方授权页"}
              <ExternalLink size={14} />
            </a>
            <Button
              type="button"
              variant="ghost"
              onClick={() => {
                setSession(undefined);
                onBusy(false);
              }}
            >
              <X />
              取消登录
            </Button>
          </div>
          <small role="status">等待官方 CLI 确认授权</small>
        </div>
      )}
      {problem && <small role="alert">{problem}</small>}
    </div>
  );
}
