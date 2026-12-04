import { useEffect, useState } from "react";
import { api } from "@/lib/api/client";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";

type Target = {
  core_id: string;
  name: string;
  eligible: boolean;
  reason: string;
};
type Preview = {
  target: string;
  model_source: string;
  task: {
    request_key: string;
    instructions: string;
    materials: string;
    version: string;
  };
  hash: string;
};
type Delivery = {
  request_key: string;
  sent: boolean;
  reason?: string;
  repreview?: boolean;
};
const call = <T,>(body: object) => api<T>("attach/mailbox", body);

// The focal point is the exact material leaving A, grouped by recipient.
// Reuses the workbench dialog, 14px body, semantic muted surface and borders;
// 8/16px gaps separate recipient identity from review and retry controls.
export function DelegateCores({
  chat,
  members,
  onClose,
  onSingle,
  onSent,
}: {
  chat: string;
  members: string[];
  onClose: () => void;
  onSingle: () => void;
  onSent: () => Promise<void>;
}) {
  const [targets, setTargets] = useState<Target[]>([]);
  const [selected, setSelected] = useState<string[]>([]);
  const [instructions, setInstructions] = useState("");
  const [materials, setMaterials] = useState("");
  const [overrides, setOverrides] = useState<Record<string, string>>({});
  const [previews, setPreviews] = useState<Preview[]>([]);
  const [results, setResults] = useState<Record<string, Delivery>>({});
  const [attempted, setAttempted] = useState(false);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(true);
  const storageKey = `freeagent-core-delegations:${chat}`;
  useEffect(() => {
    let live = true;
    void (async () => {
      try {
        const value = await call<{ targets: Target[] }>({ action: "targets" });
        if (!live) return;
        setTargets(value.targets);
        setSelected(
          value.targets.filter((t) => t.eligible).map((t) => t.core_id),
        );
        const saved: { keys?: string[]; attempted?: boolean } = JSON.parse(
          sessionStorage.getItem(storageKey) || "{}",
        );
        const drafts = await Promise.all(
          (saved.keys ?? []).map((request_key) =>
            call<Preview>({ action: "draft", request_key }),
          ),
        );
        if (live) setAttempted(saved.attempted === true);
        if (live) setPreviews(drafts);
      } catch (e) {
        if (live) setError((e as Error).message);
      } finally {
        if (live) setBusy(false);
      }
    })();
    return () => {
      live = false;
    };
  }, [storageKey]);
  function save(drafts: Preview[], tried: boolean) {
    if (!drafts.length) sessionStorage.removeItem(storageKey);
    else
      sessionStorage.setItem(
        storageKey,
        JSON.stringify({
          keys: drafts.map((p) => p.task.request_key),
          attempted: tried,
        }),
      );
  }
  async function preview() {
    setBusy(true);
    setError("");
    try {
      const drafts = await Promise.all(
        selected.map((target) =>
          call<Preview>({
            action: "preview",
            conversation_id: chat,
            target,
            instructions,
            materials: overrides[target] ?? materials,
            version: "1",
            request_key: crypto.randomUUID(),
          }),
        ),
      );
      setPreviews(drafts);
      setResults({});
      save(drafts, false);
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }
  async function send() {
    setBusy(true);
    setError("");
    try {
      save(previews, true);
      setAttempted(true);
      const result = await call<{ items: Delivery[] }>({
        action: "send_batch",
        conversation_id: chat,
        items: previews.map((p) => ({
          request_key: p.task.request_key,
          hash: p.hash,
        })),
      });
      const pending = previews.filter(
        (p) =>
          !result.items.find((i) => i.request_key === p.task.request_key)?.sent,
      );
      setPreviews(pending);
      setResults(
        Object.fromEntries(
          result.items.filter((i) => !i.sent).map((i) => [i.request_key, i]),
        ),
      );
      save(pending, true);
      await onSent();
      if (!pending.length) onClose();
    } catch (e) {
      setError(
        (e as Error).message + "；请沿用本批请求重试，已发送项不会重复执行。",
      );
    } finally {
      setBusy(false);
    }
  }
  async function repreview(prior: Preview) {
    setBusy(true);
    setError("");
    try {
      const value = await call<{ targets: Target[] }>({ action: "targets" });
      setTargets(value.targets);
      if (!value.targets.some((t) => t.core_id === prior.target && t.eligible))
        throw new Error("此 Core 尚不可接收，请核实它的接单状态。");
      const { instructions, materials, version } = prior.task;
      const next = await call<Preview>({
        action: "preview",
        conversation_id: chat,
        target: prior.target,
        instructions,
        materials,
        version,
        request_key: prior.task.request_key,
      });
      const drafts = previews.map((p) => (p === prior ? next : p));
      setPreviews(drafts);
      setResults((value) => {
        const remaining = { ...value };
        delete remaining[prior.task.request_key];
        return remaining;
      });
      save(drafts, true);
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }
  return (
    <Dialog
      open
      onOpenChange={(v) => {
        if (!v && !busy) onClose();
      }}
    >
      <DialogContent className="management-dialog">
        <DialogHeader>
          <DialogTitle>
            {previews.length ? "逐项确认外发材料" : "交给 Core 核对"}
          </DialogTitle>
          <DialogDescription>
            每个 Core 独立执行并回传结果。收件不会自动调用模型或发送到渠道。
          </DialogDescription>
        </DialogHeader>
        {error && <p role="alert">{error}</p>}
        {previews.length ? (
          <>
            {previews.map((p) => (
              <section className="mailbox-card" key={p.task.request_key}>
                <strong>
                  {targets.find((t) => t.core_id === p.target)?.name ||
                    p.target}{" "}
                  ·{" "}
                  {{ local: "本机", official: "官方", relay: "中转" }[
                    p.model_source
                  ] || p.model_source}
                </strong>
                <small>
                  {" "}
                  材料版本 {p.task.version} · 委派{" "}
                  {p.task.request_key.slice(0, 12)}
                </small>
                <pre className="mailbox-preview">
                  {p.task.instructions}
                  {"\n\n"}
                  {p.task.materials}
                </pre>
                {results[p.task.request_key]?.reason && (
                  <p role="status">{results[p.task.request_key].reason}</p>
                )}
                {results[p.task.request_key]?.repreview && (
                  <Button
                    variant="outline"
                    disabled={busy}
                    onClick={() => void repreview(p)}
                  >
                    重新预览此项
                  </Button>
                )}
              </section>
            ))}
            <Button
              disabled={
                busy ||
                previews.some((p) => results[p.task.request_key]?.repreview)
              }
              onClick={() => void send()}
            >
              {busy
                ? "正在处理…"
                : attempted
                  ? "确认并提交剩余项"
                  : "一次确认并发出"}
            </Button>
            {!attempted && (
              <Button
                variant="ghost"
                disabled={busy}
                onClick={() => {
                  setPreviews([]);
                  save([], false);
                }}
              >
                返回编辑
              </Button>
            )}
          </>
        ) : (
          <>
            <fieldset>
              <legend>接收 Core</legend>
              {targets.map((t) => (
                <label className="management-check" key={t.core_id}>
                  <input
                    type="checkbox"
                    checked={selected.includes(t.core_id)}
                    disabled={!t.eligible || busy}
                    onChange={(e) =>
                      setSelected((prior) =>
                        e.target.checked
                          ? [...prior, t.core_id]
                          : prior.filter((id) => id !== t.core_id),
                      )
                    }
                  />
                  {t.name} · {t.eligible ? "可接收" : `不可接收：${t.reason}`}
                </label>
              ))}
            </fieldset>
            {!busy && !targets.length && (
              <p>尚无已登记的其他 Core，请先创建并接入。</p>
            )}
            {!busy &&
              members.some((id) => !targets.some((t) => t.core_id === id)) && (
                <Button variant="ghost" onClick={onSingle}>
                  单目标委派
                </Button>
              )}
            <label>
              核对任务
              <textarea
                value={instructions}
                onChange={(e) => setInstructions(e.target.value)}
              />
            </label>
            <label>
              准备交出的材料
              <textarea
                value={materials}
                onChange={(e) => setMaterials(e.target.value)}
              />
            </label>
            {selected.map((id) => (
              <details key={id}>
                <summary>
                  {targets.find((t) => t.core_id === id)?.name}{" "}
                  的单独材料（可选）
                </summary>
                <label>
                  此 Core 的材料
                  <textarea
                    value={overrides[id] ?? materials}
                    onChange={(e) =>
                      setOverrides((v) => ({ ...v, [id]: e.target.value }))
                    }
                  />
                </label>
              </details>
            ))}
            <Button
              disabled={
                busy ||
                selected.length === 0 ||
                selected.length > 16 ||
                !instructions.trim()
              }
              onClick={() => void preview()}
            >
              逐项预览确切材料
            </Button>
          </>
        )}
      </DialogContent>
    </Dialog>
  );
}
