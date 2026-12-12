import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
} from "react";
import {
  Workflow,
  ArrowDown,
  ArrowUp,
  AtSign,
  Bot,
  Check,
  FileText,
  MessagesSquare,
  Paperclip,
  Pause,
  Play,
  Search,
  SlidersHorizontal,
  X,
} from "lucide-react";
import { TraceCanvas } from "../conversations/TraceCanvas";
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogDescription,
} from "@/components/ui/dialog";
import { Button } from "@/components/ui/button";
import { Message } from "@/features/messages/Message";
import { Result } from "@/features/settings/shared";
import { api, APIError } from "@/lib/api/client";
import type { RoomGroup } from "./DiscussionPage";
import { roomMentions } from "@/lib/presentation/room-mentions.mjs";
import {
  RoomMaterials,
  type MaterialRef,
  type SelectedMaterial,
} from "./RoomMaterials";

type Post = {
  id: string;
  owner: string;
  sequence: number;
  kind: string;
  text: string;
  targets?: string[];
  material?: MaterialRef;
  use_tools?: boolean;
  used_tools?: string[];
};
type History = {
  posts: Post[];
  more: boolean;
  revision: number;
  names_revision?: number;
};

export function RoomChat({
  group,
  label,
  refresh,
  update,
  libraryRequest,
}: {
  group: RoomGroup;
  label: (id: string) => string;
  refresh: () => Promise<void>;
  update: (v: RoomGroup) => void;
  libraryRequest: number;
}) {
  const [canvas, showCanvas] = useState(false);
  const [posts, setPosts] = useState<Post[]>([]),
    [more, setMore] = useState(false),
    [loaded, setLoaded] = useState(false);
  const [draft, setDraft] = useState(""),
    [picked, setTargets] = useState<string[]>([]),
    [useTools, setTools] = useState(false),
    [source, setSource] = useState<SelectedMaterial>();
  const [ask, setAsk] = useState(false),
    [picker, setPicker] = useState<false | { ref?: MaterialRef }>(false);
  const [revision, setRevision] = useState<string>(),
    [busy, setBusy] = useState(false),
    [error, setError] = useState(""),
    [readError, setReadError] = useState("");
  const [jump, setJump] = useState(false);
  const live = useRef(false),
    follow = useRef(true),
    older = useRef(false),
    pane = useRef<HTMLDivElement>(null),
    input = useRef<HTMLTextAreaElement>(null),
    priorLibrary = useRef(libraryRequest);
  const key = useRef<{ signature: string; id: string } | null>(null),
    anchor = useRef<{ height: number; top: number } | null>(null);
  const typed: { id: string; start: number; end: number }[] = roomMentions(
    draft,
    group.members ?? [],
    label,
  );
  const targets = [...new Set([...picked, ...typed.map((m) => m.id)])];
  const revisionKey = group.revision + ":" + (group.names_revision ?? 0);
  const changed =
    Boolean(draft.trim() || targets.length || source) &&
    revision !== undefined &&
    revision !== revisionKey;
  const mark = () => setRevision((v) => v ?? revisionKey);
  const blocked = busy || Boolean(group.paused);
  const path =
    "group-room/posts?group_id=" + encodeURIComponent(group.group_id!);
  useEffect(() => {
    if (libraryRequest !== priorLibrary.current) {
      priorLibrary.current = libraryRequest;
      setPicker({});
    }
  }, [libraryRequest]);
  const read = useCallback(
    async (before = 0) => {
      try {
        const res = await api<History>(
          path + (before ? "&before=" + before : ""),
        );
        if (!live.current) return;
        if (
          res.revision !== group.revision ||
          (res.names_revision ?? 0) !== (group.names_revision ?? 0)
        ) {
          await refresh();
          return;
        }
        if (before && pane.current)
          anchor.current = {
            height: pane.current.scrollHeight,
            top: pane.current.scrollTop,
          };
        setPosts((old) => {
          if (
            !before &&
            res.more &&
            old.length &&
            res.posts.length &&
            !res.posts.some((p) => old.some((x) => x.id === p.id))
          ) {
            older.current = false;
            return res.posts;
          }
          const merged = new Map(old.map((x) => [x.id, x]));
          for (const p of res.posts) merged.set(p.id, p);
          return merged.size === old.length
            ? old
            : [...merged.values()].sort((a, b) => a.sequence - b.sequence);
        });
        if (before) {
          older.current = true;
          setMore(res.more);
        } else if (!older.current) setMore(res.more);
        setLoaded(true);
        setReadError("");
      } catch (e) {
        if (!live.current) return;
        if (e instanceof APIError && [403, 409].includes(e.status)) {
          setPosts([]);
          setPicker(false);
          await refresh();
        } else setReadError((e as Error).message);
      }
    },
    [path, group.revision, group.names_revision, refresh],
  );
  useEffect(() => {
    live.current = true;
    let active = true,
      timer: ReturnType<typeof setTimeout>;
    const poll = async () => {
      if (!document.hidden) await read();
      if (active) timer = setTimeout(poll, 3500);
    };
    void poll();
    return () => {
      active = false;
      live.current = false;
      clearTimeout(timer);
    };
  }, [read]);
  useLayoutEffect(() => {
    const el = pane.current;
    if (!el) return;
    if (anchor.current) {
      el.scrollTop =
        anchor.current.top + el.scrollHeight - anchor.current.height;
      anchor.current = null;
    } else if (follow.current) el.scrollTop = el.scrollHeight;
  }, [posts]);
  const send = async () => {
    if (blocked || changed || (!draft.trim() && !source)) return;
    const text = draft.trim(),
      recipients = [...new Set(targets)],
      tools = useTools && recipients.length > 0;
    const signature = JSON.stringify([
      group.group_id,
      group.revision,
      text,
      recipients,
      source,
      tools,
    ]);
    if (key.current?.signature !== signature)
      key.current = { signature, id: crypto.randomUUID() };
    setBusy(true);
    setError("");
    try {
      await api("group-room/posts", {
        group_id: group.group_id,
        revision: group.revision,
        request_id: key.current.id,
        text,
        targets: recipients,
        use_tools: tools,
        ...(source?.id
          ? { material_id: source.id }
          : source
            ? { upload: { name: source.name, text: source.text } }
            : {}),
      });
      if (!live.current) return;
      key.current = null;
      setDraft("");
      setTargets([]);
      setTools(false);
      setSource(undefined);
      setRevision(undefined);
      setAsk(false);
      follow.current = true;
      await read();
    } catch (e) {
      if (live.current) {
        setError((e as Error).message);
        if (e instanceof APIError && [403, 409].includes(e.status))
          await refresh();
      }
    } finally {
      if (live.current) setBusy(false);
    }
  };
  function toggle(id: string) {
    mark();
    if (typed.some((m) => m.id === id)) {
      let next = draft;
      for (const m of typed.filter((m) => m.id === id).reverse())
        next = next.slice(0, m.start) + next.slice(m.end);
      setDraft(next);
      setTargets((v) => v.filter((x) => x !== id));
      return;
    }
    setTargets((old) =>
      old.includes(id) ? old.filter((v) => v !== id) : [...old, id],
    );
  }
  return (
    <div className="room-body">
      <div
        className="room-scroll"
        ref={pane}
        tabIndex={0}
        aria-label="讨论记录"
        onScroll={(e) => {
          const el = e.currentTarget;
          follow.current =
            el.scrollHeight - el.clientHeight - el.scrollTop < 64;
          setJump(!follow.current);
        }}
      >
        <div className="room-column room-history">
          <Result error={readError} />
          {more && (
            <Button
              variant="ghost"
              disabled={busy}
              onClick={() => void read(posts[0]?.sequence)}
            >
              较早的发言
            </Button>
          )}
          {loaded && !posts.length && (
            <div className="room-empty">
              <MessagesSquare />
              <h2>还没有发言</h2>
            </div>
          )}
          <ol className="room-transcript" aria-label="房间消息">
            {posts.map((p) => {
              const me = p.kind !== "agent" && p.owner === group.self;
              return (
                <li key={p.id} className={me ? "room-me" : "room-them"}>
                  {!me && (
                    <span aria-hidden="true" className="room-avatar">
                      {p.kind === "agent" ? <Bot /> : <AtSign />}
                    </span>
                  )}
                  <div className="room-turn">
                    <div className="room-byline">
                      <strong title={p.owner}>
                        {me
                          ? "你"
                          : p.kind === "agent"
                            ? label(p.owner)
                            : "管理员 · " + label(p.owner)}
                      </strong>
                      {p.targets?.map((id) => (
                        <span key={id} title={id}>
                          @{label(id)}
                        </span>
                      ))}
                    </div>
                    {p.text && (
                      <div className="room-message-body">
                        {p.kind === "agent" ? (
                          <Message text={p.text} />
                        ) : (
                          <p>{p.text}</p>
                        )}
                      </div>
                    )}
                    {p.material && (
                      <button
                        className="room-file"
                        title="查看共享资料"
                        onClick={() => setPicker({ ref: p.material })}
                      >
                        <FileText />
                        <span>{p.material.name}</span>
                        <small>
                          {Math.max(1, Math.ceil(p.material.bytes / 1024))} KiB
                        </small>
                      </button>
                    )}
                    {!!p.used_tools?.length && (
                      <div className="room-trace" aria-label="已使用工具">
                        {p.used_tools.map((n) => (
                          <span key={n}>
                            {n === "room_search" ? <Search /> : <FileText />}
                            {n === "room_search" ? "已搜索房间" : "已读取资料"}
                          </span>
                        ))}
                      </div>
                    )}
                  </div>
                </li>
              );
            })}
          </ol>
        </div>
      </div>
      <div className="room-dock">
        <div className="room-column">
          {jump && (
            <Button
              className="room-jump"
              variant="outline"
              onClick={() => {
                if (pane.current)
                  pane.current.scrollTop = pane.current.scrollHeight;
              }}
            >
              <ArrowDown />
              最新消息
            </Button>
          )}
          <Result error={error} />
          {changed && (
            <div className="group-actions" role="status">
              房间成员、显示名或状态已变化。
              <Button
                variant="outline"
                onClick={() => {
                  setTargets((v) =>
                    v.filter((id) => group.members?.includes(id)),
                  );
                  setRevision(revisionKey);
                }}
              >
                已核对当前成员
              </Button>
            </div>
          )}
          <form
            className="room-composer"
            onSubmit={(e) => {
              e.preventDefault();
              void send();
            }}
          >
            {(source || targets.length > 0) && (
              <div className="room-selected">
                {source && (
                  <button
                    type="button"
                    disabled={blocked}
                    title="移除资料"
                    aria-label={"移除资料 " + source.name}
                    onClick={() => setSource(undefined)}
                  >
                    <Paperclip />
                    {source.name}
                    <X />
                  </button>
                )}
                {targets.map((id) => (
                  <button
                    key={id}
                    type="button"
                    title={"取消点名 " + label(id)}
                    disabled={blocked}
                    onClick={() => toggle(id)}
                  >
                    @{label(id)}
                    <X />
                  </button>
                ))}
              </div>
            )}
            {ask && (
              <fieldset className="room-mention" disabled={blocked}>
                <legend>点名回复</legend>
                {(group.members ?? []).map((id) => (
                  <label className="check-line" key={id} title={id}>
                    <input
                      type="checkbox"
                      checked={targets.includes(id)}
                      onChange={() => toggle(id)}
                    />
                    {label(id)}
                    {id === group.self ? "（本 Core）" : ""}
                  </label>
                ))}
              </fieldset>
            )}
            <textarea
              ref={input}
              aria-label="房间发言"
              disabled={blocked}
              value={draft}
              rows={2}
              placeholder={group.paused ? "讨论已暂停" : "发消息给讨论室…"}
              onChange={(e) => {
                mark();
                setDraft(e.target.value);
              }}
              onKeyDown={(e) => {
                if (
                  e.key === "Enter" &&
                  !e.shiftKey &&
                  !e.nativeEvent.isComposing &&
                  e.nativeEvent.keyCode !== 229
                ) {
                  e.preventDefault();
                  void send();
                }
                if (e.key === "Escape") setAsk(false);
              }}
            />
            <div className="room-toolbar">
              <Button
                type="button"
                variant="ghost"
                aria-label="点名成员"
                title="点名成员"
                aria-expanded={ask}
                disabled={blocked}
                onClick={() => setAsk((v) => !v)}
              >
                <AtSign />
                <span>点名</span>
              </Button>
              <Button
                type="button"
                variant="ghost"
                aria-label="添加资料"
                title="添加资料"
                disabled={blocked}
                onClick={() => setPicker({})}
              >
                <Paperclip />
                <span>资料</span>
              </Button>
              <Button
                type="button"
                variant="ghost"
                aria-label="房间工具"
                title="搜索房间记录、读取本条消息的资料"
                aria-pressed={useTools && targets.length > 0}
                disabled={blocked}
                onClick={() => {
                  mark();
                  if (!targets.length) {
                    setAsk(true);
                    setTools(true);
                  } else setTools((v) => !v);
                }}
              >
                <SlidersHorizontal />
                <span>工具</span>
                {useTools && targets.length > 0 && <Check />}
              </Button>
              <Button
                type="submit"
                className="room-send"
                aria-label="发送发言"
                title="发送发言"
                disabled={blocked || changed || (!draft.trim() && !source)}
              >
                <ArrowUp />
              </Button>
            </div>
          </form>
          <div className="room-footer">
            <small>
              {group.paused
                ? "已暂停"
                : targets.length
                  ? "点名 " + targets.length + " 位 Core"
                  : "发送到房间"}
              {source ? " · 资料对所有成员可见" : ""}
            </small>
            {!!posts.length && (
              <button title="讨论协作图" onClick={() => showCanvas(true)}>
                <Workflow />
                协作图
              </button>
            )}
            {group.owner === group.self && (
              <button
                title={group.paused ? "恢复讨论" : "暂停讨论"}
                disabled={busy}
                onClick={async () => {
                  setBusy(true);
                  setError("");
                  try {
                    update(
                      await api<RoomGroup>("group-room/pause", {
                        group_id: group.group_id,
                        revision: group.revision,
                        paused: !group.paused,
                      }),
                    );
                  } catch (e) {
                    setError((e as Error).message);
                  } finally {
                    setBusy(false);
                  }
                }}
              >
                {group.paused ? <Play /> : <Pause />}
                {group.paused ? "恢复讨论" : "暂停讨论"}
              </button>
            )}
          </div>
        </div>
      </div>
      {canvas && !!posts.length && (
        <Dialog open onOpenChange={showCanvas}>
          <DialogContent className="collaboration-dialog">
            <DialogHeader>
              <DialogTitle>讨论协作图</DialogTitle>
              <DialogDescription>
                按发言顺序 · 已加载 {posts.length} 条消息
              </DialogDescription>
            </DialogHeader>
            <TraceCanvas
              nodes={posts.map((post) => ({
                id: post.id,
                order: post.sequence,
                title:
                  post.kind === "agent"
                    ? label(post.owner)
                    : post.owner === group.self
                      ? "你"
                      : "管理员 · " + label(post.owner),
                subtitle: post.text || post.material?.name || "房间消息",
                icon:
                  post.kind === "agent" ? (
                    <Bot size={16} />
                  ) : (
                    <AtSign size={16} />
                  ),
                label: post.targets?.length
                  ? "点名 " + post.targets.length + " 位成员"
                  : post.kind === "agent"
                    ? "Core 回复"
                    : "发言",
                status: "done",
                duration: post.used_tools?.length
                  ? "工具 " + post.used_tools.length
                  : undefined,
              }))}
              detail={(i) => {
                const post = posts[i];
                return (
                  <div className="delegation-detail">
                    <strong>{label(post.owner)}</strong>
                    {post.targets?.length ? (
                      <p>
                        {post.targets.map((id) => "@" + label(id)).join(" ")}
                      </p>
                    ) : null}
                    <pre>{post.text}</pre>
                    {post.used_tools?.map((n) => (
                      <code key={n}>{n}</code>
                    ))}
                    {post.material && (
                      <button
                        className="room-file"
                        onClick={() => {
                          showCanvas(false);
                          setPicker({ ref: post.material });
                        }}
                      >
                        <FileText size={15} />
                        {post.material.name}
                      </button>
                    )}
                  </div>
                );
              }}
            />
          </DialogContent>
        </Dialog>
      )}
      {picker && (
        <RoomMaterials
          groupID={group.group_id!}
          initial={picker.ref}
          close={() => setPicker(false)}
          choose={(v) => {
            mark();
            setSource(v);
            input.current?.focus();
          }}
        />
      )}
    </div>
  );
}
