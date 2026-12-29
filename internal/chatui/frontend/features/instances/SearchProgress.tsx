import { useState } from "react";
import { Download, FileSearch } from "lucide-react";
import {
  Dialog,
  DialogContent,
  DialogTitle,
  DialogDescription,
  DialogFooter,
} from "@/components/ui/dialog";
import { Button } from "@/components/ui/button";
import { api } from "@/lib/api/client";
import type { RoomGroup } from "./DiscussionPage";

export type SearchCounts = { completed: number; failed: number; saved: number };
type Snapshot = { completed: number; failed: number; excerpts?: string[] };

export function SearchProgress({
  group,
  parent,
  seat,
  counts,
}: {
  group: RoomGroup;
  parent: string;
  seat: string;
  counts: SearchCounts;
}) {
  const [data, setData] = useState<Snapshot>();
  const [busy, setBusy] = useState(false),
    [error, setError] = useState("");
  const load = async () => {
    setBusy(true);
    setError("");
    try {
      const v = await api<Snapshot>("group-room/assistant-search", {
        group_id: group.group_id,
        revision: group.revision,
        parent,
        seat,
      });
      setData(v);
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  const text =
    data?.excerpts?.map((v, i) => "【" + (i + 1) + "】\n" + v).join("\n\n") ??
    "";
  return (
    <>
      <span>
        搜索完成 {counts.completed} 次
        {counts.failed > 0 && " · 失败 " + counts.failed + " 次"}
      </span>
      {counts.saved > 0 && (
        <button
          type="button"
          disabled={busy || group.paused}
          onClick={() => void load()}
        >
          <FileSearch size={14} />
          查看摘录 ({counts.saved})
        </button>
      )}
      {error && <span role="alert">{error}</span>}
      {data && (
        <Dialog
          open
          onOpenChange={(v) => {
            if (!v) setData(undefined);
          }}
        >
          <DialogContent className="room-sources-dialog">
            <DialogTitle>Antigravity 搜索摘录</DialogTitle>
            <DialogDescription>
              已保存 {data.excerpts?.length ?? 0} 条 · 仅供核对，非最终回答
            </DialogDescription>
            <pre className="room-source-body">{text}</pre>
            <DialogFooter>
              <Button
                disabled={!text}
                onClick={() => {
                  const link = document.createElement("a");
                  link.href = URL.createObjectURL(
                    new Blob(["Antigravity 搜索摘录（未经核实）\n\n" + text], {
                      type: "text/plain;charset=utf-8",
                    }),
                  );
                  link.download = "Antigravity-搜索摘录.txt";
                  link.click();
                  setTimeout(() => URL.revokeObjectURL(link.href), 1000);
                }}
              >
                <Download />
                下载摘录
              </Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>
      )}
    </>
  );
}
