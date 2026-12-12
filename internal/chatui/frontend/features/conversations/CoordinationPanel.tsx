import { useEffect, useState, useRef } from "react";
import { api } from "@/lib/api/client";
import { useRuntime } from "@/lib/store/runtime";
import { Button } from "@/components/ui/button";
import { Choice } from "@/components/Choice";

type RecordItem = {
  id: string;
  owner: string;
  revision: number;
  body: {
    title?: string;
    text?: string;
    target?: string;
    state?: string;
    instructions?: string;
    paused?: boolean;
    preview?: string;
    hash?: string;
    result?: { Content?: string; content?: string };
  };
};
type Settings = {
  revision: number;
  enabled: boolean;
  rooms: boolean;
  writes: boolean;
  space_id: string;
};
const call = <T,>(body: object) => api<T>("attach/coordination", body);

export function CoordinationPanel({
  chat,
  members,
}: {
  chat: string;
  members: { core_id: string; model_source: string }[];
}) {
  const runtime = useRuntime();
  const [settings, setSettings] = useState<Settings | null>(null);
  const draftRevision = useRef<number | null>(null);
  const draftRequest = useRef<{ signature: string; id: string } | null>(null);
  const editSettings = () => {
    draftRevision.current ??= settings?.revision ?? 0;
  };
  const [section, setSection] = useState("document"),
    [target, setTarget] = useState("");
  const [items, setItems] = useState<RecordItem[]>([]),
    [posts, setPosts] = useState<RecordItem[]>([]);
  const [room, setRoom] = useState(""),
    [title, setTitle] = useState(""),
    [text, setText] = useState("");
  const [path, setPath] = useState(""),
    [space, setSpace] = useState("");
  const [rooms, setRooms] = useState(false),
    [writes, setWrites] = useState(false);
  const [busy, setBusy] = useState(false),
    [error, setError] = useState("");

  async function refresh() {
    const value = await call<Settings>({ action: "settings" });
    setSettings(value);
    if (draftRevision.current === null) {
      setRooms(value.rooms);
      setWrites(value.writes);
      setSpace(value.space_id);
    }
    if (value.enabled) {
      setItems(await call<RecordItem[]>({ action: `${section}.list` }));
      if (room && section === "room")
        setPosts(await call<RecordItem[]>({ action: "post.list", id: room }));
    }
  }
  useEffect(() => {
    let live = true;
    const read = () => {
      if (live)
        void refresh().catch((e) => {
          if (live) setError(String(e));
        });
    };
    read();
    const timer = setInterval(read, 5000);
    return () => {
      live = false;
      clearInterval(timer);
    };
  }, [section, room, chat]);

  async function perform(command: object) {
    setBusy(true);
    setError("");
    try {
      await call(command);
      if ((command as { action?: string }).action === "configure")
        draftRevision.current = null;
      await refresh();
      return true;
    } catch (e) {
      setError(String(e));
      return false;
    } finally {
      setBusy(false);
    }
  }
  async function submit() {
    const signature = JSON.stringify({
      section,
      target,
      title,
      text,
      room,
      path,
      chat,
    });
    if (draftRequest.current?.signature !== signature)
      draftRequest.current = { signature, id: crypto.randomUUID() };
    const id = draftRequest.current.id;
    const payload =
      section === "document"
        ? {
            action: "document.publish",
            id,
            revision: 0,
            title,
            text,
            members: target ? [target] : [],
          }
        : section === "job"
          ? {
              action: "job.create",
              id,
              target,
              instructions: title || text,
              materials: title ? text : "",
              conversation_id: chat,
            }
          : section === "room"
            ? room
              ? {
                  action: "post.append",
                  id,
                  target: room,
                  text,
                  targets: target ? [target] : [],
                }
              : {
                  action: "room.save",
                  id,
                  revision: 0,
                  title,
                  members: target ? [target] : [],
                }
            : {
                action: "write.request",
                id,
                target,
                tool: "file_create",
                arguments: { path, content: text },
              };
    if (await perform(payload)) draftRequest.current = null;
  }
  return (
    <details className="coordination-panel">
      <summary>共享资料、自动调度与讨论室</summary>
      {error && <p role="alert">{error}</p>}
      <details>
        <summary>
          本 Core 的协作设置 · {settings?.enabled ? "已开启" : "未开启"}
        </summary>
        <Choice
          label="讨论室专用本地空间"
          value={space || settings?.space_id || ""}
          onChange={(value) => {
            editSettings();
            setSpace(value);
          }}
          options={runtime.spaces
            .filter((s) => s.source === "local" && s.id !== "local")
            .map((s) => [s.id, s.title])}
        />
        <label>
          <input
            type="checkbox"
            checked={rooms}
            onChange={(e) => {
              editSettings();
              setRooms(e.target.checked);
            }}
          />
          接收讨论室点名
        </label>
        <label>
          <input
            type="checkbox"
            checked={writes}
            onChange={(e) => {
              editSettings();
              setWrites(e.target.checked);
            }}
          />
          接收逐项人工确认的文件操作
        </label>
        <p>
          普通讨论室不使用工具；默认群聊的资料工具在「多 Core → 讨论室成员」单独设置。
          文件操作限定为本 Core
          已登记的目录；默认关闭。开启协作不会修改接单开关或空间权限。
        </p>
        <Button
          disabled={busy || !settings}
          onClick={() =>
            void perform({
              action: "configure",
              revision: draftRevision.current ?? settings?.revision,
              enabled: true,
              target: space || settings?.space_id,
              arguments: { rooms, writes },
            })
          }
        >
          保存并开启
        </Button>
        <Button
          variant="ghost"
          disabled={busy || !settings}
          onClick={() =>
            void perform({
              action: "configure",
              revision: settings?.revision,
              enabled: false,
              arguments: { rooms: false, writes: false },
            })
          }
        >
          停用协作
        </Button>
      </details>
      {settings?.enabled && (
        <>
          <Choice
            label="协作功能"
            value={section}
            onChange={(v) => {
              setSection(v);
              setRoom("");
              setItems([]);
            }}
            options={[
              ["document", "共享资料"],
              ["job", "自动调度"],
              ["room", "讨论室"],
              ["write", "远端文件操作"],
            ]}
          />
          <Choice
            label={section === "job" ? "执行 Core" : "共享或点名的 Core"}
            value={target}
            onChange={setTarget}
            options={[
              [
                "",
                section === "job" ? "由调度器选择可接单的 Core" : "暂不指定",
              ],
              ...members.map((m): [string, string] => [
                m.core_id,
                m.core_id.slice(0, 12),
              ]),
            ]}
          />
          {items.length === 0 && <p>还没有记录。</p>}
          {items.map((item) => (
            <article className="mailbox-card" key={item.id}>
              <strong>
                {item.body.title ||
                  item.body.instructions ||
                  item.id.slice(0, 12)}
              </strong>
              <p>
                {item.body.state || (item.body.paused ? "已暂停" : "可用")} ·{" "}
                {item.owner.slice(0, 12)}
              </p>
              {item.body.text && <pre>{item.body.text}</pre>}
              {section === "job" &&
                !["completed", "failed", "abandoned", "blocked"].includes(
                  item.body.state || "",
                ) && (
                  <Button
                    variant="ghost"
                    disabled={busy}
                    onClick={() =>
                      void perform({
                        action: "job.cancel",
                        id: item.id,
                        revision: item.revision,
                      })
                    }
                  >
                    请求取消任务
                  </Button>
                )}
              {item.body.preview && <pre>{item.body.preview}</pre>}
              {section === "document" && (
                <Button
                  variant="ghost"
                  disabled={busy}
                  onClick={() =>
                    void perform({
                      action: "document.revoke",
                      id: item.id,
                      revision: item.revision,
                    })
                  }
                >
                  撤销发布
                </Button>
              )}
              {section === "room" && (
                <>
                  <Button
                    variant="outline"
                    onClick={() => {
                      setRoom(item.id);
                      setPosts([]);
                    }}
                  >
                    进入讨论
                  </Button>
                  <Button
                    variant="ghost"
                    disabled={busy}
                    onClick={() =>
                      void perform({
                        action: "room.pause",
                        id: item.id,
                        revision: item.revision,
                        enabled: !item.body.paused,
                      })
                    }
                  >
                    {item.body.paused ? "恢复讨论" : "暂停讨论"}
                  </Button>
                </>
              )}
              {section === "write" &&
                item.body.state === "awaiting_approval" && (
                  <Button
                    disabled={busy}
                    onClick={() =>
                      void perform({
                        action: "write.approve",
                        id: item.id,
                        revision: item.revision,
                        hash: item.body.hash,
                      })
                    }
                  >
                    确认此目标与差异
                  </Button>
                )}
              {item.body.result && (
                <pre>
                  {item.body.result.Content ||
                    item.body.result.content ||
                    "操作结果已保存，请查看执行 Core 的记录。"}
                </pre>
              )}
            </article>
          ))}
          {section === "room" && room && (
            <>
              <p>
                当前房间：{room}。发言对房间所有成员公开；点名才会触发回复。
              </p>
              {posts.map((post) => (
                <blockquote key={post.id}>
                  <small>{post.owner.slice(0, 12)}</small>
                  <pre>{post.body.text}</pre>
                </blockquote>
              ))}
              <Button
                variant="ghost"
                onClick={() => {
                  setRoom("");
                  setPosts([]);
                }}
              >
                创建其他房间
              </Button>
            </>
          )}
          {section !== "room" || !room ? (
            <label>
              标题或任务
              <input value={title} onChange={(e) => setTitle(e.target.value)} />
            </label>
          ) : null}
          {section === "write" && (
            <label>
              目标目录内的相对文件路径
              <input value={path} onChange={(e) => setPath(e.target.value)} />
            </label>
          )}
          <label>
            {section === "write"
              ? "新文件的确切内容"
              : section === "room"
                ? "发言"
                : "正文或任务材料"}
            <textarea value={text} onChange={(e) => setText(e.target.value)} />
          </label>
          <Button
            disabled={busy || (section === "write" && (!target || !path))}
            onClick={() => void submit()}
          >
            {section === "document"
              ? "发布资料"
              : section === "job"
                ? "提交调度任务"
                : section === "room"
                  ? room
                    ? "发送发言"
                    : "创建讨论室"
                  : "请求 B 预览新建文件"}
          </Button>
        </>
      )}
    </details>
  );
}
