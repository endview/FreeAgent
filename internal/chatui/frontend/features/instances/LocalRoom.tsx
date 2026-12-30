import { useState } from "react";
import { MessagesSquare, Send, RefreshCw } from "lucide-react";
import { api } from "@/lib/api/client";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogDescription,
} from "@/components/ui/dialog";

type LocalRoster = {
  enabled: boolean;
  revision: number;
  members: {
    id: string;
    name: string;
    disabled?: boolean;
    archived?: boolean;
  }[];
};
type Post = {
  id: string;
  text: string;
  status: string;
  replies?: { name: string; id: string; text: string }[];
};
const send = <T,>(c: Record<string, unknown>) => api<T>("attach/members", c);

export function LocalRoom() {
  const [open, show] = useState(false),
    [text, write] = useState(""),
    [targets, select] = useState<string[]>([]);
  const [posts, update] = useState<Post[]>([]),
    [list, set] = useState<LocalRoster>();
  const [busy, lock] = useState(false),
    [error, note] = useState(""),
    [key, save] = useState("");
  async function sync(submit = false) {
    lock(true);
    note("");
    try {
      if (submit) {
        const id = key || crypto.randomUUID();
        save(id);
        await send({
          action: "room.post",
          request_key: id,
          targets,
          prompt: text,
          revision: list?.revision,
        });
        save("");
        select([]);
        write("");
      }
      set((await send<{ roster: LocalRoster }>({ action: "list" })).roster);
      update(await send<Post[]>({ action: "room.list" }));
    } catch (e) {
      note(String(e));
    } finally {
      lock(false);
    }
  }
  return (
    <>
      <Button
        variant="outline"
        onClick={() => {
          show(true);
          void sync();
        }}
      >
        <MessagesSquare size={16} />本 Core 讨论
      </Button>
      <Dialog open={open} onOpenChange={show}>
        <DialogContent className="management-dialog member-panel">
          <DialogHeader>
            <DialogTitle>本 Core 讨论</DialogTitle>
            <DialogDescription>本机 · 不发送到其他 Core</DialogDescription>
          </DialogHeader>
          {error && <p role="alert">{error}</p>}

          {list?.enabled ? (
            <div className="member-icons">
              {list.members
                .filter((m) => !m.archived && !m.disabled)
                .map((m) => (
                  <label key={m.id}>
                    <input
                      type="checkbox"
                      aria-label={"点名 " + m.name}
                      checked={targets.includes(m.id)}
                      disabled={
                        busy || (targets.length >= 2 && !targets.includes(m.id))
                      }
                      onChange={() => {
                        save("");
                        select(
                          targets.includes(m.id)
                            ? targets.filter((id) => id !== m.id)
                            : [...targets, m.id],
                        );
                      }}
                    />
                    @{m.name}
                  </label>
                ))}
            </div>
          ) : (
            <small>多人协作未开启</small>
          )}
          <textarea
            aria-label="本地发言"
            value={text}
            disabled={busy}
            rows={3}
            onChange={(e) => {
              save("");
              write(e.target.value);
            }}
          />
          <div className="mailbox-heading">
            <Button
              variant="ghost"
              aria-label="刷新本地消息"
              title="刷新本地消息"
              disabled={busy}
              onClick={() => void sync()}
            >
              <RefreshCw size={16} />
            </Button>
            <Button
              disabled={!text.trim() || busy || !list}
              onClick={() => void sync(true)}
            >
              <Send size={16} />
              {busy
                ? "正在处理"
                : targets.length
                  ? "发送并点名 " + targets.length + " 人"
                  : "仅发言"}
            </Button>
          </div>
          {posts.map((post) => (
            <div key={post.id} className="member-check">
              <strong>我</strong>
              <p>{post.text}</p>
              {post.status === "pending" && <small>等待回复</small>}
              {post.status === "unconfirmed" && <small>结果待核实</small>}
              {post.replies?.map((m) => (
                <div key={m.id}>
                  <strong>{m.name}</strong>
                  <p>{m.text}</p>
                </div>
              ))}
            </div>
          ))}
        </DialogContent>
      </Dialog>
    </>
  );
}
