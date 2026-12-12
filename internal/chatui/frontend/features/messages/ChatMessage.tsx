import { useState } from "react";
import {
  Copy,
  FileText,
  History,
  ChevronDown,
  BookOpen,
  Download,
} from "lucide-react";
import type { OpenArtifact } from "@/features/conversations/ArtifactView";
import { api } from "@/lib/api/client";
import { downloadAttachment } from "@/lib/api/download";
import type { ChatMessage as ChatMessageData } from "@/lib/api/types";
import { notify, report } from "@/lib/store/runtime";
import { Message } from "./Message";
const fullMessages = new Map<string, string>();
export function ChatMessage({
  message,
  chat,
  model,
  run,
  onRestart,
  onInspect,
  onArtifact,
}: {
  message: ChatMessageData;
  chat: string;
  model?: string;
  run: string;
  onRestart: (key: string, mode: string) => void;
  onInspect?: () => void;
  onArtifact?: OpenArtifact;
}) {
  const key = chat + ":" + message.key;
  const [raw, setRaw] = useState(fullMessages.get(key) || message.raw),
    [expanded, setExpanded] = useState(fullMessages.has(key)),
    [loading, setLoading] = useState(false);
  const [exportKey] = useState(() => crypto.randomUUID()),
    [exporting, setExporting] = useState(false);
  async function original() {
    if (!message.truncated || expanded) return raw;
    const value = await api<{ raw: string }>(
      `chats/${chat}/raw?kind=message&key=${encodeURIComponent(message.key)}`,
    );
    fullMessages.set(key, value.raw);
    if (fullMessages.size > 100)
      fullMessages.delete(fullMessages.keys().next().value!);
    return value.raw;
  }
  async function copy() {
    try {
      await navigator.clipboard.writeText(await original());
      notify("已复制原文");
    } catch (error) {
      report(error);
    }
  }
  async function exportMarkdown() {
    setExporting(true);
    try {
      const ref = await api<import("@/lib/api/types").Attachment>(
        "attachments/reply",
        { conversation_id: chat, run_id: run, request_key: exportKey },
      );
      await downloadAttachment(chat, ref);
    } catch (error) {
      report(error);
    } finally {
      setExporting(false);
    }
  }
  const assistant = message.role !== "user";
  return (
    <article className={assistant ? "assistant-message" : "user-message"}>
      {assistant && (
        <div className="assistant-label">
          <div className="small-mark" aria-hidden="true">
            <i />
            <i />
            <i />
          </div>
          <strong>FreeAgent</strong>
          <button
            className="turn-model"
            onClick={onInspect}
            aria-label={`查看本轮配置：${model || "型号未记录"}`}
          >
            {model || "型号未记录"}
            <ChevronDown size={11} />
          </button>
        </div>
      )}
      {assistant ? <Message text={raw} /> : <p>{raw}</p>}
      {message.truncated && !expanded && (
        <button
          className="load-earlier"
          disabled={loading}
          onClick={async () => {
            setLoading(true);
            try {
              setRaw(await original());
              setExpanded(true);
            } catch (error) {
              report(error);
            } finally {
              setLoading(false);
            }
          }}
        >
          {loading ? "正在读取原文…" : "显示完整原文"}
        </button>
      )}
      <div className="message-actions">
        {assistant && onArtifact && (
          <button
            className="read-artifact"
            onClick={() => onArtifact({ chat, run, message })}
            title="展开阅读"
          >
            <BookOpen size={15} />
            展开
          </button>
        )}
        {assistant && (
          <button
            disabled={exporting}
            onClick={exportMarkdown}
            title="另存为 Markdown"
            aria-label={exporting ? "正在导出…" : "另存为 Markdown"}
          >
            <FileText size={15} />
          </button>
        )}
        <button onClick={copy} aria-label="复制原文" title="复制原文">
          <Copy size={15} />
        </button>
        <button
          aria-label="从这里重新开始"
          title="从这里重新开始"
          onClick={() =>
            onRestart(message.key, assistant ? "continue" : "rerun")
          }
        >
          <History size={15} />
        </button>
      </div>
      {message.attachments?.map((ref) => (
        <span key={ref.id} className="file-actions">
          <button
            className="attachment-chip"
            onClick={() =>
              onArtifact
                ? onArtifact({ chat, run, file: ref })
                : downloadAttachment(chat, ref).catch(report)
            }
          >
            <FileText size={14} />
            {ref.name}
          </button>
          {onArtifact && (
            <button
              aria-label={"下载 " + ref.name}
              title="下载附件"
              onClick={() => downloadAttachment(chat, ref).catch(report)}
            >
              <Download size={14} />
            </button>
          )}
        </span>
      ))}
    </article>
  );
}
