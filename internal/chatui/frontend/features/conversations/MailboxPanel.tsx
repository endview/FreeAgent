import { useEffect, useState } from "react";
import { Box, ListChecks, Workflow } from "lucide-react";
import { TraceCanvas } from "./TraceCanvas";
import { api } from "@/lib/api/client";
import { useRuntime, report, loadSnapshot } from "@/lib/store/runtime";
import { Button } from "@/components/ui/button";
import { Choice } from "@/components/Choice";
import { CoordinationPanel } from "./CoordinationPanel";
import { DelegateCores } from "./DelegateCores";
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogDescription,
} from "@/components/ui/dialog";

interface Result {
  state: string;
  reason?: string;
  text: string;
  evidence: { path: string; line?: number; offset?: number; text: string }[];
}
interface Outgoing {
  plan_id?: string;
  cancel?: boolean;
  request_key: string;
  target: string;
  state: string;
  delivered: boolean;
  started: boolean;
  muted: boolean;
  task: { instructions: string };
  result?: Result;
}
interface Preview {
  target: string;
  model_source: string;
  task: {
    request_key: string;
    instructions: string;
    materials: string;
    version: string;
  };
  hash: string;
}
interface Status {
  settings: {
    revision: number;
    enabled: boolean;
    space_id: string;
    directory: string;
    sample: string;
  };
  members: { core_id: string; model_source: string }[] | null;
  warnings?: { code: string; run_id: string }[];
  outgoing: Outgoing[];
  bindings: {
    sender: string;
    request_key: string;
    state: string;
    reason?: string;
    conversation_id?: string;
  }[];
}
const command = <T,>(body: Record<string, unknown>) =>
  api<T>("attach/mailbox", body);

const modelSource = (source: string) =>
  ({ local: "本机", official: "官方", relay: "中转" })[source] || source;
const incomingState = (state: string, reason?: string) =>
  ({
    mailbox_interrupted: "失败 · 已中断",
    mailbox_limit_reached: "失败 · 已达上限",
    receiver_closed: "失败 · 已关闭接单",
    receiver_disabled: "失败 · 未开启接单",
    receiver_queue_full: "失败 · 排队已满",
    local_stop: "已停止",
    cancelled_before_start: "已停止 · 未执行",
  })[reason || ""] ||
  {
    queued: "进行中 · 排队中",
    running: "进行中 · 执行中",
    completed: "已完成",
    failed: "失败",
    abandoned: "已停止",
  }[state] ||
  "需要核对";

function caption(item: Outgoing) {
  if (item.state === "abandoned" && !item.result) return "已停止 · 未寄出";
  if (item.result?.reason === "mailbox_interrupted") return "失败 · 已中断";
  if (item.result?.reason === "mailbox_limit_reached") return "失败 · 已达上限";
  if (
    item.result?.reason?.startsWith("receiver_") ||
    item.result?.reason === "not_started"
  )
    return "失败 · 未执行";
  if (item.result)
    return item.result.state === "completed"
      ? "已完成"
      : item.result.state === "abandoned"
        ? "已停止"
        : "失败 · 执行未完成";
  if (item.cancel) return "已请求取消 · 等待回执";
  return item.started
    ? "进行中 · 执行中"
    : item.delivered
      ? "进行中 · 已收件"
      : "进行中 · 对方未确认取件";
}

