import { useState } from "react";
import { ShieldCheck, RefreshCw, Check } from "lucide-react";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogDescription,
  DialogFooter,
} from "@/components/ui/dialog";
import { api, remote } from "@/lib/api/client";
import type { RoomGroup } from "./DiscussionPage";

const loginNames = {
  google: "Google 个人账号",
  codex: "ChatGPT 账号",
  claude: "Claude 订阅账号",
  local: "本机 CLI 登录",
  api: "API Key",
};
type Preview = {
  name: string;
  version: string;
  previous?: string;
  changed: boolean;
  program: string;
  login: keyof typeof loginNames;
  preview: string;
};
const path = remote
  ? "group-room/admin/assistants/reauthorize"
  : "group-room/assistants/reauthorize";

export function RenewAssistant({
  group,
  seat,
  onRenewed,
  disabled = false,
}: {
  group: RoomGroup;
  seat: string;
  onRenewed?: () => Promise<void>;
  disabled?: boolean;
}) {
  const [open, setOpen] = useState(false);
  const [pending, setPending] = useState(false);
  const [preview, setPreview] = useState<Preview>();
  const [error, setError] = useState("");
  const [done, setDone] = useState(false);
  const a = group.assistants?.find((v) => v.id === seat);
  if (!a || group.owner !== group.self || (remote && !a.web)) return null;
  async function submit(confirmation?: Preview) {
    setPending(true);
    setOpen(true);
    setError("");
    setPreview(undefined);
    setDone(false);
    try {
      const data = await api<Preview>(
        path,
        {
          group_id: group.group_id,
          revision: group.revision,
          seat,
          ...(confirmation
            ? { confirmed: true, preview: confirmation.preview }
            : {}),
        },
        confirmation ? "PUT" : "POST",
      );
      if (confirmation) {
        await onRenewed?.();
        setDone(true);
        setOpen(false);
      } else setPreview(data);
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setPending(false);
    }
  }
  return (
    <>
      <Button
        type="button"
        variant="ghost"
        disabled={disabled || pending}
        title={"重新授权 " + a.name}
        onClick={() => void submit()}
      >
        <ShieldCheck size={16} />
        重新授权
      </Button>
      {done && (
        <span role="status" className="text-primary">
          授权已更新
        </span>
      )}
      <Dialog
        open={open}
        onOpenChange={(v) => {
          if (!pending) setOpen(v);
        }}
      >
        <DialogContent className="assistant-renew-dialog">
          <DialogHeader>
            <DialogTitle>重新授权 {a.name}</DialogTitle>
            <DialogDescription>成员设置不变，不会重发消息。</DialogDescription>
          </DialogHeader>
          {pending && (
            <p role="status" className="text-sm text-muted-foreground">
              正在验证助手…
            </p>
          )}
          {error && (
            <p role="alert" className="text-sm text-destructive">
              {error}
            </p>
          )}
          {preview && (
            <div className="assistant-renewal">
              <strong>
                {preview.changed ? "检测到助手程序变化" : "重新验证当前连接"}
              </strong>
              <dl>
                <dt>程序版本</dt>
                <dd>
                  {preview.previous && preview.version !== preview.previous
                    ? preview.previous + " → "
                    : ""}
                  {preview.version}
                </dd>
                <dt>登录方式</dt>
                <dd>{loginNames[preview.login]}</dd>
                <dt>程序标识</dt>
                <dd>
                  <code>{preview.program}</code>
                </dd>
              </dl>
            </div>
          )}
          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              disabled={pending}
              onClick={() => setOpen(false)}
            >
              取消
            </Button>
            {preview ? (
              <Button type="button" onClick={() => void submit(preview)}>
                <Check />
                确认重新授权
              </Button>
            ) : error ? (
              <Button type="button" onClick={() => void submit()}>
                <RefreshCw />
                重新检测
              </Button>
            ) : null}
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  );
}
