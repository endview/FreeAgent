import { useEffect, useRef, useState } from "react";
import {
  ArrowLeft,
  Check,
  Code2,
  Copy,
  Download,
  Eye,
  FileText,
  Workflow,
  Layers3,
} from "lucide-react";
import { api } from "@/lib/api/client";
import {
  attachmentResponse,
  downloadAttachment,
  saveBlob,
} from "@/lib/api/download";
import type { Attachment, ChatMessage, Turn } from "@/lib/api/types";
import { report } from "@/lib/store/runtime";
import { Message } from "../messages/Message";
import { ReadAloud } from "./ReadAloud";

export type Artifact = { chat: string; run: string } & (
  | { message: ChatMessage; file?: never }
  | { file: Attachment; message?: never }
);
export type OpenArtifact = (item: Artifact) => void;

const limit = 512 * 1024;
async function readArtifact(item: Artifact, signal: AbortSignal) {
  const { chat, file, message } = item;
  if (message) {
    if (!message.truncated) return message.raw;
    const value = await api<{ raw: string }>(
      `chats/${chat}/raw?kind=message&key=${encodeURIComponent(message.key)}`,
      undefined,
      undefined,
      signal,
    );
    return value.raw;
  }
  const tooLarge = "超过 512 KB，下载后查看完整文件。";
  if (file.bytes > limit) throw new Error(tooLarge);
  if (
    !file.mime?.startsWith("text/") &&
    !/\.(md|markdown|txt|json|jsonl|tsv|csv|log|xml|ya?ml|toml|ini|js|py|ts|css|go|rs)$/i.test(
      file.name,
    )
  )
    throw new Error("此格式暂不支持预览，可下载原文件。");
  const response = await attachmentResponse(chat, file, false, signal);
  const reader = response.body?.getReader();
  if (!reader) throw new Error("附件读取失败");
  const decoder = new TextDecoder("utf-8", { fatal: true });
  let size = 0,
    text = "";
  try {
    for (;;) {
      const { done, value } = await reader.read();
      if (done) return text + decoder.decode();
      size += value.length;
      if (size > limit) throw new Error(tooLarge);
      if (value.includes(0))
        throw new Error("二进制内容无法预览，请下载原文件。");
      text += decoder.decode(value, { stream: true });
    }
  } catch (error) {
    await reader.cancel().catch(() => {});
    throw error instanceof TypeError
      ? new Error("无法读取 UTF-8 文本，请下载原文件。")
      : error;
  }
}

export function ArtifactView({
  item,
  speechModel,
  turn,
  onClose,
  onTrace,
}: {
  item: Artifact;
  speechModel?: string;
  turn?: Turn;
  onClose: () => void;
  onTrace: () => void;
}) {
  const { file, message } = item;
  const [value, setValue] = useState<string>();
  const [error, setError] = useState("");
  const [attempt, retry] = useState(0);
  const [copied, setCopied] = useState(false);
  const markdown =
    !!message ||
    /\.(md|markdown)$/i.test(file?.name || "") ||
    file?.mime === "text/markdown";
  const [view, setView] = useState<"preview" | "raw" | "sources">(
    markdown ? "preview" : "raw",
  );
  const title =
    file?.name ||
    message?.raw.match(/^#\s+(.+)$/m)?.[1]?.slice(0, 80) ||
    "回复详情";
  const back = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    back.current?.focus({ preventScroll: true });
  }, []);
  useEffect(() => {
    const controller = new AbortController();
    setError("");
    readArtifact(item, controller.signal)
      .then((content) => {
        if (!controller.signal.aborted) setValue(content);
      })
      .catch((e) => {
        if (!controller.signal.aborted) setError(e.message);
      });
    return () => controller.abort();
  }, [item, attempt]);
  useEffect(() => {
    if (!copied) return;
    const timer = setTimeout(() => setCopied(false), 1800);
    return () => clearTimeout(timer);
  }, [copied]);
  return (
    <section
      className="artifact-view"
      aria-label="文件与成果"
      onKeyDown={(e) => {
        if (e.key === "Escape") onClose();
      }}
    >
      <header className="artifact-heading">
        <button
          ref={back}
          onClick={onClose}
          title="返回对话"
          aria-label="返回对话"
        >
          <ArrowLeft size={18} />
        </button>
        <FileText size={16} />
        <strong title={title}>{title}</strong>
        {speechModel && message?.role === "assistant" && value && (
          <ReadAloud key={speechModel} model={speechModel} text={value} />
        )}
        <button
          disabled={value === undefined}
          onClick={async () => {
            try {
              await navigator.clipboard.writeText(value!);
              setCopied(true);
            } catch (e) {
              report(e);
            }
          }}
          aria-label="复制成果原文"
          title={copied ? "已复制" : "复制原文"}
        >
          {copied ? <Check size={16} /> : <Copy size={16} />}
        </button>
        <button
          disabled={!file && value === undefined}
          aria-label="下载原文"
          title="下载原文"
          onClick={() => {
            if (file) void downloadAttachment(item.chat, file).catch(report);
            else if (value !== undefined)
              saveBlob(
                new Blob([value], { type: "text/markdown;charset=utf-8" }),
                "FreeAgent.md",
              );
          }}
        >
          <Download size={16} />
        </button>
      </header>
      <div className="artifact-tools">
        {markdown && (
          <button
            aria-pressed={view === "preview"}
            onClick={() => setView("preview")}
          >
            <Eye size={14} />
            预览
          </button>
        )}
        <button aria-pressed={view === "raw"} onClick={() => setView("raw")}>
          <Code2 size={14} />
          原文
        </button>
        {!!turn?.sources?.length && (
          <button
            aria-pressed={view === "sources"}
            onClick={() => setView("sources")}
          >
            <Layers3 size={14} />
            来源 {turn.sources.length}
          </button>
        )}
        {turn && (
          <button
            className="trace-link"
            onClick={onTrace}
            title="查看本轮执行图"
            aria-label="查看本轮执行图"
          >
            <Workflow size={15} />
            <span>执行图</span>
          </button>
        )}
      </div>
      <div className="artifact-scroll" key={view} tabIndex={0}>
        <article className="artifact-sheet">
          {view === "sources" ? (
            turn?.sources?.map((s, i) => (
              <div className="source-row" key={i}>
                <strong>{s.title || s.scope?.owner || "显式上下文"}</strong>
                <span>
                  {[s.scope?.kind, s.state, s.revision && "版本 " + s.revision]
                    .filter(Boolean)
                    .join(" · ")}
                </span>
              </div>
            ))
          ) : error ? (
            <div role="alert">
              {error} <button onClick={() => retry((n) => n + 1)}>重试</button>
            </div>
          ) : value === undefined ? (
            <p role="status">正在打开…</p>
          ) : !value ? (
            <p>内容为空</p>
          ) : view === "raw" ? (
            <pre>{value}</pre>
          ) : (
            <Message text={value} />
          )}
        </article>
      </div>
    </section>
  );
}
