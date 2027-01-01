import { useState, useEffect } from "react";
import {
  MessageSquarePlus,
  MessagesSquare,
  UsersRound,
  ArrowRight,
} from "lucide-react";
import { api, remote } from "@/lib/api/client";
import { report } from "@/lib/store/runtime";
import type { LocalDiscussion, Turn } from "@/lib/api/types";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogDescription,
  DialogFooter,
} from "@/components/ui/dialog";
import "./local-discussions.css";

type Entry = { id: string; name: string; reason?: string; model: string };
type Options = {
  chat?: string;
  turns?: Turn[];
  current?: LocalDiscussion;
  openChat: (id: string) => Promise<void>;
};

export function RoomEditor({ chat, turns, current, openChat }: Options) {
  const [open, show] = useState(false);
  const [busy, setBusy] = useState(false);
  const [directory, set] = useState<Entry[]>([]);
  const [key, identify] = useState("");
  const [room, edit] = useState<LocalDiscussion>({
    id: "",
    members: [],
    title: "",
    revision: 0,
  });
  const [messages, select] = useState<string[]>([]);
  const [files, include] = useState<string[]>([]);
  const [legacy, importLegacy] = useState(false);
  const source = (turns || [])
    .filter((t) => t.state === "completed")
    .flatMap((t) => t.messages)
    .filter((m) => m.role === "user" || m.role === "assistant");
  const items = source.filter((m) => messages.includes(m.key));
  async function start() {
    identify(crypto.randomUUID());
    show(true);
    select([]);
    include([]);
    importLegacy(false);
    edit(current || { id: "", members: [], title: "", revision: 0 });
    setBusy(true);
    try {
      const data = await api<{ members: Entry[] }>("chats/new/mentions", {
        action: "directory",
      });
      set(data.members);
    } catch (e) {
      report(e);
      show(false);
    } finally {
      setBusy(false);
    }
  }
  async function save() {
    setBusy(true);
    try {
      const out = await api<LocalDiscussion>(
        "chats/" + (chat || "new") + "/mentions",
        {
          action: current ? "room.update" : "room.create",
          room,
          request_key: key,
          legacy,
          messages: items.map((m) => m.key),
          attachments: items.flatMap((m) =>
            (m.attachments || [])
              .filter((a) => files.includes(a.id))
              .map((a) => a.id),
          ),
        },
      );
      show(false);
      await openChat(out.id);
    } catch (e) {
      report(e);
    } finally {
      setBusy(false);
    }
  }
  return (
    <>
      <Button type="button" variant="ghost" onClick={() => void start()}>
        {current ? <UsersRound /> : <MessageSquarePlus />}
        {current ? "房间成员" : chat ? "转为讨论室" : "新建本地房间"}
      </Button>
      <Dialog open={open} onOpenChange={show}>
        <DialogContent className="local-discussion-dialog">
          <DialogHeader>
            <DialogTitle>
              {current ? room.title : chat ? "转为讨论室" : "新建本地房间"}
            </DialogTitle>
            <DialogDescription>
              {!current&&room.title&&<span className="room-target">{room.title} · </span>}
              {room.members.length} 位成员
              {chat && !current ? " · 已选 " + items.length + " 条消息" : ""}
            </DialogDescription>
          </DialogHeader>
          <div className="local-discussion-form">
            {!current && (
              <label>
                房间名称
                <input
                  value={room.title}
                  onChange={(e) => edit({ ...room, title: e.target.value })}
                  maxLength={60}
                />
              </label>
            )}
            <fieldset>
              <legend>成员</legend>
              {directory.map((m) => (
                <label key={m.id}>
                  <input
                    type="checkbox"
                    checked={room.members.includes(m.id)}
                    onChange={(e) =>
                      edit({
                        ...room,
                        members: e.target.checked
                          ? [...room.members, m.id]
                          : room.members.filter((id) => id !== m.id),
                        default: room.default === m.id ? "" : room.default,
                      })
                    }
                  />
                  {m.name}
                  <small>{m.reason || m.model}</small>
                </label>
              ))}
            </fieldset>
            <label>
              默认回复
              <select
                value={room.default || ""}
                onChange={(e) => edit({ ...room, default: e.target.value })}
              >
                <option value="">仅点名回复</option>
                {directory
                  .filter(
                    (m) =>
                      room.members.includes(m.id) && !m.id.startsWith("cli_"),
                  )
                  .map((m) => (
                    <option key={m.id} value={m.id}>
                      {m.name}
                    </option>
                  ))}
              </select>
            </label>
            {!chat && !remote && (
              <label>
                <input
                  type="checkbox"
                  checked={legacy}
                  onChange={(e) => importLegacy(e.target.checked)}
                />
                导入旧本地讨论的全部发言
              </label>
            )}

            {chat && !current && (
              <fieldset>
                <legend>共享内容</legend>
                {source.map((m) => (
                  <div key={m.key}>
                    <label>
                      <input
                        type="checkbox"
                        checked={messages.includes(m.key)}
                        onChange={(e) =>
                          select(
                            e.target.checked
                              ? [...messages, m.key]
                              : messages.filter((k) => k !== m.key),
                          )
                        }
                      />
                      <span>
                        <strong>
                          {m.member_reply?.name ||
                            (m.role === "user" ? "我" : "主助手")}
                        </strong>{" "}
                        · {m.raw.slice(0, 140)}
                        {m.raw.length > 140 || m.truncated ? "…（整条）" : ""}
                      </span>
                    </label>
                    {messages.includes(m.key) &&
                      m.attachments?.map((a) => (
                        <label key={a.id}>
                          <input
                            type="checkbox"
                            checked={files.includes(a.id)}
                            onChange={(e) =>
                              include(
                                e.target.checked
                                  ? [...files, a.id]
                                  : files.filter((id) => id !== a.id),
                              )
                            }
                          />
                          {a.name}
                        </label>
                      ))}
                  </div>
                ))}
              </fieldset>
            )}
          </div>
          <DialogFooter>
            <Button variant="ghost" onClick={() => show(false)}>
              取消
            </Button>
            <Button
              disabled={busy || !room.title.trim() || !room.members.length}
              onClick={() => void save()}
            >
              {current ? "保存" : chat ? "确认并转入" : "创建房间"}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  );
}
export function LocalDiscussions({ openChat }: Options) {
  const [rooms, set] = useState<LocalDiscussion[]>([]);
  const [error, fail] = useState(false);
  useEffect(() => {
    api<LocalDiscussion[]>("chats/new/mentions", { action: "room.list" })
      .then(set)
      .catch(() => fail(true));
  }, []);
  return (
    <div className="local-discussions">
      <RoomEditor openChat={openChat} />
      {rooms.length > 0 && (
        <details>
          <summary>
            <MessagesSquare size={16} />
            本地讨论 · {rooms.length}
          </summary>
          <div>
            {rooms.map((room) => (
              <button key={room.id} onClick={() => void openChat(room.id)}>
                <span>{room.title}</span>
                <small>{room.members.length} 人</small>
                <ArrowRight size={14} />
              </button>
            ))}
          </div>
        </details>
      )}
      {error && <small>本地房间列表不可用</small>}
    </div>
  );
}
