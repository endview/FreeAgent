import { useState } from "react";
import { Save } from "lucide-react";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogDescription,
  DialogFooter,
} from "@/components/ui/dialog";
import { api } from "@/lib/api/client";
import type { RoomGroup } from "./DiscussionPage";

export function documentName(text: string) {
  return (
    (
      Array.from(
        text
          .split("\n")[0]
          .replace(/[/\\:*?"<>|#]/g, "")
          .trim(),
      )
        .slice(0, 36)
        .join("") || "讨论记录"
    ).replace(/\.md$/i, "") + ".md"
  );
}
export function SaveRoomDocument({
  group,
  post,
  author,
  refresh,
  onClose,
}: {
  group: RoomGroup;
  post: { text: string; id: string };
  author: string;
  refresh: () => Promise<void>;
  onClose: () => void;
}) {
  const [busy, setBusy] = useState(false),
    [error, setError] = useState("");
  const [name, setName] = useState(() => documentName(post.text)),
    [text, setText] = useState(post.text),
    [key] = useState(() => crypto.randomUUID());
  const save = async () => {
    setBusy(true);
    setError("");
    try {
      const title = documentName(name);
      await api("group-room/posts", {
        request_id: key,
        group_id: group.group_id,
        revision: group.revision,
        text: "已保存资料：" + title,
        targets: [],
        upload: { name: title, text, source: post.id },
      });
      onClose();
      await refresh();
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  return (
    <Dialog
      open
      onOpenChange={(v) => {
        if (!v && !busy) onClose();
      }}
    >
      <DialogContent className="room-sources-dialog">
        <DialogHeader>
          <DialogTitle>保存为资料</DialogTitle>
          <DialogDescription>
            {author} · Markdown · 全房间可见
          </DialogDescription>
        </DialogHeader>
        <label>
          文档名称
          <input
            value={name}
            onChange={(e) => setName(e.target.value)}
            maxLength={38}
          />
        </label>
        <label>
          文档正文
          <textarea
            value={text}
            onChange={(e) => setText(e.target.value)}
            rows={10}
          />
        </label>
        {error && <p role="alert">{error}</p>}
        <DialogFooter>
          <Button variant="outline" disabled={busy} onClick={onClose}>
            取消
          </Button>
          <Button
            disabled={
              busy ||
              !name.trim() ||
              !text.trim() ||
              new TextEncoder().encode(text).length > 65536
            }
            onClick={() => void save()}
          >
            <Save />
            保存到资料库
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
