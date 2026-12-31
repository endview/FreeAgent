import { useEffect, useRef, useState } from "react";
import { Download, Maximize2, RefreshCw } from "lucide-react";
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { api } from "@/lib/api/client";
import type { RoomGroup } from "./DiscussionPage";

export type ImageInfo = {
  mime: string;
  width: number;
  height: number;
  bytes: number;
};

export function RoomImage({
  group,
  id,
  author,
  info,
}: {
  group: RoomGroup;
  id: string;
  author: string;
  info: ImageInfo;
}) {
  const frame = useRef<HTMLDivElement>(null);
  const [url, setURL] = useState("");
  const [failed, setFailed] = useState(false);
  const [open, setOpen] = useState(false);
  const [retry, setRetry] = useState(0);
  const { group_id, revision, paused } = group;

  useEffect(() => {
    if (paused || !frame.current) return;
    let disposed = false,
      local = "";
    const observer = new IntersectionObserver(
      (entries) => {
        if (!entries.some((e) => e.isIntersecting)) return;
        observer.disconnect();
        void api<{ text: string }>("group-room/image", {
          group_id,
          revision,
          post: id,
        })
          .then(({ text }) => {
            if (disposed) return;
            if (
              !["image/png", "image/jpeg", "image/webp"].includes(info.mime) ||
              text.length > 8 * 1024 * 1024
            )
              throw Error();
            const data = Uint8Array.from(atob(text), (v) => v.charCodeAt(0));
            if (data.byteLength !== info.bytes) throw Error();
            local = URL.createObjectURL(new Blob([data], { type: info.mime }));
            setURL(local);
          })
          .catch(() => {
            if (!disposed) setFailed(true);
          });
      },
      { rootMargin: "200px" },
    );
    observer.observe(frame.current);
    return () => {
      disposed = true;
      observer.disconnect();
      if (local) URL.revokeObjectURL(local);
    };
  }, [group_id, revision, id, info.mime, info.bytes, paused, retry]);
  const title = author + " 生成的图片";
  if (paused) return <small>讨论已暂停</small>;
  return (
    <div ref={frame} className="room-image">
      <button
        className="room-image-preview"
        type="button"
        aria-label={failed ? "重新加载图片" : "查看原图"}
        disabled={!url && !failed}
        style={{ aspectRatio: info.width + "/" + info.height }}
        onClick={() => {
          if (failed) {
            setURL("");
            setFailed(false);
            setRetry((n) => n + 1);
          } else setOpen(true);
        }}
      >
        {failed ? (
          <>
            <RefreshCw size={15} />
            重新加载图片
          </>
        ) : url ? (
          <img src={url} alt={title} onError={() => setFailed(true)} />
        ) : (
          <span role="status">图片加载中…</span>
        )}
      </button>
      {url && !failed && (
        <div className="room-answer-actions" role="group" aria-label="图片操作">
          <button
            type="button"
            aria-label="放大图片"
            title="放大图片"
            onClick={() => setOpen(true)}
          >
            <Maximize2 size={16} />
          </button>
          <a
            title="下载原图"
            aria-label="下载原图"
            href={url}
            download={"FreeAgent-" + id + "." + info.mime.slice(6)}
          >
            <Download size={16} />
          </a>
          <span>
            {info.width} × {info.height} · {Math.ceil(info.bytes / 1024)} KiB
          </span>
        </div>
      )}
      {open && (
        <Dialog open onOpenChange={setOpen}>
          <DialogContent
            className="room-image-dialog"
            aria-describedby={undefined}
          >
            <DialogHeader>
              <DialogTitle>{title}</DialogTitle>
            </DialogHeader>
            <img src={url} alt={title} />
          </DialogContent>
        </Dialog>
      )}
    </div>
  );
}
