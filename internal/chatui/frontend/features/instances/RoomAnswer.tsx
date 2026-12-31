import { useEffect, useRef, useState, type ReactNode } from "react";
import {
  Check,
  ChevronDown,
  ChevronUp,
  ClipboardList,
  Copy,
  Download,
  FilePlus2,
} from "lucide-react";
import { Message } from "@/features/messages/Message";
import { api } from "@/lib/api/client";
import type { RoomGroup } from "./DiscussionPage";
import { RoomWork } from "./RoomWork";
import { SaveRoomDocument } from "./SaveRoomDocument";

type Answer = { id: string; text: string; answer_bytes?: number };

export function RoomAnswer({ post, full }: { post: Answer; full?: string }) {
  return full && (post.answer_bytes ?? 0) > 256 * 1024 ? (
    <pre className="assistant-stream">{full}</pre>
  ) : (
    <Message text={full ?? post.text} />
  );
}

type Action = "save" | "work" | "copy" | "download" | "expand";

export function RoomMessageActions({
  group,
  post,
  author,
  children,
  full,
  change,
  openChat,
  refresh,
}: {
  group: RoomGroup;
  post: Answer & { kind: string };
  author: string;
  children?: ReactNode;
  full?: string;
  change: (v?: string) => void;
  openChat: (id: string) => Promise<void>;
  refresh: () => Promise<void>;
}) {
  const [busy, setBusy] = useState<Action>();
  const [problem, setProblem] = useState("");
  const [copied, setCopied] = useState(false);
  const [dialog, setDialog] = useState<{
    kind: "save" | "work";
    text: string;
  }>();
  const trigger = useRef<HTMLButtonElement | null>(null);
  const locked = !!post.answer_bytes && !!group.paused;
  useEffect(() => {
    if (!copied) return;
    const timer = setTimeout(() => setCopied(false), 1800);
    return () => clearTimeout(timer);
  }, [copied]);

  // A collapsed long answer contains only a preview. Never use it as the original.
  async function readFull() {
    const { text } = await api<{ text: string }>("group-room/answer", {
      group_id: group.group_id,
      revision: group.revision,
      post: post.id,
    });
    if (new TextEncoder().encode(text).length !== post.answer_bytes)
      throw Error("全文不完整，请重新加载。");
    return text;
  }

  async function run(action: Action) {
    setProblem("");
    setBusy(action);
    setCopied(false);
    try {
      const text = post.answer_bytes ? (full ?? (await readFull())) : post.text;
      if (action === "copy") {
        try {
          await navigator.clipboard.writeText(text);
        } catch {
          throw Error("复制失败，请检查剪贴板权限或手动复制。");
        }
        setCopied(true);
      } else if (action === "expand") change(text);
      else if (action === "download") downloadRoomText("讨论室回复.md", text);
      else setDialog({ kind: action, text });
    } catch (e) {
      setProblem((e as Error).message);
    } finally {
      setBusy(undefined);
    }
  }

  function close() {
    setDialog(undefined);
    trigger.current?.focus({ preventScroll: true });
  }

  const copyTitle = copied ? "已复制" : "复制原文";
  return (
    <>
      <div className="room-answer-actions" role="group" aria-label="消息操作">
        <button
          type="button"
          title={copyTitle}
          aria-label={copyTitle}
          disabled={!!busy || locked}
          onClick={() => void run("copy")}
        >
          {copied ? (
            <Check size={16} className="text-primary" />
          ) : (
            <Copy size={16} />
          )}
        </button>
        {post.kind === "agent" && (
          <button
            type="button"
            title="保存为资料"
            aria-label="保存为资料"
            disabled={!!busy || !!group.paused}
            onClick={(event) => {
              trigger.current = event.currentTarget;
              void run("save");
            }}
          >
            <FilePlus2 size={16} />
          </button>
        )}
        <button
          type="button"
          title="转为工作任务"
          aria-label="转为工作任务"
          disabled={!!busy || locked}
          onClick={(event) => {
            trigger.current = event.currentTarget;
            void run("work");
          }}
        >
          <ClipboardList size={16} />
        </button>
        {!!post.answer_bytes && (
          <>
            <button
              type="button"
              title="下载全文"
              aria-label="下载全文"
              disabled={!!busy || locked}
              onClick={() => void run("download")}
            >
              <Download size={16} />
            </button>
            <button
              type="button"
              className="room-expand"
              aria-label={full ? "收起全文" : "展开全文"}
              title={full ? "收起全文" : "展开全文"}
              aria-expanded={!!full}
              disabled={!!busy || locked}
              onClick={() => (full ? change() : void run("expand"))}
            >
              {full ? <ChevronUp size={15} /> : <ChevronDown size={15} />}
              <span>{full ? "收起全文" : "展开全文"}</span>
            </button>
            <span className="room-answer-size">
              {Math.ceil(post.answer_bytes / 1024)} KiB
            </span>
          </>
        )}
        {busy ? (
          <span role="status">{busy === "copy" ? "复制中…" : "加载中…"}</span>
        ) : (
          children
        )}
      </div>
      {problem && (
        <span role="alert" className="text-sm text-destructive">
          {problem}
        </span>
      )}
      {dialog?.kind === "save" && (
        <SaveRoomDocument
          group={group}
          post={{ id: post.id, text: dialog.text }}
          author={author}
          refresh={refresh}
          onClose={close}
        />
      )}
      {dialog?.kind === "work" && (
        <RoomWork
          group={group}
          author={author}
          text={dialog.text}
          space={group.reply_space}
          openChat={openChat}
          onClose={close}
        />
      )}
    </>
  );
}

export function downloadRoomText(name: string, text: string) {
  const link = document.createElement("a");
  link.href = URL.createObjectURL(
    new Blob([text], { type: "text/plain;charset=utf-8" }),
  );
  link.download = name;
  link.click();
  setTimeout(() => URL.revokeObjectURL(link.href), 1000);
}
