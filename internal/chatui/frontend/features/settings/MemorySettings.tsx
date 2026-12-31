import { useRef, useState } from "react";
import { ChevronRight, Pin, Notebook } from "lucide-react";
import { useResourceList } from "./ResourceList";
import { useActionDialog } from "@/components/ActionDialog";
import { api } from "@/lib/api/client";
import { useRuntime } from "@/lib/store/runtime";
import { clearFormDraft } from "@/lib/drafts";
import { Button } from "@/components/ui/button";
import { Choice } from "@/components/Choice";
import { Field, Result, useFormDraft } from "./shared";

interface Memory {
  id: string;
  title: string;
  body: string;
  revision: number;
  state: string;
  scope: { kind: string; owner?: string; project?: boolean };
  pinned?: { scope: string };
}
export default function MemorySettings() {
  const state = useRuntime();
  if (!state.selected) return <p className="settings-intro">尚未选择对话。</p>;
  return <MemoryEditor key={state.selected} chat={state.selected} />;
}
function MemoryEditor({ chat }: { chat: string }) {
  const { ask, dialog } = useActionDialog(chat);
  const [entries, setEntries] = useState<Memory[] | null>(null),
    [busy, setBusy] = useState(false),
    [error, setError] = useState(""),
    [pinScope, setPinScope] = useState("conversation");
  const editor = useRef<HTMLInputElement>(null);
  const [expanded, setExpanded] = useState("");
  const list = useResourceList(
    entries ?? [],
    "Memory 标题",
    (item) => item.title,
    [
      ["已固定", (item) => !!item.pinned],
      ["已启用", (item) => item.state === "active"],
      ["已停用", (item) => item.state === "disabled"],
    ],
  );
  const [form, change] = useFormDraft("memory:" + chat, {
    request_key: crypto.randomUUID(),
    pending: false,
    id: "",
    revision: 0,
    title: "",
    body: "",
  });
  async function readEntry(item: Memory) {
    const full = await api<Memory>("attach/memory", {
      command: "read",
      conversation_id: chat,
      scope_kind: "private",
      entries: [item.id],
    });
    setEntries(
      (current) =>
        current?.map((entry) => (entry.id === full.id ? full : entry)) || null,
    );
    return full;
  }
  async function read() {
    setEntries(
      await api<Memory[]>("attach/memory", {
        command: "list",
        conversation_id: chat,
        scope_kind: "private",
        limit: 64,
      }),
    );
  }
  async function perform(action: () => Promise<void>) {
    setBusy(true);
    setError("");
    try {
      await action();
      if (action !== read) await read();
    } catch (error) {
      setError((error as Error).message);
    } finally {
      setBusy(false);
    }
  }
  return (
    <>
      <p className="settings-intro">固定内容：每条最多 2 KiB，共 8 KiB。</p>
      <Button
        variant="outline"
        disabled={busy}
        onClick={() => void perform(read)}
      >
        读取当前对话 Memory
      </Button>
      {dialog}
      <p role="status" className="form-hint">
        {busy
          ? "正在更新 Memory…"
          : error
            ? "操作失败，请重新读取。"
            : entries === null
              ? "尚未读取当前对话的 Memory。"
              : !entries.length
                ? "当前对话暂无 Memory。"
                : ""}
      </p>
      {entries && list.controls}
      {list.rows.map((item) => (
        <article className="settings-section resource-record" key={item.id}>
          <h2>
            <button
              className="resource-summary"
              type="button"
              aria-expanded={expanded === item.id}
              onClick={() => setExpanded(expanded === item.id ? "" : item.id)}
            >
              {item.pinned ? <Pin size={17} /> : <Notebook size={17} />}
              <strong>{item.title}</strong>
              <span>{item.pinned ? "已固定" : "未固定"}</span>
              <span>
                {item.state === "active"
                  ? "已启用"
                  : item.state === "disabled"
                    ? "已停用"
                    : item.state}
              </span>
              <span>版本 {item.revision}</span>
              <ChevronRight size={16} />
            </button>
          </h2>
          {expanded === item.id && (
            <div className="resource-detail">
              {item.pinned && (
                <p className="form-hint">固定到 {item.pinned.scope}</p>
              )}
              <details
                onToggle={(event) => {
                  if (event.currentTarget.open && item.body === undefined)
                    void readEntry(item).catch((error) =>
                      setError(error.message),
                    );
                }}
              >
                <summary>查看内容</summary>
                <pre className="settings-output">{item.body}</pre>
              </details>
              <div className="provider-actions">
                <Button
                  variant="ghost"
                  disabled={busy}
                  onClick={() =>
                    void perform(async () => {
                      const full = await readEntry(item);
                      change({
                        request_key: crypto.randomUUID(),
                        pending: false,
                        id: full.id,
                        revision: full.revision,
                        title: full.title,
                        body: full.body,
                      });
                      editor.current?.focus();
                    })
                  }
                >
                  编辑
                </Button>
                {[
                  [
                    item.pinned ? "unpin" : "pin",
                    item.pinned ? "取消固定" : "固定",
                  ],
                  [
                    item.state === "active" ? "disable" : "enable",
                    item.state === "active" ? "停用" : "启用",
                  ],
                  ["delete", "删除"],
                ].map(([command, label]) => (
                  <Button
                    variant="ghost"
                    disabled={busy}
                    key={command}
                    onClick={async () => {
                      if (
                        (await ask({
                          title: label + " Memory",
                          description: `${label}“${item.title}”，版本 ${item.revision}${command === "pin" ? `，范围 ${pinScope}` : ""}？`,
                          confirm: label,
                        })) !== null
                      )
                        void perform(async () => {
                          await api("attach/memory", {
                            command,
                            conversation_id: chat,
                            scope_kind: item.scope.kind,
                            owner: item.scope.owner,
                            personal: !item.scope.project,
                            entries: [item.id],
                            expected_revision: item.revision,
                            pin_scope: pinScope,
                            yes: true,
                            request_key: crypto.randomUUID(),
                          });
                        });
                    }}
                  >
                    {label}
                  </Button>
                ))}
              </div>
            </div>
          )}
        </article>
      ))}
      <Field label="固定范围">
        <Choice
          label="固定范围"
          value={pinScope}
          options={[
            ["conversation", "当前对话"],
            ["workspace", "当前工作区"],
            ["global", "全局"],
          ]}
          onChange={setPinScope}
        />
      </Field>
      <form
        className="settings-section"
        onSubmit={async (event) => {
          event.preventDefault();
          if (
            (await ask({
              title: "确认保存 Memory",
              description: `保存“${form.title}”到当前对话 Memory？保存不会自动固定。`,
              confirm: "保存",
            })) === null
          )
            return;
          void perform(async () => {
            change({ ...form, pending: true });
            await api("attach/memory", {
              command: form.id ? "update" : "save",
              ...(form.id
                ? {
                    entries: [form.id],
                    expected_revision: form.revision,
                    title_provided: true,
                  }
                : {}),
              conversation_id: chat,
              scope_kind: "private",
              kind: "background",
              title: form.title,
              body: form.body,
              yes: true,
              request_key: form.request_key,
            });
            change({
              request_key: crypto.randomUUID(),
              pending: false,
              id: "",
              revision: 0,
              title: "",
              body: "",
            });
            clearFormDraft("memory:" + chat);
          });
        }}
      >
        {form.pending && (
          <p className="form-hint">
            上次保存结果尚未核对。可直接重试原内容；如果要修改内容，请先读取
            Memory 列表核对是否已保存。
          </p>
        )}
        <h2>
          {form.id ? `编辑 Memory（版本 ${form.revision}）` : "保存 Memory"}
        </h2>
        <fieldset disabled={busy}>
          <Field label="Memory 标题">
            <input
              ref={editor}
              required
              maxLength={256}
              value={form.title}
              readOnly={form.pending}
              onChange={(event) =>
                change({ ...form, title: event.target.value })
              }
            />
          </Field>
          <Field label="Memory 正文">
            <textarea
              required
              rows={6}
              maxLength={65536}
              value={form.body}
              readOnly={form.pending}
              onChange={(event) =>
                change({ ...form, body: event.target.value })
              }
            />
          </Field>
          <Button type="submit">确认保存 Memory</Button>
          {form.pending && (
            <Button
              type="button"
              variant="outline"
              onClick={async () => {
                if (
                  (await ask({
                    title: "重新编辑",
                    description:
                      "上次保存可能已经生效。解锁后将作为一次新操作。",
                    confirm: "重新编辑",
                  })) === null
                )
                  return;
                change({
                  ...form,
                  pending: false,
                  request_key: crypto.randomUUID(),
                });
              }}
            >
              已核对，重新编辑
            </Button>
          )}
        </fieldset>
      </form>
      <Result error={error} />
    </>
  );
}
