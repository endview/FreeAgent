import { useState } from "react";
import { Download, FileSearch, FilePenLine } from "lucide-react";
import {
  Dialog,
  DialogContent,
  DialogTitle,
  DialogDescription,
  DialogFooter,
} from "@/components/ui/dialog";
import { Button } from "@/components/ui/button";
import { api } from "@/lib/api/client";
import { downloadRoomText } from "./RoomAnswer";
import type { RoomGroup } from "./DiscussionPage";
export type SearchCounts = {
  completed: number;
  failed: number;
  saved: number;
  partial?: boolean;
  sample?: boolean;
};
type Snapshot = { excerpts?: string[]; partial?: string; sample?: string };
export function SearchProgress({
  group,
  parent,
  seat,
  counts,
  state,
  name,
  refresh,
}: {
  group: RoomGroup;
  parent: string;
  seat: string;
  counts: SearchCounts;
  state: string;
  name: string;
  refresh: () => Promise<void>;
}) {
  const [data, setData] = useState<Snapshot>();
  const [busy, setBusy] = useState(false),
    [error, setError] = useState(""),
    [confirm, setConfirm] = useState(false);
  const [request, setRequest] = useState("");
  const base = { group_id: group.group_id, revision: group.revision, seat };
  const load = async (organize: boolean) => {
    setBusy(true);
    setError("");
    try {
      const detail = await api<Snapshot>("group-room/assistant-search", {
        ...base,
        parent,
      });
      setRequest(crypto.randomUUID());
      setConfirm(organize);
      setData(detail);
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  const organize = async () => {
    setBusy(true);
    setError("");
    try {
      await api("group-room/assistant-organize", {
        ...base,
        post: parent,
        request_id: request,
        confirmed: true,
      });
      setData(undefined);
      await refresh();
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  const notes =
    data?.excerpts?.map((v, i) => "【" + (i + 1) + "】\n" + v).join("\n\n") ??
    "";
  const contents = [data?.partial, notes].filter(Boolean).join("\n\n");
  const canOrganize =
    (counts.saved > 0 || counts.partial) &&
    [
      "repeated_output",
      "oversized_link",
      "interrupted",
      "timeout",
      "idle_timeout",
      "unknown",
      "acp_error",
      "native_search_failed",
      "reply_too_large",
    ].includes(state);
  const hasDraft = counts.partial || counts.sample;
  return (
    <>
      {counts.completed + counts.failed > 0 && (
        <span>
          搜索完成 {counts.completed} 次
          {counts.failed > 0 && " · 失败 " + counts.failed + " 次"}
        </span>
      )}
      {(counts.saved > 0 || hasDraft) && (
        <button
          type="button"
          disabled={busy || group.paused}
          onClick={() => void load(false)}
        >
          <FileSearch size={14} />
          {hasDraft ? "查看中断详情" : "查看摘录 (" + counts.saved + ")"}
        </button>
      )}
      {canOrganize && (
        <button
          type="button"
          disabled={busy || group.paused}
          onClick={() => void load(true)}
        >
          <FilePenLine size={14} />
          重新整理
        </button>
      )}
      {error && !data && <span role="alert">{error}</span>}
      {data && (
        <Dialog
          open
          onOpenChange={(v) => {
            if (!v && !busy) {
              setData(undefined);
              setError("");
            }
          }}
        >
          <DialogContent className="room-sources-dialog room-recovery">
            <DialogTitle>
              {confirm
                ? "交给 " + name + " 重新整理"
                : hasDraft
                  ? "中断详情"
                  : name + " 搜索摘录"}
            </DialogTitle>
            <DialogDescription>
              {confirm
                ? "发送原问题、草稿和 " +
                  (data.excerpts?.length ?? 0) +
                  " 条摘录，不发送异常样本。不重新搜索，可能产生模型用量，回答全房间可见。"
                : "已保存 " +
                  (data.excerpts?.length ?? 0) +
                  " 条摘录 · 非最终回答"}
            </DialogDescription>
            <div
              className="room-recovery-content"
              key={confirm ? "review" : "details"}
            >
              {data.partial && (
                <section>
                  <strong>已保留的草稿</strong>
                  <pre className="room-source-body">{data.partial}</pre>
                </section>
              )}
              {!confirm && data.sample && (
                <details>
                  <summary>异常片段 · 仅供排查</summary>
                  <pre className="room-source-body">{data.sample}</pre>
                </details>
              )}
              {notes && <pre className="room-source-body">{notes}</pre>}
            </div>
            {error && <span role="alert">{error}</span>}
            <DialogFooter>
              {confirm ? (
                <>
                  <Button
                    variant="outline"
                    disabled={busy}
                    onClick={() => setData(undefined)}
                  >
                    取消
                  </Button>
                  <Button
                    disabled={busy || !contents || group.paused}
                    onClick={() => void organize()}
                  >
                    <FilePenLine />
                    {busy ? "提交中…" : "确认整理"}
                  </Button>
                </>
              ) : (
                <>
                  <Button
                    variant="outline"
                    disabled={!contents}
                    onClick={() =>
                      downloadRoomText(
                        "讨论室-" +
                          (data.partial ? "中间成果" : "搜索摘录") +
                          ".txt",
                        contents,
                      )
                    }
                  >
                    <Download />
                    {data.partial ? "下载成果" : "下载摘录"}
                  </Button>
                  {canOrganize && (
                    <Button onClick={() => setConfirm(true)}>
                      <FilePenLine />
                      重新整理
                    </Button>
                  )}
                </>
              )}
            </DialogFooter>
          </DialogContent>
        </Dialog>
      )}
    </>
  );
}