export function MailboxPanel({
  chat,
  onOpenChat,
  multi,
  closeDelegate,
}: {
  chat: string;
  onOpenChat: (id: string) => void;
  multi: boolean;
  closeDelegate: () => void;
}) {
  const runtime = useRuntime();
  const [status, setStatus] = useState<Status | null>(null);
  const [canvas, showCanvas] = useState(false);
  const [open, setOpen] = useState(false),
    [busy, setBusy] = useState(false);
  const [target, setTarget] = useState(""),
    [instructions, setInstructions] = useState(""),
    [materials, setMaterials] = useState("");
  const [preview, setPreview] = useState<Preview | null>(null),
    [error, setError] = useState("");
  const [space, setSpace] = useState<string | null>(null),
    [directory, setDirectory] = useState<string | null>(null),
    [sample, setSample] = useState<string | null>(null);
  const [settingsRevision, setSettingsRevision] = useState<
    number | undefined
  >();
  useEffect(() => {
    let live = true;
    const read = () =>
      command<Status>({ action: "status", conversation_id: chat })
        .then((value) => {
          if (live) setStatus(value);
        })
        .catch((error) => {
          if (live) setError(String(error));
        });
    void read();
    const timer = setInterval(read, 3000);
    return () => {
      live = false;
      clearInterval(timer);
    };
  }, [chat]);
  async function perform(
    action: string,
    request = "",
    extra: Record<string, unknown> = {},
  ) {
    setBusy(true);
    setError("");
    try {
      const value = await command<Preview>({
        action,
        expected_revision: settingsRevision ?? status?.settings.revision ?? 0,
        request_key: request,
        conversation_id: chat,
        ...extra,
      });
      if (action === "preview" || action === "redelegate") {
        setPreview(value);
        setTarget(value.target);
        setInstructions(value.task.instructions);
        setMaterials(value.task.materials);
        setOpen(true);
      } else if (action === "send") {
        setPreview(null);
        setInstructions("");
        setMaterials("");
        setOpen(false);
      }
      if (action === "configure") {
        setSettingsRevision(undefined);
        setSpace(null);
        setDirectory(null);
        setSample(null);
      }
      setStatus(
        await command<Status>({ action: "status", conversation_id: chat }),
      );
      if (action === "summarize" || action === "summarize_plan")
        await loadSnapshot(chat);
    } catch (error) {
      setError(String(error));
      report(error);
    } finally {
      setBusy(false);
    }
  }
  const plans = new Map<string, Outgoing[]>();
  for (const item of status?.outgoing ?? []) {
    if (!item.plan_id) continue;
    const batch = plans.get(item.plan_id) ?? [];
    batch.push(item);
    plans.set(item.plan_id, batch);
  }
  return (
    <section className="mailbox-panel" aria-label="Core 委派">
      <div className="mailbox-heading">
        <strong>Core 委派</strong>
        {!!status?.outgoing.length && (
          <Button variant="ghost" onClick={() => showCanvas(true)}>
            <Workflow size={15} />
            协作图
          </Button>
        )}
      </div>
      {canvas && !!status?.outgoing.length && (
        <Dialog open onOpenChange={showCanvas}>
          <DialogContent className="collaboration-dialog">
            <DialogHeader>
              <DialogTitle>多 Core 协作</DialogTitle>
              <DialogDescription>
                本会话委派 {status.outgoing.length} · 收到结果{" "}
                {status.outgoing.filter((item) => item.result).length}
              </DialogDescription>
            </DialogHeader>
            <TraceCanvas
              hub="当前 Core"
              nodes={status.outgoing.map((item) => ({
                id: item.request_key,
                title: item.target,
                subtitle: item.task.instructions,
                icon: <Box size={16} />,
                label: caption(item),
                status:
                  item.result?.state === "completed"
                    ? "done"
                    : item.state === "abandoned"
                      ? "stopped"
                      : item.result
                        ? "failed"
                        : item.started
                          ? "running"
                          : "pending",
              }))}
              detail={(index) => {
                const task = status.outgoing[index];
                return (
                  <div className="delegation-detail">
                    <strong>{task.task.instructions}</strong>
                    <code>{task.target}</code>
                    <p>{caption(task)}</p>
                    {task.result && (
                      <pre>{task.result.text || task.result.reason}</pre>
                    )}
                    {task.result?.evidence?.map((e, i) => (
                      <blockquote key={i}>
                        <code>
                          {e.path}
                          {e.line ? ":" + e.line : ""}
                        </code>
                        <pre>{e.text}</pre>
                      </blockquote>
                    ))}
                    <Button
                      variant="outline"
                      onClick={() => {
                        showCanvas(false);
                        requestAnimationFrame(() =>
                          document
                            .querySelector<HTMLElement>(
                              `[data-delegation="${CSS.escape(task.request_key)}"]`,
                            )
                            ?.scrollIntoView({ block: "center" }),
                        );
                      }}
                    >
                      返回委派卡片
                    </Button>
                  </div>
                );
              }}
            />
          </DialogContent>
        </Dialog>
      )}
      {error && <p role="alert">{error}</p>}
      {status?.warnings?.map((warning) => (
        <p role="status" key={warning.run_id}>
          {warning.code === "mailbox_missing_final_result"
            ? "有委派已结束，但缺少最终结果信。请在本机核对执行记录。"
            : warning.code}
          <code> {warning.run_id.slice(0, 12)}</code>
        </p>
      ))}
      {status?.outgoing.map((item) => {
        const plan = item.plan_id && plans.get(item.plan_id);
        const batch = plan && plan.length > 1 ? plan : undefined;
        const received =
          batch
            ?.filter((task) => task.result)
            .map((task) => task.request_key) ?? [];
        return (
          <div key={item.request_key} className="mailbox-assignment">
            {batch && batch[0] === item && (
              <div className="mailbox-heading mailbox-plan">
                <strong aria-live="polite">
                  并行核对 · 已收 {received.length}/{batch.length}
                </strong>
                <Button
                  variant="outline"
                  disabled={busy || !received.length}
                  onClick={() =>
                    void perform("summarize_plan", "", {
                      plan_id: item.plan_id,
                      received,
                    })
                  }
                >
                  <ListChecks size={16} />
                  {received.length === batch.length
                    ? "汇总全部结果"
                    : "汇总已收结果"}
                </Button>
              </div>
            )}
            <article
              className="mailbox-card"
              data-delegation={item.request_key}
            >
              <div className="mailbox-heading">
                <strong>{item.task.instructions}</strong>
                <span
                  className={
                    item.result?.state === "completed"
                      ? "mailbox-success"
                      : "mailbox-status"
                  }
                >
                  {caption(item)}
                </span>
              </div>
              <small>
                交给 {item.target.slice(0, 12)} · {item.request_key.slice(-12)}
                {item.muted && !item.result && " · 不再提醒"}
              </small>
              {item.result && (
                <>
                  <pre>{item.result.text || item.result.reason}</pre>
                  <details>
                    <summary>
                      实际读取的证据（{item.result.evidence?.length || 0}）
                    </summary>
                    {item.result.evidence?.map((e, i) => (
                      <blockquote key={i}>
                        <code>
                          {e.path}
                          {e.line ? `:${e.line}` : ` · 字节 ${e.offset || 0}`}
                        </code>
                        <pre>{e.text}</pre>
                      </blockquote>
                    ))}
                  </details>
                </>
              )}
              <div className="mailbox-actions">
                {!item.result && !item.cancel && item.state !== "abandoned" && (
                  <>
                    <Button
                      variant="outline"
                      disabled={busy}
                      onClick={() => void perform("resend", item.request_key)}
                    >
                      重新寄出
                    </Button>
                    <Button
                      variant="ghost"
                      disabled={busy}
                      onClick={() => void perform("cancel", item.request_key)}
                    >
                      请求取消
                    </Button>
                    {!item.muted && (
                      <Button
                        variant="ghost"
                        disabled={busy}
                        onClick={() => void perform("mute", item.request_key)}
                      >
                        不再等待
                      </Button>
                    )}
                  </>
                )}
                {!item.result && item.state === "abandoned" && (
                  <Button
                    variant="outline"
                    disabled={busy}
                    onClick={() => void perform("redelegate", item.request_key)}
                  >
                    重新委派
                  </Button>
                )}
                {item.result && (
                  <>
                    <Button
                      disabled={busy}
                      onClick={() =>
                        void perform("summarize", item.request_key)
                      }
                    >
                      {batch ? "仅汇总这份" : "汇总结果"}
                    </Button>
                    {item.result.state !== "completed" && (
                      <Button
                        variant="outline"
                        disabled={busy}
                        onClick={() =>
                          void perform("redelegate", item.request_key)
                        }
                      >
                        重新委派
                      </Button>
                    )}
                  </>
                )}
              </div>
            </article>
          </div>
        );
      })}
      <details
        onFocusCapture={() => {
          if (settingsRevision === undefined)
            setSettingsRevision(status?.settings.revision ?? 0);
        }}
      >
        <summary>本 Core 的接单与受限任务</summary>
        {settingsRevision !== undefined &&
          status &&
          settingsRevision !== status.settings.revision && (
            <p role="status">
              接单设置已变更。当前目录：{status.settings.directory || "未登记"}
              。
              <Button
                variant="outline"
                onClick={() => setSettingsRevision(status.settings.revision)}
              >
                核对后更新保存基准
              </Button>
            </p>
          )}
        <p>
          {status?.settings.enabled ? "已开启接单" : "未开启接单"} ·
          收件持续进行，一次执行一项。
        </p>
        {status?.bindings.map((item) => (
          <div
            className="mailbox-heading"
            key={`${item.sender}/${item.request_key}`}
          >
            <span>
              来自 {item.sender.slice(0, 12)} ·{" "}
              {incomingState(item.state, item.reason)}
            </span>
            {item.conversation_id && (
              <Button
                variant="ghost"
                onClick={() => onOpenChat(item.conversation_id!)}
              >
                查看受限会话
              </Button>
            )}
          </div>
        ))}
        <Choice
          label="专用本地空间"
          value={space ?? status?.settings.space_id ?? ""}
          onChange={setSpace}
          options={runtime.spaces
            .filter((s) => s.source === "local" && s.id !== "local")
            .map((s) => [s.id, s.title])}
        />
        <label>
          工作区内报告目录
          <input
            value={directory ?? status?.settings.directory ?? ""}
            onChange={(e) => setDirectory(e.target.value)}
          />
        </label>
        <label>
          UTF-8 报告样本（工作区相对路径）
          <input
            value={sample ?? status?.settings.sample ?? ""}
            onChange={(e) => setSample(e.target.value)}
          />
        </label>
        <div className="mailbox-actions">
          <Button
            variant="outline"
            disabled={busy}
            onClick={() => void perform("activate")}
          >
            激活已保存的配对
          </Button>
          <Button
            disabled={busy}
            onClick={() =>
              void perform("configure", "", {
                space_id: space ?? status?.settings.space_id,
                directory: directory ?? status?.settings.directory,
                sample: sample ?? status?.settings.sample,
                enabled: true,
              })
            }
          >
            检查并开启接单
          </Button>
          <Button
            variant="outline"
            disabled={busy}
            onClick={() => void perform("configure", "", { enabled: false })}
          >
            关闭接单
          </Button>
        </div>
      </details>
      <CoordinationPanel chat={chat} members={status?.members || []} />
      {multi && (
        <DelegateCores
          chat={chat}
          members={(status?.members || []).map((m) => m.core_id)}
          onClose={closeDelegate}
          onSingle={() => {
            closeDelegate();
            setPreview(null);
            setOpen(true);
          }}
          onSent={async () =>
            setStatus(
              await command<Status>({
                action: "status",
                conversation_id: chat,
              }),
            )
          }
        />
      )}
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent className="management-dialog">
          <DialogHeader>
            <DialogTitle>
              {preview ? "确认外发材料" : "交给另一 Core 核对"}
            </DialogTitle>
            <DialogDescription>
              仅限本机、同一管理员的 Core。结果收妥后由你决定是否汇总。
            </DialogDescription>
          </DialogHeader>
          {preview ? (
            <>
              <p>
                目标 {preview.target} · 模型来源{" "}
                {modelSource(preview.model_source)}
              </p>
              <h3>任务与材料 · 版本 {preview.task.version}</h3>
              <pre className="mailbox-preview">
                {preview.task.instructions}
                {"\n\n"}
                {preview.task.materials}
              </pre>
              <Button
                disabled={busy}
                onClick={() =>
                  void perform("send", preview.task.request_key, {
                    hash: preview.hash,
                  })
                }
              >
                确认并发出
              </Button>
              <Button
                variant="ghost"
                disabled={busy}
                onClick={() => setPreview(null)}
              >
                返回编辑
              </Button>
            </>
          ) : (
            <>
              <Choice
                label="目标 Core"
                value={target}
                onChange={setTarget}
                options={(status?.members || []).map((m) => [
                  m.core_id,
                  `${m.core_id.slice(0, 12)} · ${modelSource(m.model_source)}`,
                ])}
              />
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
              <Button
                disabled={busy || !target || !instructions.trim()}
                onClick={() =>
                  void perform("preview", "", {
                    target,
                    instructions,
                    materials,
                    version: "1",
                  })
                }
              >
                预览确切材料
              </Button>
            </>
          )}
        </DialogContent>
      </Dialog>
    </section>
  );
}
