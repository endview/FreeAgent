import { useEffect, useRef, useState } from "react";
import {
  ArrowLeft,
  FileText,
  FolderOpen,
  Upload,
  Download,
  History,
  FilePenLine,
} from "lucide-react";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogTitle,
  DialogDescription,
  DialogFooter,
} from "@/components/ui/dialog";
import { api } from "@/lib/api/client";
import { Result } from "@/features/settings/shared";

export type MaterialRef = {
  id: string;
  name: string;
  bytes: number;
  version?: number;
  author?: string;
  previous?: string;
  source?: string;
};
export type SelectedMaterial = { name: string; id?: string; text?: string };
type Page = { items: MaterialRef[]; before?: number };
const byteLength = (s: string) => new TextEncoder().encode(s).byteLength;
export function RoomMaterials({
  groupID,
  initial,
  close,
  choose,
  revise,
}: {
  revise?: (v: SelectedMaterial) => void;
  groupID: string;
  initial?: MaterialRef;
  close: () => void;
  choose: (v: SelectedMaterial) => void;
}) {
  const [items, setItems] = useState<MaterialRef[]>([]),
    [before, setBefore] = useState(0);
  const [details, setDetails] = useState<MaterialRef>();
  const [filter, setFilter] = useState("");
  const [view, setView] = useState<"list" | "text" | "read">(
    initial ? "read" : "list",
  );
  const [ref, setRef] = useState(initial),
    [name, setName] = useState(""),
    [text, setText] = useState("");
  const [error, setError] = useState(""),
    [loading, setLoading] = useState(false),
    [reload, setReload] = useState(0);
  const file = useRef<HTMLInputElement>(null),
    epoch = useRef(0);
  const path = "group-room/materials?group_id=" + encodeURIComponent(groupID);
  useEffect(() => {
    const abort = new AbortController();
    ++epoch.current;
    setError("");
    setLoading(view !== "text");
    setText("");
    setDetails(undefined);
    setName("");
    if (view === "read" && ref)
      void api<MaterialRef & { text: string }>(
        path + "&id=" + encodeURIComponent(ref.id),
        undefined,
        undefined,
        abort.signal,
      )
        .then((v) => {
          if (!abort.signal.aborted) {
            setName(v.name);
            setDetails(v);
            setText(v.text);
          }
        })
        .catch((e) => {
          if (!abort.signal.aborted) setError(e.message);
        })
        .finally(() => {
          if (!abort.signal.aborted) setLoading(false);
        });
    else if (view === "list")
      void api<Page>(path, undefined, undefined, abort.signal)
        .then((v) => {
          if (!abort.signal.aborted) {
            setItems(v.items);
            setBefore(v.before ?? 0);
          }
        })
        .catch((e) => {
          if (!abort.signal.aborted) setError(e.message);
        })
        .finally(() => {
          if (!abort.signal.aborted) setLoading(false);
        });
    return () => {
      abort.abort();
      ++epoch.current;
    };
  }, [view, ref, path, reload]);
  const pick = (value: SelectedMaterial) => {
    choose(value);
    close();
  };
  return (
    <Dialog
      open
      onOpenChange={(v) => {
        if (!v) close();
      }}
    >
      <DialogContent className="room-sources-dialog">
        <DialogTitle>
          {view === "read"
            ? name || ref?.name
            : view === "list"
              ? "共享资料"
              : "粘贴资料"}
        </DialogTitle>
        <DialogDescription>
          {view === "read"
            ? "房间成员可见"
            : view === "text"
              ? "随消息发送后，房间成员可阅读这份文本。"
              : "本房间已分享的文本"}
        </DialogDescription>
        {view === "list" ? (
          <>
            <input
              type="search"
              placeholder="筛选已加载资料"
              aria-label="筛选资料"
              value={filter}
              onChange={(e) => setFilter(e.target.value)}
            />
            <div className="room-source-list">
              {!loading && !error && !items.length && (
                <p className="form-hint">还没有共享资料。</p>
              )}
              {items
                .filter((v) =>
                  v.name.toLowerCase().includes(filter.trim().toLowerCase()),
                )
                .map((v) => (
                  <button
                    type="button"
                    key={v.id}
                    onClick={() => {
                      setRef(v);
                      setView("read");
                    }}
                  >
                    <FileText />
                    <span>{v.name}</span>
                    <small>
                      {v.author} · v{v.version || 1} ·{" "}
                      {Math.max(1, Math.ceil(v.bytes / 1024))} KiB
                    </small>
                  </button>
                ))}
              {before > 0 && (
                <Button
                  variant="ghost"
                  disabled={loading}
                  onClick={async () => {
                    const token = epoch.current;
                    setLoading(true);
                    try {
                      const v = await api<Page>(path + "&before=" + before);
                      if (token === epoch.current) {
                        setItems((x) => [...x, ...v.items]);
                        setBefore(v.before ?? 0);
                      }
                    } catch (e) {
                      if (token === epoch.current)
                        setError((e as Error).message);
                    } finally {
                      if (token === epoch.current) setLoading(false);
                    }
                  }}
                >
                  更多资料
                </Button>
              )}
            </div>
            <input
              ref={file}
              type="file"
              className="sr-only"
              tabIndex={-1}
              aria-label="选择文本文件"
              accept=".txt,.md,.csv,.log,.json,text/plain,text/markdown,text/csv,application/json"
              onChange={async (e) => {
                const v = e.target.files?.[0];
                e.target.value = "";
                if (!v) return;
                const token = epoch.current;
                try {
                  if (v.size > 65536 || v.size === 0)
                    throw Error("请选择 1 字节至 64 KiB 的 UTF-8 文本。");
                  const body = new TextDecoder("utf-8", { fatal: true }).decode(
                    await v.arrayBuffer(),
                  );
                  if (!body || body.includes(String.fromCharCode(0)))
                    throw Error("无法作为 UTF-8 文本读取。");
                  if (token === epoch.current)
                    pick({ name: v.name, text: body });
                } catch {
                  if (token === epoch.current)
                    setError("请选择不超过 64 KiB 的有效 UTF-8 文本文件。");
                }
              }}
            />
            <DialogFooter>
              <Button variant="outline" onClick={() => setView("text")}>
                <FileText />
                粘贴文本
              </Button>
              <Button onClick={() => file.current?.click()}>
                <Upload />
                选择文件
              </Button>
            </DialogFooter>
          </>
        ) : view === "read" ? (
          <>
            {details && (
              <div className="flex flex-wrap items-center gap-2">
                <strong>v{details.version || 1}</strong>
                <span>{details.author}</span>
                {details.previous && (
                  <Button
                    size="sm"
                    variant="ghost"
                    onClick={() =>
                      setRef({ id: details.previous!, name, bytes: 0 })
                    }
                  >
                    <History />
                    上一版
                  </Button>
                )}
                <Button
                  size="sm"
                  variant="ghost"
                  onClick={() => {
                    const link = document.createElement("a");
                    link.href = URL.createObjectURL(
                      new Blob([text], { type: "text/plain;charset=utf-8" }),
                    );
                    link.download = name.toLowerCase().endsWith(".md")
                      ? name
                      : name + ".txt";
                    link.click();
                    setTimeout(() => URL.revokeObjectURL(link.href), 1000);
                  }}
                >
                  <Download />
                  下载
                </Button>
                {revise && (
                  <Button
                    size="sm"
                    variant="outline"
                    onClick={() => {
                      revise({ id: details.id, name });
                      close();
                    }}
                  >
                    <FilePenLine />
                    继续完善
                  </Button>
                )}
              </div>
            )}
            {text && <pre className="room-source-body">{text}</pre>}
            <DialogFooter>
              <Button variant="outline" onClick={() => setView("list")}>
                <ArrowLeft />
                返回资料
              </Button>
              <Button
                disabled={!text || loading || !!error}
                onClick={() => ref && pick({ id: ref.id, name: ref.name })}
              >
                <FolderOpen />
                用于这条消息
              </Button>
            </DialogFooter>
          </>
        ) : (
          <>
            <label>
              资料名称
              <input
                value={name}
                maxLength={100}
                onChange={(e) => setName(e.target.value)}
              />
            </label>
            <label>
              资料正文
              <textarea
                rows={8}
                value={text}
                onChange={(e) => setText(e.target.value)}
              />
            </label>
            <small>{byteLength(text).toLocaleString()} / 65,536 字节</small>
            <DialogFooter>
              <Button variant="outline" onClick={() => setView("list")}>
                <ArrowLeft />
                返回资料
              </Button>
              <Button
                disabled={
                  !name.trim() ||
                  !text ||
                  byteLength(name.trim()) > 192 ||
                  byteLength(text) > 65536
                }
                onClick={() => pick({ name: name.trim(), text })}
              >
                用于这条消息
              </Button>
            </DialogFooter>
          </>
        )}
        {loading && <p role="status">正在读取…</p>}
        <Result error={error} />
        {error && view !== "text" && (
          <Button variant="ghost" onClick={() => setReload((v) => v + 1)}>
            重新读取
          </Button>
        )}
      </DialogContent>
    </Dialog>
  );
}
