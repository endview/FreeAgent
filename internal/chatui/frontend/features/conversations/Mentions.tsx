import {
  useState,
  useEffect,
  useRef,
  type RefObject,
  type KeyboardEvent,
  type ChangeEvent,
} from "react";
import { X, Square, UsersRound, ArrowRight, Workflow } from "lucide-react";
import { api } from "@/lib/api/client";
import { report } from "@/lib/store/runtime";
import { mentionTags, type MentionTag } from "@/lib/drafts";
import type { MemberReply, Turn } from "@/lib/api/types";
import { MemberMark } from "../instances/Avatar";
import "./mentions.css";

type Entry = {
  id: string;
  name: string;
  avatar?: string;
  model: string;
  reason?: string;
  files: boolean;
  history?: string;
 image?:boolean;
  recent?: boolean;
  tools?: string[];
};
type Directory = { members: Entry[]; revision: number };
import { splitMentions, editTags } from "@/lib/mention-parts";
export async function suggestMentions(chat: string, prompt: string) {
  if (!/^请?让[^@]{1,160}[，,；;。\n]\s*请?让[^@]{1,160}$/u.test(prompt))
    return;
  const d = await api<(Directory & { tasks: string[] }) | null>(
    "chats/" + chat + "/mentions",
    { action: "suggest", prompt },
  );
  if (!d) return;
  const tags: MentionTag[] = [];
  let text = "";
  d.members.forEach((m, i) => {
    tags.push({
      start: text.length,
      id: m.id,
      name: m.name,
      model: m.model,
      revision: d.revision,
    });
    text += "@" + m.name + " " + d.tasks[i] + " ";
  });
  return { text, tags };
}

