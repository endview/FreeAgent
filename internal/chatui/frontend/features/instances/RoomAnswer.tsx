import { useState } from "react";
import { ChevronDown, ChevronUp, Download } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Message } from "@/features/messages/Message";
import { api } from "@/lib/api/client";
import type { RoomGroup } from "./DiscussionPage";

export function downloadRoomText(name: string, text: string) {
  const link = document.createElement("a");
  link.href = URL.createObjectURL(
    new Blob([text], { type: "text/plain;charset=utf-8" }),
  );
  link.download = name;
  link.click();
  setTimeout(() => URL.revokeObjectURL(link.href), 1000);
}

export function RoomAnswer({
  post,
  group,
  full,
  change,
}: {
  post: { id: string; text: string; answer_bytes?: number };
  group: RoomGroup;
  full?: string;
  change: (v?: string) => void;
}) {
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState("");
  const load = async (download: boolean) => {
    setBusy(true);
    setProblem("");
    try {
      const text =
        full ??
        (
          await api<{ text: string }>("group-room/answer", {
            group_id: group.group_id,
            revision: group.revision,
            post: post.id,
          })
        ).text;
      if (new TextEncoder().encode(text).length !== post.answer_bytes)
        throw Error("全文不完整，请重新加载。");
      if (download) downloadRoomText("讨论室回复.md", text);
      else change(text);
    } catch (e) {
      setProblem((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  if (!post.answer_bytes) return <Message text={post.text} />;
  return (
    <>
      {full && post.answer_bytes > 256 * 1024 ? (
        <pre className="assistant-stream">{full}</pre>
      ) : (
        <Message text={full ?? post.text} />
      )}
      <div className="room-answer-actions">
        <Button
          type="button"
          variant="ghost"
          aria-expanded={!!full}
          disabled={busy || group.paused}
          onClick={() => (full ? change() : void load(false))}
        >
          {full ? <ChevronUp /> : <ChevronDown />}
          {busy ? "加载中…" : full ? "收起全文" : "展开全文"}
        </Button>
        <span>{Math.ceil(post.answer_bytes / 1024)} KiB</span>
        <Button
          type="button"
          variant="ghost"
          title="下载全文"
          aria-label="下载全文"
          disabled={busy || group.paused}
          onClick={() => void load(true)}
        >
          <Download />
        </Button>
        {problem && <span role="alert">{problem}</span>}
      </div>
    </>
  );
}
