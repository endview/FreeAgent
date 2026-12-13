import { useState } from "react";
import { Button } from "@/components/ui/button";
import { api } from "@/lib/api/client";

type Info = {
  source?: string;
  revision: number;
  models?: string[];
  default?: string;
  operation?: string;
  preview?: string;
  code?: string;
  applied?: boolean;
};
type Node = { core_id: string; name: string };
export function PeerModels({ chat }: { chat: string }) {
  const [peers, list] = useState<Node[]>([]),
    [self, identify] = useState("");
  const [access, setAccess] = useState<Info>(),
    [source, allow] = useState(""),
    [target, change] = useState("");
  const [model, pick] = useState(""),
    [read, inspect] = useState<Info>(),
    [pending, preview] = useState<Info>();
  const [busy, lock] = useState(false),
    [msg, show] = useState("");
  async function run(job: () => Promise<void>) {
    lock(true);
    show("");
    try {
      await job();
    } catch (e) {
      show(String(e));
    } finally {
      lock(false);
    }
  }
  async function load() {
    const info = await api<{ core_id: string; nodes: Node[] }>(
      "attach/members",
      { action: "peers" },
    );
    list(info.nodes || []);
    identify(info.core_id);
    const current = await api<Info>("attach/peer-model", {
      action: "permission",
      target: info.core_id,
    });
    setAccess(current);
    allow(current.source || "");
  }
  const options = peers.map((p) => (
    <option key={p.core_id} value={p.core_id}>
      {p.name || "默认 Core"} · {p.core_id.slice(-8)}
    </option>
  ));
  async function contact(action: string) {
    const value = await api<Info>("attach/manage-peer", {
      action,
      conversation_id: chat,
      target,
      model,
      revision: read?.revision,
      operation: pending?.operation,
      code: pending?.code,
    });
    if (action === "models") {
      inspect(value);
      pick(value.default || "");
    }
    if (action === "plan") preview(value);
    if (action === "confirm") {
      show(value.applied ? "目标已生效：" + value.default : "待核实");
      preview(undefined);
      inspect(undefined);
    }
  }

  return (
    <details
      onToggle={(e) => {
        if (e.currentTarget.open) void run(load);
      }}
    >
      <summary>同机 Core · 默认模型</summary>
      {msg && <p role="status">{msg}</p>}
      {access && (
        <>
          <label>
            允许管理本 Core 默认模型的来源
            <select
              disabled={busy}
              value={source}
              onChange={(e) => allow(e.target.value)}
            >
              <option value="">不允许</option>
              {options}
            </select>
          </label>
          <Button
            variant="outline"
            disabled={busy || source === (access.source || "")}
            onClick={() =>
              void run(async () => {
                const result = await api<Info>("attach/peer-model", {
                  action: "grant",
                  source,
                  target: self,
                  revision: access.revision,
                });
                setAccess(result);
                show(source ? "已授权" : "已撤销");
              })
            }
          >
            {source ? "确认授权" : "撤销授权"}
          </Button>
          <label>
            我要管理的目标
            <select
              value={target}
              disabled={busy}
              onChange={(e) => {
                change(e.target.value);
                inspect(undefined);
                preview(undefined);
                show("");
              }}
            >
              <option value="">选择 Core</option>
              {options}
            </select>
          </label>
          <Button
            variant="outline"
            disabled={busy || !target || !chat}
            onClick={() => {
              inspect(undefined);
              preview(undefined);
              void run(() => contact("models"));
            }}
          >
            读取目标模型
          </Button>
          {read && (
            <>
              <label>
                目标默认模型
                <select
                  disabled={busy}
                  value={model}
                  onChange={(e) => {
                    pick(e.target.value);
                    preview(undefined);
                  }}
                >
                  {read.models?.map((m) => (
                    <option key={m}>{m}</option>
                  ))}
                </select>
              </label>
              {pending ? (
                <>
                  <p>{pending.preview}</p>
                  <Button
                    disabled={busy}
                    onClick={() => void run(() => contact("confirm"))}
                  >
                    确认修改目标
                  </Button>
                </>
              ) : (
                <Button
                  disabled={busy || !model || read.default === model}
                  onClick={() => void run(() => contact("plan"))}
                >
                  预览目标变更
                </Button>
              )}
            </>
          )}
        </>
      )}
    </details>
  );
}