export function useMentions(
  chat: string,
  draft: string,
  input: RefObject<HTMLTextAreaElement | null>,
  change: (s: string, tags?: MentionTag[]) => void,
) {
  const tags = mentionTags(chat);
  const [query, show] = useState<{ start: number; end: number }>();
  const [directory, set] = useState<Directory>();
  const [error, fail] = useState("");
  const [planning, setPlanning] = useState(false);
  const [leader, setLeader] = useState(false);
  const [automatic, auto] = useState(false);
  const [original, restore] = useState("");
  useEffect(() => {
    auto(false);
    setLeader(false);
    restore("");
  }, [chat]);
  const [active, focus] = useState(0);
  const serial = useRef(0);
  const root = useRef<HTMLDivElement>(null);
  const composing = useRef(false);
  const pasted = useRef(false);
  useEffect(() => {
    serial.current++;
    show(undefined);
    set(undefined);
  }, [chat]);
  const term = query
    ? draft.slice(query.start + 1, query.end).toLowerCase()
    : "";
  useEffect(() => {
    if (!tags.length) auto(false);
  }, [tags.length]);
  const entries =
    directory?.members.filter((m) =>
      (m.name + " " + m.model).toLowerCase().includes(term),
    ) || [];
  const choices = entries.filter(
    (m) => !m.reason && !tags.some((t) => t.id === m.id),
  );
  const current = choices[active] || choices[0];
  const plan = splitMentions(draft, tags);
  const [, rerender] = useState(0);
  function updateTag(id: string, patch: Partial<MentionTag>) {
    change(
      draft,
      tags.map((t) => (t.id === id ? { ...t, ...patch } : t)),
    );
    rerender((v) => v + 1);
  }
  async function share(tag: MentionTag) {
    if (!chat) return;
    if (
      !tag.history &&
      !window.confirm(
        "允许 " +
          tag.name +
          " 读取本对话中可见的文字历史？不含附件、工具记录和私人记忆。",
      )
    )
      return;
    try {
      const { history } = await api<{ history: string }>(
        "chats/" + chat + "/mentions",
        {
          action: tag.history ? "history.revoke" : "history.allow",
          target: tag.id,
          revision: tag.revision,
        },
      );
      const saved = mentionTags(chat);
      if (saved === tags) updateTag(tag.id, { history });
    } catch (e) {
      report(e);
    }
  }
  useEffect(() => {
    if (!query) return;
    const close = (e: PointerEvent) => {
      if (
        !root.current?.parentElement?.contains(e.target as Node) &&
        input.current !== e.target &&
        !(e.target as HTMLElement).closest("[role=dialog]")
      )
        show(undefined);
    };
    document.addEventListener("pointerdown", close);
    return () => document.removeEventListener("pointerdown", close);
  }, [query, input]);
  useEffect(() => {
    root.current
      ?.querySelector("[aria-selected=true]")
      ?.scrollIntoView({ block: "nearest" });
  }, [active, term]);

  function open(start: number, end: number) {
    show({ start, end });
    focus(0);
    fail("");
    set(undefined);
    const ticket = ++serial.current;
    api<Directory>("chats/" + (chat || "new") + "/mentions", {
      action: "directory",
    })
      .then((d) => {
        if (serial.current === ticket) set(d);
      })
      .catch(() => {
        if (serial.current === ticket) fail("当前对话无法读取成员");
      });
  }
  function onChange(e: ChangeEvent<HTMLTextAreaElement>) {
    const { value, selectionStart: end } = e.currentTarget;
    const paste =
      pasted.current ||
      (e.nativeEvent as InputEvent).inputType === "insertFromPaste";
    pasted.current = false;
    const next = editTags(tags, draft, value, end);
    change(value, next);
    const prefix = value.slice(0, end);
    if (
      !paste &&
      !composing.current &&
      prefix.endsWith("@") &&
      /(?:^|[\s，。；：])@$/.test(prefix) &&
      !/^`{3}/m.test(prefix.split("\n").at(-1) || "") &&
      prefix.split("`").length % 2 === 1
    )
      open(end - 1, end);
    else if (
      !paste &&
      query &&
      value[query.start] === "@" &&
      end > query.start &&
      !/\s/.test(value.slice(query.start + 1, end))
    ) {
      show({ ...query, end });
      focus(0);
    } else show(undefined);
  }
  function splice(start: number, end: number, entry?: Entry) {
    const text = entry ? "@" + entry.name + " " : "";
    const next = draft.slice(0, start) + text + draft.slice(end);
    const selected = tags
      .filter((t) => t.start < start || t.start >= end)
      .map((t) =>
        t.start < start
          ? t
          : { ...t, start: t.start + text.length - (end - start) },
      );
    if (entry && directory)
      selected.push({
        id: entry.id,
        name: entry.name,
        model: entry.model,
        history: entry.history,canImage:entry.image,nativeSearch:entry.tools?.includes("native_search"),
        start,
        revision: directory.revision,
      });
    change(
      next,
      selected.sort((a, b) => a.start - b.start),
    );
    show(undefined);
    requestAnimationFrame(() => {
      input.current?.focus();
      input.current?.setSelectionRange(
        start + text.length,
        start + text.length,
      );
    });
  }
  function key(e: KeyboardEvent<HTMLTextAreaElement>) {
    if (e.nativeEvent.isComposing || e.keyCode === 229 || composing.current)
      return true;
    if (query) {
      if (e.key === "Escape") {
        e.preventDefault();
        show(undefined);
        return true;
      }
      if (e.key === "ArrowDown" || e.key === "ArrowUp") {
        e.preventDefault();
        if (choices.length)
          focus(
            (active + (e.key === "ArrowDown" ? 1 : -1) + choices.length) %
              choices.length,
          );
        return true;
      }
      if (e.key === "Enter" && !e.shiftKey) {
        e.preventDefault();
        if (current) splice(query.start, query.end, current);
        return true;
      }
      if (
        !["Shift", "Control", "Alt", "Meta"].includes(e.key) &&
        e.key.length > 1 &&
        e.key !== "Backspace"
      )
        show(undefined);
    }
    const { selectionStart: start, selectionEnd: end } = e.currentTarget;
    if (start === end && (e.key === "Backspace" || e.key === "Delete")) {
      const t = tags.find((t) => {
        const stop = t.start + t.name.length + 1;
        return e.key === "Delete"
          ? start >= t.start && start < stop
          : start > t.start &&
              (start <= stop || (start === stop + 1 && draft[stop] === " "));
      });
      if (t) {
        e.preventDefault();
        splice(t.start, Math.max(start, t.start + 1 + t.name.length));
        return true;
      }
    }
    return false;
  }
  async function propose() {
    if (!query || planning) return;
    const prompt = (
      draft.slice(0, query.start) + draft.slice(query.end)
    ).trim();
    if (!prompt) {
      fail("请先输入任务目标，再输入 @");
      return;
    }
    const ticket = serial.current;
    setPlanning(true);
    try {
      const response = await api<
        Directory & { tasks: string[]; after: Record<string, string> }
      >("chats/" + chat + "/mentions", { action: "propose", leader, prompt });
      if (ticket !== serial.current || input.current?.value !== draft) return;
      const picked: MentionTag[] = [];
      let text = prompt + "\n";
      response.members.forEach((m, i) => {
        picked.push({
          id: m.id,
          name: m.name,
          start: text.length,
          model: m.model,
          revision: response.revision,
          after: response.after[m.id],
        });
        text += "@" + m.name + " " + response.tasks[i] + "\n";
      });
      restore(prompt);
      auto(true);
      show(undefined);
      change(text, picked);
    } catch (e) {
      report(e);
    } finally {
      setPlanning(false);
    }
  }
  const menu = query ? (
    <div ref={root} className="mention-picker">
      <header>
        选择成员
        <button
          type="button"
          aria-label="关闭成员列表"
          onClick={() => show(undefined)}
        >
          <X size={16} />
        </button>
      </header>
      <div id="mention-options" role="listbox" aria-label="成员">
        {entries.map((m) => (
          <button
            key={m.id}
            id={"member-" + m.id}
            type="button"
            role="option"
            aria-selected={current?.id === m.id}
            disabled={!choices.includes(m)}
            onMouseDown={(e) => e.preventDefault()}
            onClick={() => splice(query.start, query.end, m)}
          >
            <MemberMark
              id={m.id}
              name={m.name}
              host={{ core_id: m.id, avatar_id: m.avatar }}
            />
            <span>
              <strong>
                {m.name}
                {m.recent ? " · 最近" : ""}
              </strong>
              <small>{m.model}</small>
            </span>
            <small>
              {m.reason ||
                (!choices.includes(m)
                  ? "已选择"
                  : m.id.startsWith("cli_")
                    ? m.history
                      ? "外部 · 含历史"
                      : "外部 · 仅本次"
                    : m.tools?.length
                      ? m.tools.length + " 项工具"
                      : m.files
                        ? "只读文件"
                        : "内置")}
            </small>
          </button>
        ))}
        {!entries.length && (
          <p role="status">
            {error || (directory ? "没有匹配的成员" : "正在读取成员…")}
          </p>
        )}
      </div>
      {chat && !tags.length && (
        <div className="mention-plan-actions">
          <button
            type="button"
            onClick={() => void propose()}
            disabled={planning}
          >
            <Workflow size={15} />
            {planning ? "拟定中…" : "自动分工"}
          </button>
          <label>
            <input
              type="checkbox"
              checked={leader}
              onChange={(e) => setLeader(e.target.checked)}
            />
            负责人模式
          </label>
        </div>
      )}
      {error && entries.length > 0 && <p role="alert">{error}</p>}
    </div>
  ) : null;

  const preview = tags.length > 0 && (
    <div className="mention-plan">
      {automatic && (
        <div>
          <strong>待确认分工 · {tags.length} 人</strong>
          <button
            type="button"
            onClick={() => {
              change(original);
              auto(false);
            }}
          >
            撤回草案
          </button>
        </div>
      )}
      {tags.length > 1 && plan.background && (
        <small>共同背景：{plan.background}</small>
      )}
      {tags.map((tag, i) => (
        <div key={tag.id}>
          <button
            type="button"
            title={"移除 " + tag.name}
            onClick={() => splice(tag.start, tag.start + 1 + tag.name.length)}
          >
            <strong>{tag.name}</strong>
            <X size={12} />
          </button>
          <ArrowRight size={14} />
          <span>{plan.preview[i].text || "待填写任务"}</span>
          {i > 0 && !tag.id.startsWith("cli_") && (
            <select
              aria-label={tag.name + " 的执行顺序"}
              value={tag.after || ""}
              onChange={(e) => updateTag(tag.id, { after: e.target.value })}
            >
              <option value="">并行</option>
              {tags.slice(0, i).map((prev) => (
                <option key={prev.id} value={prev.id}>
                  等 {prev.name}
                </option>
              ))}
            </select>
          )}
          {chat && tag.id.startsWith("cli_") && (
            <button type="button" onClick={() => void share(tag)}>
              {tag.history ? "撤销历史共享" : "共享历史"}
            </button>
          )}
          {tag.canImage&&<label><input type="checkbox" checked={!!tag.image} onChange={e=>updateTag(tag.id,{image:e.target.checked})}/>生图</label>}
          <small>{tag.model}</small>
        </div>
      ))}
    </div>
  );
  return {
    tags,
    plan,
    preview,
    menu,
    key,
    trigger: open,
    open: !!query,
    active: current?.id,
    close: () => show(undefined),
    events: {
      onChange,
      onPaste: () => {
        pasted.current = true;
      },
      onCompositionStart: () => {
        composing.current = true;
      },
      onCompositionEnd: () => {
        composing.current = false;
      },
    },
  };
}

