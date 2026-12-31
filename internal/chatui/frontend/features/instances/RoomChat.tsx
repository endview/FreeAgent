import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
} from "react";
import {
  Workflow,
  ImagePlus,
  Globe,
  ChevronDown,
  Clock,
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
import { RoomAnswer, RoomMessageActions } from "./RoomAnswer";
import { RoomImage, type ImageInfo } from "./RoomImage";
import { Result } from "@/features/settings/shared";
import { api, APIError } from "@/lib/api/client";
import type { RoomGroup } from "./DiscussionPage";
import { RoomMembers, type MemberInfo } from "./RoomMembers";
import { MemberMark } from "./Avatar";
import { providers, reviewState, type Assistant } from "./RoomAssistants";
import { RenewAssistant } from "./RenewAssistant";
import { SearchProgress, type SearchCounts } from "./SearchProgress";
import { documentName } from "./SaveRoomDocument";
import { BookOpen, FilePlus2 } from "lucide-react";
import { roomMentions } from "@/lib/presentation/room-mentions.mjs";
import {
  RoomMaterials,
  type MaterialRef,
  type SelectedMaterial,
} from "./RoomMaterials";

function referenceHosts(text: string) {
  const hosts = new Set<string>();
  for (const [raw] of text.matchAll(/https?:\/\/[^\s<>"，。）、）\])]+/gi)) {
    try {
      const u = new URL(raw);
      if (!u.username && !u.password && u.hostname) hosts.add(u.hostname);
    } catch {
      continue;
    }
    if (hosts.size === 3) break;
  }
  return Array.from(hosts).join(" · ");
}

type Post = {
  context_usage?: {
    brief?: number;
    mode: string;
    count: number;
    bytes: number;
    summarized?: number;
    trimmed?: boolean;
    materials?: number;
  };
  image?: ImageInfo;
  answer_bytes?: number;
  search?: Record<string, SearchCounts>;
  assistant?: Assistant;
  parent?: string;
  recipients?: { id: string; share?: boolean; generate_image?: boolean }[];
  progress?: Record<string, string>;
  overdue?: Record<string, boolean>;
  waiting?: Record<string, boolean>;
  streams?: Record<string, string>;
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
  defaults_revision?: number;
  avatar_revision?: number;
  posts: Post[];
  more: boolean;
  revision: number;
  names_revision?: number;
};

export function RoomChat({
  openChat,
  group,
  label,
  refresh,
  update,
  libraryRequest,
  memberRequest,
  instances,
  onGroup,
}: {
  group: RoomGroup;
  label: (id: string) => string;
  refresh: () => Promise<void>;
  update: (v: RoomGroup) => void;
  libraryRequest: number;
  memberRequest: number;
  instances: MemberInfo[];
  onGroup: () => void;
  openChat: (id: string) => Promise<void>;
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
  const [expanded, setExpanded] = useState<Record<string, string | undefined>>(
    {},
  );
  const [pinned, setPinned] = useState(true);
  const [wide, setWide] = useState(
    () => matchMedia("(min-width: 1180px)").matches,
  );
  const priorMembers = useRef(memberRequest);
  useEffect(() => {
    const query = matchMedia("(min-width: 1180px)");
    const resize = () => setWide(query.matches);
    query.addEventListener("change", resize);
    return () => query.removeEventListener("change", resize);
  }, []);
  useEffect(() => {
    if (priorMembers.current === memberRequest) return;
    priorMembers.current = memberRequest;
    if (wide) setPinned((v) => !v);
    else setAsk(true);
  }, [memberRequest, wide]);
  const live = useRef(false),
    follow = useRef(true),
    older = useRef(false),
    pane = useRef<HTMLDivElement>(null),
    input = useRef<HTMLTextAreaElement>(null),
    priorLibrary = useRef(libraryRequest);
  const key = useRef<{ signature: string; id: string } | null>(null),
    anchor = useRef<{ height: number; top: number } | null>(null);
  const unknown: string[] = [];
  const [share, setShare] = useState<string[]>([]);
  const [historyFor, setHistoryFor] = useState<string[]>([]);
  const [allHistory, setAllHistory] = useState<string[]>([]);
  const [briefFor, setBriefFor] = useState<string[]>([]);
  const [onlyRoom, setOnlyRoom] = useState(false);
  const [network, setNetwork] = useState<boolean>();
  const [remember, setRemember] = useState(true);
  const autoSearch = network ?? !group.defaults?.search_off;
  const streaming = useRef(false);
  const available = [
    ...(group.members ?? []),
    ...(group.assistants ?? [])
      .filter((a) => !a.paused && group.self === group.owner)
      .map((a) => a.id),
  ];
  const typed: { id: string; start: number; end: number }[] = roomMentions(
    draft,
    available,
    label,
    unknown,
  );
  const direct = [...new Set([...picked, ...typed.map((m) => m.id)])];
  const fallback = group.defaults?.member;
  const useDefault =
    !!fallback &&
    !onlyRoom &&
    !direct.length &&
    !unknown.length &&
    available.includes(fallback);
  const targets = useDefault ? [fallback] : direct;
  const assistants = (group.assistants ?? []).filter((a) =>
    targets.includes(a.id),
  );
  const native = targets.filter((id) => group.members?.includes(id));
  useEffect(() => {
    if (!native.length) setTools(false);
  }, [native.length]);
  const revisionKey =
    group.revision +
    ":" +
    (group.names_revision ?? 0) +
    ":" +
    (group.defaults?.revision ?? 0);
  const canSearch = assistants.some((a) => !a.options?.search_off);
  const consentKey =
    "room-grant:v3:" +
    JSON.stringify([
      group.group_id,
      group.self,
      revisionKey,
      targets,
      assistants.map((a) => [
        a.id,
        group.grant_scopes?.[a.id],
        a.kind,
        a.options?.history,
        a.options?.history_off,
        a.options?.model,
      ]),
      autoSearch,
    ]);
  const [detailed, setDetailed] = useState(false);
  const mode = group.defaults?.context;
  const [library, setLibrary] = useState(false);
  const [output, setOutput] = useState<boolean>();
  const [imageMode, setImageMode] = useState<boolean>();
  const canDraw = assistants.some(
    (a) => a.kind === "agy" || a.kind === "codex",
  );
  const [fileName, setFileName] = useState("");
  const [previous, setPrevious] = useState("");
  const writing =
    output ??
    (targets.length === 1 &&
      /(整理|写|生成|保存|汇总)(成|为|一份|到|进|到共享)?(文档|资料库|共享资料|报告|Markdown)/iu.test(
        draft,
      ));
  const doc = writing
    ? { name: documentName(fileName || draft), previous: previous || undefined }
    : undefined;
  const drawing =
    canDraw &&
    !writing &&
    !library &&
    (imageMode ??
      (!/(提示词|prompt|不要生图|不需要画)/iu.test(draft) &&
        /(生图|画一?张|画一?幅|帮我画|绘制.{0,12}(图|画)|(?:生成|制作|设计).{0,20}(图片|插画|头像|海报|壁纸|图像|张图|封面)|\b(?:draw|generate (?:an? )?image|create (?:an? )?image)\b)/iu.test(
          draft,
        )));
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
          (res.defaults_revision ?? 0) !== (group.defaults?.revision ?? 0) ||
          (res.avatar_revision ?? 0) !== (group.avatar_revision ?? 0) ||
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
          streaming.current = res.posts.some((p) =>
            Object.values(p.progress ?? {}).includes("running"),
          );
          const merged = new Map(old.map((x) => [x.id, x]));
          for (const p of res.posts) merged.set(p.id, p);
          return merged.size === old.length &&
            !res.posts.some((p) => p.recipients?.length)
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
    [
      path,
      group.revision,
      group.names_revision,
      group.avatar_revision,
      group.defaults?.revision,
      refresh,
    ],
  );
  useEffect(() => {
    live.current = true;
    let active = true,
      timer: ReturnType<typeof setTimeout>;
    const poll = async () => {
      if (!document.hidden) await read();
      if (active) timer = setTimeout(poll, streaming.current ? 750 : 2500);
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
  const [review, setReview] = useState(false);
  const retryAssistant = (post: Post, id: string) => {
    let text = post.text;
    for (const m of roomMentions(text, available, label).reverse())
      text = text.slice(0, m.start) + text.slice(m.end);
    key.current = null;
    setDraft(text.trim());
    setImageMode(post.recipients?.find((r) => r.id === id)?.generate_image);
    setTargets([id]);
    setTools(false);
    setShare([]);
    setRevision(revisionKey);
    input.current?.focus();
  };
  const send = async (confirmed = false) => {
    if (blocked || changed || (!draft.trim() && !source)) return;
    if (
      group.reply_enabled === false &&
      group.self &&
      native.includes(group.self)
    ) {
      setError("本 Core 未接收点名，请先开启回复或移除本次点名。");
      return;
    }
    if (
      targets.some((id) => !available.includes(id)) ||
      (assistants.length && targets.length > 15)
    ) {
      setError("请核对成员，包含外部助手时最多点名 15 位。");
      return;
    }
    if (
      writing &&
      (targets.length !== 1 ||
        (previous && (source?.id !== previous || (native.length && !useTools))))
    ) {
      setError("请选定一位整理者；更新资料时需允许查阅原文。");
      return;
    }
    if (
      confirmed &&
      writing &&
      previous &&
      assistants.some((a) => !share.includes(a.id))
    ) {
      setError("更新资料需要授权整理者读取原文。");
      return;
    }
    let saved: { history: string[]; shared: string[]; brief: string[] } | null =
      null;
    if (
      !drawing &&
      assistants.length &&
      !source &&
      !detailed &&
      !unknown.length &&
      !library
    ) {
      try {
        const value = JSON.parse(localStorage.getItem(consentKey) ?? "null");
        if (
          value?.mode === (mode || "legacy") &&
          Array.isArray(value?.history) &&
          Array.isArray(value?.shared) &&
          Array.isArray(value?.brief)
        )
          saved = value;
      } catch {
        /* No session storage: ask every time. */
      }
    }
    if (
      ((assistants.length && !saved) ||
        unknown.length ||
        (source && native.length && !useTools)) &&
      !confirmed
    ) {
      setShare([]);
      setHistoryFor(
        assistants
          .filter((a) => mode !== "single" && !a.options?.history_off)
          .map((a) => a.id),
      );
      setRemember(true);
      setBriefFor(
        assistants
          .filter((a) => !a.options?.history_off && !a.options?.history)
          .map((a) => a.id),
      );
      setAllHistory(
        mode === "shared"
          ? assistants.filter((a) => !a.options?.history_off).map((a) => a.id)
          : [],
      );
      setReview(true);
      return;
    }
    setReview(false);
    const text = draft.trim(),
      recipients = native,
      external = assistants.map((a) => ({
        id: a.id,
        grant_scope: group.grant_scopes?.[a.id],
        share: !!source && !!a.materials && share.includes(a.id),
        history:
          !a.options?.history_off &&
          mode !== "single" &&
          (confirmed ? historyFor : saved?.history || []).includes(a.id),
        brief:
          !a.options?.history_off &&
          mode !== "single" &&
          (confirmed
            ? historyFor.includes(a.id) && briefFor.includes(a.id)
            : !!saved?.history.includes(a.id) && saved.brief.includes(a.id)),
        all_history:
          mode !== "single" &&
          mode !== "private" &&
          (confirmed
            ? historyFor.includes(a.id) && allHistory.includes(a.id)
            : !!saved?.shared.includes(a.id)),
        library: library && !!a.materials,
        generate_image: drawing && (a.kind === "codex" || a.kind === "agy"),
        native_search: !drawing && !a.options?.search_off && autoSearch,
      })),
      tools = useTools && native.length > 0;
    const signature = JSON.stringify([
      group.group_id,
      group.revision,
      text,
      recipients,
      external,
      doc,
      library,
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
        ...(external.length
          ? { recipients: external, confirmed: confirmed || !!saved }
          : {}),
        use_tools: tools,
        library: library && tools,
        document: doc,
        ...(source?.id
          ? { material_id: source.id }
          : source
            ? { upload: { name: source.name, text: source.text } }
            : {}),
      });
      if (!live.current) return;
      key.current = null;
      if (
        confirmed &&
        !drawing &&
        assistants.length &&
        !source &&
        !unknown.length &&
        !library
      ) {
        try {
          if (remember)
            localStorage.setItem(
              consentKey,
              JSON.stringify({
                mode: mode || "legacy",
                history: historyFor,
                brief: briefFor.filter((id) => historyFor.includes(id)),
                shared:
                  mode === "shared"
                    ? allHistory.filter((id) => historyFor.includes(id))
                    : [],
              }),
            );
          else localStorage.removeItem(consentKey);
        } catch {
          /* Ignore blocked storage. */
        }
      }
      setDraft("");
      setImageMode(undefined);
      setLibrary(false);
      setFileName("");
      setPrevious("");
      setOutput(undefined);
      setDetailed(false);
      setOnlyRoom(false);
      setNetwork(undefined);
      setAllHistory([]);
      setBriefFor([]);
      setShare([]);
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
    setOnlyRoom(false);
    if (useDefault && id === fallback) {
      setOnlyRoom(true);
      return;
    }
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
  const roster = {
    update,
    group,
    instances,
    label,
    targets,
    toggle,
    onGroup,
    disabled: blocked,
  };
  return (
    <div className="room-split">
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
                <h2>向成员提问</h2>
                <Button
                  variant="outline"
                  disabled={blocked}
                  onClick={() => setAsk(true)}
                >
                  <AtSign />
                  选择回复成员
                </Button>
              </div>
            )}
            <ol className="room-transcript" aria-label="房间消息">
              {posts.map((p) => {
                const me = p.kind !== "agent" && p.owner === group.self;
                const key = [group.group_id, group.revision, p.id].join(":");
                const full = group.paused ? undefined : expanded[key];
                const hosts = p.used_tools?.includes("native_search")
                  ? referenceHosts(p.text)
                  : "";
                return (
                  <li key={p.id} className={me ? "room-me" : "room-them"}>
                    {!me && (
                      <MemberMark
                        id={p.assistant?.id ?? p.owner}
                        name={p.assistant?.name ?? label(p.owner)}
                        room={group}
                        host={
                          p.assistant
                            ? {
                                core_id: p.assistant.id,
                                avatar_id: p.assistant.avatar,
                              }
                            : instances.find((i) => i.core_id === p.owner)
                        }
                      />
                    )}
                    <div className="room-turn">
                      <div className="room-byline">
                        <strong title={p.owner}>
                          {me
                            ? "你"
                            : p.kind === "agent"
                              ? (p.assistant?.name ?? label(p.owner))
                              : "管理员 · " + label(p.owner)}
                        </strong>
                        {p.assistant && (
                          <span>{providers[p.assistant.kind]}</span>
                        )}
                        {p.recipients?.map((r) => (
                          <span key={r.id}>
                            @{label(r.id)}
                            {r.generate_image ? " · 生图" : ""}
                            {r.share ? " · 含资料" : ""}
                          </span>
                        ))}
                        {p.targets?.map((id) => (
                          <span key={id} title={id}>
                            @{label(id)}
                          </span>
                        ))}
                      </div>
                      {p.assistant && p.parent && (
                        <div className="assistant-ref">
                          回复：
                          {posts
                            .find((x) => x.id === p.parent)
                            ?.text.slice(0, 75) || "原帖"}
                        </div>
                      )}
                      {p.context_usage && (
                        <details className="room-context-info">
                          <summary>
                            {p.context_usage.mode === "single"
                              ? "仅本条"
                              : (p.context_usage.mode === "shared"
                                  ? "共享房间"
                                  : "独立往来") +
                                " · " +
                                p.context_usage.count +
                                " 条"}
                            {p.context_usage.trimmed ? " · 已裁剪" : ""}
                          </summary>
                          历史 {(p.context_usage.bytes / 1024).toFixed(1)} KiB ·
                          资料 {p.context_usage.materials ?? 0} 份 · 阶段摘录{" "}
                          {p.context_usage.summarized ?? 0} 条
                          {!!p.context_usage.brief &&
                            " · 早期摘要 " + p.context_usage.brief + " 条"}
                        </details>
                      )}
                      {p.image ? (
                        <RoomImage
                          key={key + ":" + group.paused}
                          group={group}
                          id={p.id}
                          info={p.image}
                          author={p.assistant?.name ?? label(p.owner)}
                        />
                      ) : (
                        p.text && (
                          <div className="room-message-body">
                            {p.kind === "agent" ? (
                              <RoomAnswer post={p} full={full} />
                            ) : (
                              <p>{p.text}</p>
                            )}
                          </div>
                        )
                      )}
                      {p.material && (
                        <button
                          className="room-file"
                          title="查看共享资料"
                          onClick={() => setPicker({ ref: p.material })}
                        >
                          <FileText />
                          <span>
                            {p.material.name}
                            {p.material.version
                              ? " · v" + p.material.version
                              : ""}
                          </span>
                          <small>
                            {Math.max(1, Math.ceil(p.material.bytes / 1024))}{" "}
                            KiB
                          </small>
                        </button>
                      )}
                      {p.recipients?.map((r) => {
                        const state = p.progress?.[r.id];
                        const waiting = p.waiting?.[r.id];
                        const overdue = p.overdue?.[r.id];
                        const progress = p.search?.[r.id];
                        if (!state || (state === "sent" && !progress))
                          return null;
                        return (
                          <div className="assistant-progress" key={r.id}>
                            {state === "running" && (waiting || overdue) ? (
                              <span className="assistant-overdue" role="status">
                                <Clock size={14} aria-hidden="true" />
                                {label(r.id)} · {overdue && "已超时，"}
                                {waiting ? "等待助手响应" : "仍在运行"}
                              </span>
                            ) : (
                              <span>
                                {label(r.id)} ·{" "}
                                {r.generate_image && state === "running"
                                  ? "正在生成图片"
                                  : (reviewState[state] ?? "状态未知")}
                              </span>
                            )}
                            {progress && (
                              <SearchProgress
                                key={key}
                                state={state}
                                name={label(r.id)}
                                refresh={async () => {
                                  follow.current = true;
                                  await read();
                                }}
                                group={group}
                                parent={p.id}
                                seat={r.id}
                                counts={progress}
                              />
                            )}
                            {["authorization_changed", "unavailable"].includes(
                              state,
                            ) && (
                              <RenewAssistant
                                group={group}
                                seat={r.id}
                                onRenewed={refresh}
                              />
                            )}
                            {["queued", "running"].includes(state) ? (
                              <button
                                type="button"
                                onClick={() =>
                                  void api("group-room/assistant-stop", {
                                    group_id: group.group_id,
                                    revision: group.revision,
                                    parent: p.id,
                                    seat: r.id,
                                  })
                                    .then(() => read())
                                    .catch((e) => setError(e.message))
                                }
                              >
                                停止
                              </button>
                            ) : (
                              state !== "posting" &&
                              state !== "sent" &&
                              available.includes(r.id) &&
                              !draft &&
                              !source &&
                              !direct.length && (
                                <button
                                  type="button"
                                  onClick={() => retryAssistant(p, r.id)}
                                >
                                  重新询问
                                </button>
                              )
                            )}
                            {p.streams?.[r.id] && (
                              <p className="assistant-stream">
                                {p.streams[r.id]}
                              </p>
                            )}
                          </div>
                        );
                      })}
                      {p.text && !p.image && (
                        <RoomMessageActions
                          key={key}
                          group={group}
                          post={p}
                          author={
                            p.assistant?.name || (me ? "我" : label(p.owner))
                          }
                          full={full}
                          change={(v) => {
                            follow.current = false;
                            setExpanded((prev) => ({ ...prev, [key]: v }));
                          }}
                          openChat={openChat}
                          refresh={async () => {
                            await read();
                          }}
                        >
                          {!!p.used_tools?.length && (
                            <div className="room-trace" aria-label="已使用工具">
                              {p.used_tools.map((n) => (
                                <span key={n}>
                                  {n === "native_search" ? (
                                    <Globe />
                                  ) : n === "room_search" ? (
                                    <Search />
                                  ) : (
                                    <FileText />
                                  )}
                                  {n === "native_search"
                                    ? "已联网搜索"
                                    : n === "room_library"
                                      ? "已查资料库"
                                      : n === "room_search"
                                        ? "已搜索房间"
                                        : "已读取资料"}
                                </span>
                              ))}
                              {hosts && <small title={hosts}>{hosts}</small>}
                            </div>
                          )}
                        </RoomMessageActions>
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
                    setTargets((v) => v.filter((id) => available.includes(id)));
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
              {writing && (
                <label className="flex items-center gap-2 px-2 text-sm text-primary">
                  <FilePlus2 size={16} />
                  {previous ? "更新" : "新建"}
                  <input
                    className="min-w-0 flex-1 border-b border-border px-1 py-2"
                    aria-label="生成文档名称"
                    value={fileName}
                    placeholder={doc?.name}
                    maxLength={36}
                    onChange={(e) => setFileName(e.target.value)}
                  />
                  <button
                    type="button"
                    aria-label="取消生成文档"
                    onClick={() => {
                      setOutput(false);
                      setPrevious("");
                    }}
                  >
                    <X size={16} />
                  </button>
                </label>
              )}
              {(source || direct.length > 0) && (
                <div className="room-selected">
                  {source && (
                    <button
                      type="button"
                      disabled={blocked}
                      title="移除资料"
                      aria-label={"移除资料 " + source.name}
                      onClick={() => {
                        setSource(undefined);
                        setPrevious("");
                        setOutput(undefined);
                      }}
                    >
                      <Paperclip />
                      {source.name}
                      <X />
                    </button>
                  )}
                  {direct.map((id) => (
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
              {/(^|\s)[@＠]$/u.test(draft) && (
                <div className="room-selected" aria-label="点名候选">
                  {available
                    .filter((id) => !direct.includes(id))
                    .slice(0, 5)
                    .map((id) => (
                      <button
                        key={id}
                        type="button"
                        disabled={blocked}
                        title={id}
                        onClick={() => {
                          setDraft(draft.slice(0, -1));
                          toggle(id);
                          input.current?.focus();
                        }}
                      >
                        @{label(id)}
                      </button>
                    ))}
                </div>
              )}
              <textarea
                ref={input}
                aria-label="房间发言"
                disabled={blocked}
                value={draft}
                rows={2}
                placeholder={
                  group.paused
                    ? "讨论已暂停"
                    : targets.length
                      ? "想请他们核对什么？"
                      : "发消息，或 @ 成员提问…"
                }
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
                {canDraw && (
                  <Button
                    type="button"
                    variant="ghost"
                    aria-label="生成图片"
                    title="生成图片"
                    disabled={blocked || writing || library}
                    aria-pressed={drawing}
                    onClick={() => {
                      mark();
                      setImageMode(!drawing);
                      input.current?.focus();
                    }}
                  >
                    <ImagePlus />
                  </Button>
                )}
                {(native.length > 0 || assistants.some((a) => a.materials)) && (
                  <Button
                    type="button"
                    variant="ghost"
                    aria-pressed={library}
                    disabled={blocked || drawing}
                    aria-label="本轮查资料库"
                    title="本轮允许查阅资料库"
                    onClick={() => {
                      mark();
                      setLibrary(!library);
                      if (!library && native.length) setTools(true);
                    }}
                  >
                    <BookOpen />
                  </Button>
                )}
                <Button
                  type="button"
                  variant="ghost"
                  aria-pressed={writing}
                  disabled={
                    blocked || drawing || (targets.length !== 1 && !writing)
                  }
                  aria-label="生成文档"
                  title="将本轮回复整理为 Markdown"
                  onClick={() => {
                    mark();
                    setOutput(!writing);
                    if (writing) setPrevious("");
                  }}
                >
                  <FilePlus2 />
                </Button>
                <Button
                  type="button"
                  variant="ghost"
                  aria-label="点名成员"
                  title="点名成员"
                  aria-expanded={ask}
                  disabled={blocked}
                  onClick={() => setAsk((v) => !v)}
                >
                  {targets.length === 1 ? (
                    <MemberMark
                      id={targets[0]}
                      name={label(targets[0])}
                      room={group}
                      host={instances.find((i) => i.core_id === targets[0])}
                    />
                  ) : (
                    <AtSign />
                  )}
                  <span className="recipient-text">
                    {targets.length === 1
                      ? label(targets[0])
                      : targets.length
                        ? targets.length + " 位成员"
                        : onlyRoom
                          ? "仅发到房间"
                          : "点名"}
                  </span>
                  <ChevronDown />
                </Button>
                {!!assistants.length && (
                  <>
                    <Button
                      type="button"
                      variant="ghost"
                      aria-label="助手原生搜索"
                      title="由助手决定是否联网检索"
                      aria-pressed={!drawing && autoSearch && canSearch}
                      disabled={blocked || !canSearch || drawing}
                      onClick={() => setNetwork(!autoSearch)}
                    >
                      <Globe />
                      <span>
                        {!drawing && autoSearch && canSearch
                          ? "自动联网"
                          : "不联网"}
                      </span>
                    </Button>
                    <Button
                      type="button"
                      variant="ghost"
                      aria-label="本轮外发设置"
                      title="发送前核对历史和资料范围"
                      disabled={blocked}
                      aria-pressed={detailed}
                      onClick={() => setDetailed(!detailed)}
                    >
                      <SlidersHorizontal />
                    </Button>
                  </>
                )}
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
                {!!native.length && (
                  <Button
                    type="button"
                    variant="ghost"
                    aria-label="本次允许查阅"
                    title="搜索房间记录、读取本条消息的资料"
                    aria-pressed={useTools && targets.length > 0}
                    disabled={blocked || !native.length}
                    onClick={() => {
                      mark();
                      setTools((v) => !v);
                      if (useTools) setLibrary(false);
                    }}
                  >
                    <SlidersHorizontal />
                    <span>本次允许查阅</span>
                    {useTools && targets.length > 0 && <Check />}
                  </Button>
                )}
                <Button
                  type="submit"
                  className="room-send"
                  disabled={blocked || changed || (!draft.trim() && !source)}
                >
                  {busy
                    ? "处理中"
                    : drawing
                      ? "生成图片"
                      : targets.length
                        ? "请 " + targets.length + " 位回复"
                        : "发到房间"}
                  <ArrowUp />
                </Button>
              </div>
            </form>
            <div className="room-footer">
              <small aria-live="polite">
                {group.paused
                  ? "讨论已暂停"
                  : "全房间可见 · " +
                    (!targets.length
                      ? "不调用模型"
                      : useTools
                        ? source
                          ? "可查房间和本条资料"
                          : "可搜索房间"
                        : source
                          ? "仅共享，未授权查阅"
                          : useDefault
                            ? "默认由 " + label(targets[0]) + " 回复"
                            : assistants.length
                              ? "本轮点名"
                              : "可能接力回复")}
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
                      ? (post.assistant?.name ?? label(post.owner))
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
                  label:
                    post.targets?.length || post.recipients?.length
                      ? "点名 " +
                        ((post.targets?.length ?? 0) +
                          (post.recipients?.length ?? 0)) +
                        " 位成员"
                      : post.kind === "agent"
                        ? post.assistant
                          ? providers[post.assistant.kind]
                          : "Core 回复"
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
                      <strong>
                        {post.assistant?.name ?? label(post.owner)}
                      </strong>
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
        {review && (
          <Dialog open onOpenChange={setReview}>
            <DialogContent>
              <DialogHeader>
                <DialogTitle>
                  {drawing
                    ? "确认生成图片"
                    : assistants.length
                      ? "确认发送给外部助手"
                      : unknown.length
                        ? "有未识别的点名"
                        : "本次允许查阅资料吗？"}
                </DialogTitle>
                <DialogDescription className="break-all">
                  {unknown.length > 0 &&
                    "以下内容只作为文字发送：" +
                      unknown.map((n) => "@" + n).join("、") +
                      "。"}
                  {targets.length
                    ? "实际点名 " + targets.length + " 位。"
                    : "未选中成员，不会调用模型。"}
                  {source &&
                    !useTools &&
                    native.length > 0 &&
                    "全房间可见，原生 Core 未获准查阅资料。"}
                  {!!assistants.length &&
                    "将发送正文与下列已选内容，可能产生费用。回复对全房间可见。"}
                </DialogDescription>
              </DialogHeader>
              {!!assistants.length && (
                <div className="assistant-review">
                  <blockquote>{draft.trim() || "仅发送选中资料"}</blockquote>
                  {!drawing && !source && !unknown.length && !library && (
                    <label>
                      <input
                        type="checkbox"
                        checked={remember}
                        onChange={(e) => setRemember(e.target.checked)}
                      />
                      在此设备记住相同范围的授权
                    </label>
                  )}
                  {assistants.map((a) => (
                    <div key={a.id}>
                      <strong>
                        {a.name} · {providers[a.kind]}
                        {a.options?.model && " · " + a.options.model}
                        {drawing &&
                          (a.kind === "codex" || a.kind === "agy") &&
                          " · 生图 1 张"}
                      </strong>
                      {library && a.materials && (
                        <small>
                          本轮允许检索并读取房间资料，可能多次调用模型。
                        </small>
                      )}
                      {mode !== "single" && !a.options?.history_off && (
                        <label>
                          <input
                            type="checkbox"
                            checked={historyFor.includes(a.id)}
                            onChange={(e) =>
                              setHistoryFor(
                                e.target.checked
                                  ? [...historyFor, a.id]
                                  : historyFor.filter((id) => id !== a.id),
                              )
                            }
                          />
                          最近 {a.options?.history || 50} 条
                          {allHistory.includes(a.id)
                            ? "房间记录"
                            : "本助手往来"}
                        </label>
                      )}
                      {mode !== "single" && historyFor.includes(a.id) && (
                        <label>
                          <input
                            type="checkbox"
                            checked={briefFor.includes(a.id)}
                            onChange={(e) =>
                              setBriefFor(
                                e.target.checked
                                  ? [...briefFor, a.id]
                                  : briefFor.filter((id) => id !== a.id),
                              )
                            }
                          />
                          包含早期讨论摘要
                        </label>
                      )}
                      {mode !== "single" &&
                        mode !== "private" &&
                        historyFor.includes(a.id) && (
                          <label>
                            <input
                              type="checkbox"
                              checked={allHistory.includes(a.id)}
                              onChange={(e) =>
                                setAllHistory(
                                  e.target.checked
                                    ? [...allHistory, a.id]
                                    : allHistory.filter((id) => id !== a.id),
                                )
                              }
                            />
                            包含其他成员发言和资料摘录
                          </label>
                        )}
                      {!drawing && !a.options?.search_off && autoSearch && (
                        <small>
                          允许助手原生搜索{a.kind === "agy" ? "（试验）" : ""}
                        </small>
                      )}
                      {source && a.materials ? (
                        <label>
                          <input
                            type="checkbox"
                            checked={share.includes(a.id)}
                            onChange={(e) =>
                              setShare(
                                e.target.checked
                                  ? [...share, a.id]
                                  : share.filter((id) => id !== a.id),
                              )
                            }
                          />
                          同时发送 {source.name}
                        </label>
                      ) : (
                        <span>不附资料</span>
                      )}
                    </div>
                  ))}
                </div>
              )}
              <div className="group-actions">
                {unknown.length > 0 && (
                  <Button
                    onClick={() => {
                      setReview(false);
                      setAsk(true);
                    }}
                  >
                    重新选人
                  </Button>
                )}
                {source && !useTools && native.length > 0 && (
                  <Button
                    disabled={blocked || changed}
                    onClick={() => {
                      setReview(false);
                      setTools(true);
                    }}
                  >
                    允许查阅并返回
                  </Button>
                )}
                <Button
                  variant="outline"
                  disabled={
                    blocked ||
                    changed ||
                    (!draft.trim() &&
                      assistants.some((a) => !share.includes(a.id)))
                  }
                  onClick={() => void send(true)}
                >
                  {drawing
                    ? "确认生图"
                    : assistants.length
                      ? "确认发送"
                      : unknown.length
                        ? "保留文字并发送"
                        : "仅共享并发送"}
                </Button>
              </div>
            </DialogContent>
          </Dialog>
        )}
        {ask && (
          <Dialog open onOpenChange={setAsk}>
            <DialogContent className="room-members-dialog">
              <DialogHeader>
                <DialogTitle>点名成员</DialogTitle>
                <DialogDescription>
                  消息全房间可见，点名邀请回复，可能产生后续模型调用。
                </DialogDescription>
              </DialogHeader>
              <div className="group-actions">
                <Button
                  variant="outline"
                  disabled={blocked || !!typed.length}
                  onClick={() => {
                    setTargets([]);
                    setOnlyRoom(true);
                    setAsk(false);
                  }}
                >
                  仅发到房间
                </Button>
                {fallback && (
                  <Button
                    variant="ghost"
                    disabled={blocked || !!typed.length}
                    onClick={() => {
                      setTargets([]);
                      setOnlyRoom(false);
                      setAsk(false);
                    }}
                  >
                    恢复默认
                  </Button>
                )}
              </div>
              <RoomMembers {...roster} compact close={() => setAsk(false)} />
            </DialogContent>
          </Dialog>
        )}
        {picker && (
          <RoomMaterials
            revise={(v) => {
              setSource(v);
              setPrevious(v.id || "");
              setFileName(v.name);
              setOutput(true);
              setTools(!!native.length);
              mark();
              input.current?.focus();
            }}
            groupID={group.group_id!}
            initial={picker.ref}
            close={() => setPicker(false)}
            choose={(v) => {
              mark();
              setSource(v);
              setPrevious("");
              input.current?.focus();
            }}
          />
        )}
      </div>
      {wide && pinned && (
        <aside aria-label="房间成员">
          <RoomMembers
            {...roster}
            compact={false}
            close={() => setPinned(false)}
          />
        </aside>
      )}
    </div>
  );
}
