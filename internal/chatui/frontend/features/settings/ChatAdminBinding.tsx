import { useState, useEffect } from "react";
import { Copy, Link2, Pause, RefreshCw, Unlink2 } from "lucide-react";
import { api } from "@/lib/api/client";
import { Button } from "@/components/ui/button";
import { Result } from "./shared";

type Binding = {
  core: string;
  application: string;
  site?: string;
  state: "unbound" | "active" | "paused";
  user?: string;
  revision: number;
  code?: string;
  expires?: string;
};
const route = "channels/admin-binding";

export function ChatAdminBinding({ connection }: { connection: string }) {
  const [open, setOpen] = useState(false);
  return (
    <details
      className="settings-fold"
      onToggle={(event) => setOpen(event.currentTarget.open)}
    >
      <summary>
        <Link2 size={16} />
        <span>绑定聊天账号</span>
      </summary>
      {open && <BindingEditor key={connection} connection={connection} />}
    </details>
  );
}
function BindingEditor({ connection }: { connection: string }) {
  const [state, setState] = useState<Binding>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [copied, setCopied] = useState(false);
  const [refresh, requestRefresh] = useState(0);
  const code = state?.code,
    deadline = code ? state?.expires : undefined;
  useEffect(() => {
    let closed = false;
    let timer: number | undefined;
    async function read() {
      try {
        const current = await api<Binding>(
          route + "?connection=" + encodeURIComponent(connection),
        );
        if (closed) return;
        if (code && current.expires !== deadline) setCopied(false);
        if (
          code &&
          current.state === "unbound" &&
          current.expires === deadline &&
          deadline &&
          Date.parse(deadline) > Date.now()
        ) {
          timer = window.setTimeout(read, 4000);
          return;
        }
        setState(current);
        setError("");
      } catch (e) {
        if (!closed) {
          setState(undefined);
          setError((e as Error).message);
        }
      }
    }
    if (busy) return;
    if (code && deadline) timer = window.setTimeout(read, 3000);
    else void read();
    return () => {
      closed = true;
      window.clearTimeout(timer);
    };
  }, [connection, refresh, code, deadline, busy]);
  useEffect(() => {
    if (!deadline) return;
    const timer = window.setTimeout(
      () => {
        setState(undefined);
        requestRefresh((n) => n + 1);
      },
      Math.max(0, Date.parse(deadline) - Date.now()),
    );
    return () => window.clearTimeout(timer);
  }, [deadline]);
  async function submit(action: "issue" | "pause" | "revoke") {
    if (!state || busy) return;
    if (
      action === "issue" &&
      !window.confirm(
        `生成管理员绑定码？\nCore：${state.core}\n机器人：${state.application}${state.site ? "\n站点：" + state.site : ""}\n私聊兑换后长期有效，请勿转发或发到群里。`,
      )
    )
      return;
    if (
      action === "revoke" &&
      !window.confirm(
        state.state === "unbound"
          ? "作废当前绑定码？"
          : "解除绑定并作废未决管理提案？聊天记录将保留。",
      )
    )
      return;
    setBusy(true);
    setError("");
    setCopied(false);
    try {
      setState(
        await api<Binding>(route, {
          connection,
          action,
          expected_revision: state.revision,
        }),
      );
    } catch (e) {
      setError((e as Error).message);
      setState(undefined);
    } finally {
      setBusy(false);
    }
  }
  const command = "/su " + (code ?? "");
  return (
    <>
      <div className="provider-actions admin-binding-row">
        <strong>
          {state?.state === "active"
            ? "管理员已绑定"
            : state?.state === "paused"
              ? "管理员已暂停"
              : state?.expires
                ? "待绑定"
                : state
                  ? "未绑定"
                  : "管理员绑定"}
        </strong>
        {state?.state === "unbound" && (
          <Button
            type="button"
            variant="outline"
            onClick={() => void submit("issue")}
            disabled={busy}
          >
            <Link2 />
            {state.expires ? "重新生成" : "生成绑定码"}
          </Button>
        )}
        {state?.state === "active" && (
          <Button
            type="button"
            variant="outline"
            onClick={() => void submit("pause")}
            disabled={busy}
          >
            <Pause />
            暂停
          </Button>
        )}
        {state && (state.expires || state.state !== "unbound") && (
          <Button
            type="button"
            variant="outline"
            onClick={() => void submit("revoke")}
            disabled={busy}
          >
            <Unlink2 />
            {state.state === "unbound" ? "作废绑定码" : "解绑"}
          </Button>
        )}
        <Button
          type="button"
          variant="ghost"
          title="刷新管理绑定"
          aria-label="刷新管理绑定"
          onClick={() => {
            setState(undefined);
            requestRefresh((n) => n + 1);
          }}
          disabled={busy}
        >
          <RefreshCw />
        </Button>
      </div>
      {state?.user && <p className="form-hint break-all">{state.user}</p>}
      {code && deadline && (
        <>
          <p className="form-hint">
            仅限本人私聊 · {new Date(deadline).toLocaleTimeString()} 到期
          </p>
          <div className="provider-actions admin-binding-row">
            <code className="break-all">{command}</code>
            <Button
              type="button"
              variant="outline"
              onClick={() =>
                !navigator.clipboard
                  ? setError("无法复制，请手动选择指令。")
                  : void navigator.clipboard.writeText(command).then(
                      () => setCopied(true),
                      () => setError("无法复制，请手动选择指令。"),
                    )
              }
            >
              <Copy />
              {copied ? "已复制" : "复制指令"}
            </Button>
          </div>
        </>
      )}
      <Result error={error} />
    </>
  );
}