const states: Record<string, string> = {
  running: "执行中",
  queued: "排队中",
  completed: "已完成",
  failed: "失败",
  abandoned: "已停止",
  unknown: "结果未知",
};
export function MentionProgress({
  chat,
  turn,
  refresh,
}: {
  chat: string;
  turn: Turn;
  refresh: () => void;
}) {
  const [rows, update] = useState<MemberReply[]>([]);
  const [busy, setBusy] = useState(false);
  const parent = turn.key;
  const path = "chats/" + chat + "/mentions";
  const pending = turn.state === "generating";
  useEffect(() => {
    if (!pending) return;
    let done = false,
      timer: ReturnType<typeof setTimeout>;
    async function read() {
      try {
        const result = await api<{ rows: MemberReply[]; state: string }>(path, {
          action: "status",
          parent,
        });
        if (done) return;
        update(result.rows);
        if (result.state !== "running") {
          refresh();
          return;
        }
      } catch {
        if (done) return;
      }
      timer = setTimeout(read, 1500);
    }
    void read();
    return () => {
      done = true;
      clearTimeout(timer);
    };
  }, [path, parent, pending, refresh]);
  async function control(action: string, target?: string, decision?: string) {
    setBusy(true);
    try {
      await api(path, { action, parent, target, decision });
      refresh();
    } catch (err) {
      report(err);
    } finally {
      setBusy(false);
    }
  }
  if (!pending) {
    const answers = turn.messages.filter((m) => m.member_reply);
    return answers.length > 1 &&
      answers.some((m) => m.member_reply?.status === "completed") ? (
      <button
        type="button"
        className="mention-summary"
        disabled={busy}
        onClick={() => void control("summary")}
      >
        <UsersRound size={15} />
        汇总已有结果
      </button>
    ) : null;
  }
  return (
    <div className="mention-plan" aria-live="polite">
      {rows.map((m) => (
        <div key={m.id}>
          <strong>{m.name}</strong>
          <span>{m.task}</span>
          <small>{m.approval ? "等待确认" : states[m.status]}</small>
          {m.approval && (
            <section className="member-approval">
              <strong>
                {m.name} · {m.approval.tool}
              </strong>
              <pre>{m.approval.preview}</pre>
              <button
                type="button"
                disabled={busy}
                onClick={() => void control("decline", m.id, m.approval?.id)}
              >
                拒绝
              </button>
              <button
                type="button"
                disabled={busy}
                onClick={() => void control("approve", m.id, m.approval?.id)}
              >
                确认本次
              </button>
            </section>
          )}
          {["queued", "running", "waiting_confirmation"].includes(m.status) && (
            <button
              title={"停止 " + m.name}
              aria-label={"停止 " + m.name}
              disabled={busy}
              onClick={() => void control("stop", m.id)}
            >
              <Square size={13} />
            </button>
          )}
        </div>
      ))}
    </div>
  );
}
