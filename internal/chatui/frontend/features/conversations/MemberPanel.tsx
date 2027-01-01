import { useState } from "react";
import { PeerModels } from "./PeerModels";
import {
  UsersRound,
  Plus,
  Pencil,
  MessageSquarePlus,
  GitFork,
  ChevronLeft,
} from "lucide-react";
import { api } from "@/lib/api/client";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogDescription,
} from "@/components/ui/dialog";
import { MemberMark, professional } from "../instances/Avatar";
import { loadSnapshot, useRuntime } from "@/lib/store/runtime";

type Member = {
  id?: string;
  name: string;
  role?: string;
  avatar?: string;
  model?: string;
  directory?: string;
  write?: boolean;
  network?: boolean;
  command?: boolean;
  integrations?: boolean;
  revision?: number;
  disabled?: boolean;
  archived?: boolean;
};
type Roster = { members: Member[]; revision: number; enabled: boolean };
type Review = {
  parent: string;
  state: string;
  rows: {
    id: string;
    name: string;
    text: string;
    status: string;
    evidence?: { path: string }[];
  }[];
};
const send = <T,>(body: Record<string, unknown>) =>
  api<T>("attach/members", body);
export function MemberPanel({
  chat,
  openChat,
  settings,
}: {
  settings?: boolean;
  chat: string;
  openChat: (id: string) => Promise<void>;
}) {
  const runtime = useRuntime();
  const [open, show] = useState(false),
    [busy, setBusy] = useState(false),
    [message, note] = useState("");
  const [list, set] = useState<Roster>(),
    [current, select] = useState(""),
    [draft, edit] = useState<Member>();
  const [pending, confirm] = useState<Record<string, unknown>>();
  const [targets, choose] = useState<string[]>([]),
    [prompt, write] = useState(""),
    [result, report] = useState<Review>();
  const [key, newKey] = useState("");
  const [external, connect] = useState<string[]>([]);
  const [search,setSearch]=useState(false)
  const [expose, setExpose] = useState(false);
  const [account, setAccount] = useState(false);
  async function act(job: () => Promise<void>) {
    setBusy(true);
    note("");
    try {
      await job();
    } catch (e) {
      note(String(e));
    } finally {
      setBusy(false);
    }
  }
  async function load() {
    const data = await send<{
      roster: Roster;
      external?: string[];
      current: string;
      latest: string;
    }>({
      action: "list",
      conversation_id: chat,
    });
    set(data.roster);
    connect(data.external || []);
    select(data.current);
    report(
      data.latest
        ? await send<Review>({
            action: "report",
            conversation_id: chat,
            request_key: data.latest,
          })
        : undefined,
    );
  }
  async function preview(body: Record<string, unknown>) {
    const c = { ...body, revision: list?.revision };
    const { digest } = await send<{ digest: string }>(c);
    confirm({ ...c, digest });
  }

  const profile = list?.members.find((m) => m.id === current);
  const active = list?.members.filter((m) => !m.archived && !m.disabled) ?? [];
  const names = targets.map((id) => active.find((m) => m.id === id)?.name);
  async function start() {
    const request = key || crypto.randomUUID();
    newKey(request);
    const value = await send<Review>({
      action: "review",
      request_key: request,
      conversation_id: chat,
      targets,
      prompt,
      revision: list?.revision,
    });
    report(value);
    await loadSnapshot(chat);
  }
  return (
    <>
      <button
        type="button"
        className={settings ? "settings-nav-item" : undefined}
        aria-label="管理成员"
        title="管理成员"
        onClick={() => {
          show(true);
          void act(load);
        }}
      >
        <UsersRound size={16} />
        管理成员
      </button>
      <Dialog
        open={open}
        onOpenChange={(v) => {
          show(v);
          if (!v) {
            edit(undefined);
            confirm(undefined);
          }
        }}
      >
        <DialogContent className="management-dialog member-panel">
          <DialogHeader>
            <DialogTitle>
              {pending
                ? "核对变更"
                : draft
                  ? draft.id
                    ? "编辑成员"
                    : "新建成员"
                  : "成员"}
            </DialogTitle>
            <DialogDescription>
              当前对话 · {profile?.name || "默认助手"}
            </DialogDescription>
          </DialogHeader>
          {message && <div role="alert">{message}</div>}
          {busy && <span role="status">正在处理…</span>}
          {pending ? (
            <>
              <div className="member-check">
                {draft ? (
                  <>
                    <strong>{draft.name}</strong>
                    <span>
                      {draft.model || "继承 Core 默认模型"} ·{" "}
                      {draft.directory
                        ? "目录 " + draft.directory
                        : "不使用工具"}
                    </span>
                    <p>{draft.role}</p>
                    <span>
                      {draft.archived
                        ? "归档"
                        : draft.disabled
                          ? "禁用"
                          : "启用"}{" "}
                      · 独立会话
                    </span>
                  </>
                ) : (
                  <strong>
                    {pending.enabled
                      ? "开启多 Agent 协作"
                      : "关闭多 Agent 协作"}
                  </strong>
                )}
              </div>
              <div className="mailbox-heading">
                <Button
                  variant="outline"
                  disabled={busy}
                  onClick={() => confirm(undefined)}
                >
                  返回修改
                </Button>
                <Button
                  disabled={busy}
                  onClick={() =>
                    void act(async () => {
                      set(await send<Roster>(pending));
                      confirm(undefined);
                      edit(undefined);
                      choose([]);
                      newKey("");
                    })
                  }
                >
                  确认保存
                </Button>
              </div>
            </>
          ) : draft ? (
            <>
              <label>
                成员名称
                <input
                  value={draft.name}
                  maxLength={48}
                  onChange={(e) => edit({ ...draft, name: e.target.value })}
                />
              </label>
              <div className="member-icons">
                {professional.map(({ id, name, icon: Icon }) => (
                  <Button
                    key={id}
                    variant="outline"
                    title={name}
                    aria-label={name}
                    aria-pressed={draft.avatar === id}
                    onClick={() => edit({ ...draft, avatar: id })}
                  >
                    <Icon size={18} />
                  </Button>
                ))}
              </div>
              <label>
                职责与指令
                <textarea
                  rows={3}
                  value={draft.role || ""}
                  onChange={(e) => edit({ ...draft, role: e.target.value })}
                />
              </label>
              <label>
                模型偏好
                <select
                  value={draft.model || ""}
                  onChange={(e) => edit({ ...draft, model: e.target.value })}
                >
                  <option value="">继承 Core 默认模型</option>
                  {Object.keys(runtime.environment?.models || {}).map((id) => (
                    <option key={id} value={id}>
                      {id}
                    </option>
                  ))}
                </select>
              </label>
              <label>
                工作区目录
                <input
                  value={draft.directory || ""}
                  placeholder="相对路径，. 表示整个工作区"
                  onChange={(e) =>
                    edit({
                      ...draft,
                      directory: e.target.value,
                      write: !!e.target.value && draft.write,
                      command: e.target.value === "." && draft.command,
                      integrations:
                        e.target.value === "." && draft.integrations,
                    })
                  }
                />
              </label>
              <div className="member-icons">
                {(["write", "network", "command", "integrations"] as const).map(
                  (k) => (
                    <label key={k}>
                      <input
                        type="checkbox"
                        checked={!!draft[k]}
                        disabled={
                          k === "write"
                            ? !draft.directory
                            : k !== "network" && draft.directory !== "."
                        }
                        onChange={(e) =>
                          edit({ ...draft, [k]: e.target.checked })
                        }
                      />
                      {
                        {
                          write: "文件写入 · 逐次确认",
                          network: "联网检索",
                          command: "工作区命令",
                          integrations: "集成工具",
                        }[k]
                      }
                    </label>
                  ),
                )}
              </div>
              {draft.id && (
                <div className="member-icons">
                  <label>
                    <input
                      type="checkbox"
                      checked={!!draft.disabled}
                      onChange={(e) =>
                        edit({ ...draft, disabled: e.target.checked })
                      }
                    />
                    禁用
                  </label>
                  <label>
                    <input
                      type="checkbox"
                      checked={!!draft.archived}
                      onChange={(e) =>
                        edit({ ...draft, archived: e.target.checked })
                      }
                    />
                    归档
                  </label>
                </div>
              )}
              <div className="mailbox-heading">
                <Button variant="ghost" onClick={() => edit(undefined)}>
                  <ChevronLeft size={16} />
                  返回
                </Button>
                <Button
                  disabled={busy || !draft.name.trim()}
                  onClick={() =>
                    void act(() => preview({ action: "save", member: draft }))
                  }
                >
                  预览变更
                </Button>
              </div>
            </>
          ) : list ? (
            <>
              <div className="mailbox-heading">
                <Button
                  disabled={busy}
                  onClick={() => edit({ name: "", avatar: "code" })}
                >
                  <Plus size={16} />
                  新建成员
                </Button>
                <Button
                  variant="outline"
                  disabled={busy}
                  onClick={() =>
                    void act(() =>
                      preview({ action: "enable", enabled: !list.enabled }),
                    )
                  }
                >
                  {list.enabled ? "关闭多 Agent 协作" : "开启多 Agent 协作"}
                </Button>
              </div>
              <details>
                <summary>外部助手 · {external.length}</summary>
                <label>
                  <input
                    type="checkbox"
                    checked={account}
                    onChange={(e) => setAccount(e.target.checked)}
                  />{" "}
                  使用 Web 已登录的订阅账号
                </label>
                <label>
                  <input
                    type="checkbox"
                    checked={expose}
                    onChange={(e) => setExpose(e.target.checked)}
                  />
                  允许公网管理员点名
                </label>
                <label><input type="checkbox" checked={search} onChange={e=>setSearch(e.target.checked)}/>允许原生联网搜索</label>
                {Object.entries({
                  codex: "Codex CLI",
                  claude: "Claude Code",
                  agy: "Antigravity",
                }).map(([id, name]) => {
                  const enabled = external.includes(id);
                  return (
                    <div key={id} className="member-line">
                      <strong>{name}</strong>
                      <Button
                        disabled={busy}
                        variant="outline"
                        onClick={() =>
                          void act(async () => {
                            const cmd = {
                              action: "cli",
                              prompt: expose ? "public" : "local",
                              revision: list.revision,
                              targets: [id],
                              member: { model: account ? "login" : "",network:search },
                              enabled: !enabled,
                            };
                            const { digest } = await send<{ digest: string }>(
                              cmd,
                            );
                            if (
                              !window.confirm(
                                enabled
                                  ? "撤销 " + name + " 的主对话授权？"
                                  : "允许本机对话点名 " +
                                      name +
                                      "？每次发送前仍须确认内容。",
                              )
                            )
                              return;
                            await send({ ...cmd, digest });
                            await load();
                          })
                        }
                      >
                        {enabled ? "撤销授权" : "验证并授权"}
                      </Button>
                    </div>
                  );
                })}
              </details>
              {current === "default" && <PeerModels chat={chat} />}
              {list.members.map((m) => (
                <div className="member-line" key={m.id}>
                  {list.enabled && current === "default" && (
                    <input
                      aria-label={"选择 " + m.name}
                      type="checkbox"
                      checked={targets.includes(m.id!)}
                      disabled={
                        busy ||
                        m.archived ||
                        m.disabled ||
                        (targets.length === 2 && !targets.includes(m.id!))
                      }
                      onChange={() => {
                        newKey("");
                        choose(
                          targets.includes(m.id!)
                            ? targets.filter((id) => id !== m.id)
                            : [...targets, m.id!],
                        );
                      }}
                    />
                  )}
                  <MemberMark
                    id={m.id!}
                    name={m.name}
                    host={{ core_id: m.id!, avatar_id: m.avatar }}
                  />
                  <div>
                    <strong>{m.name}</strong>
                    <small>
                      {m.archived
                        ? "已归档"
                        : m.disabled
                          ? "已禁用"
                          : m.model || "继承 Core 默认模型"}
                    </small>
                  </div>
                  <Button
                    variant="ghost"
                    title={"编辑 " + m.name}
                    aria-label={"编辑 " + m.name}
                    onClick={() => edit(m)}
                  >
                    <Pencil size={16} />
                  </Button>
                  <Button
                    variant="outline"
                    disabled={busy || m.disabled || m.archived}
                    title={"与 " + m.name + " 新建对话"}
                    aria-label={"与 " + m.name + " 新建对话"}
                    onClick={() =>
                      void act(async () => {
                        const next = await send<{ id: string }>({
                          action: "open",
                          member: m,
                        });
                        await openChat(next.id);
                        show(false);
                      })
                    }
                  >
                    <MessageSquarePlus size={16} />
                  </Button>
                </div>
              ))}

              {list.enabled && current === "default" && chat && (
                <>
                  <div className="mailbox-heading">
                    <strong>并行核对 · {targets.length}/2</strong>
                    <small>{names.join(" + ")}</small>
                  </div>
                  {targets.length === 2 && (
                    <>
                      <label>
                        两位成员共同收到的材料
                        <textarea
                          value={prompt}
                          rows={4}
                          onChange={(e) => {
                            write(e.target.value);
                            newKey("");
                          }}
                        />
                      </label>
                      <Button
                        disabled={busy || !prompt.trim()}
                        onClick={() => void act(start)}
                      >
                        <GitFork size={16} />
                        确认只读分工
                      </Button>
                    </>
                  )}
                </>
              )}
              {result && (
                <section aria-label="核对结果">
                  {result.rows.map((r) => (
                    <div key={r.id} className="member-check">
                      <strong>
                        {r.name} ·{" "}
                        {r.status === "completed" ? "已完成" : r.status}
                      </strong>
                      <p>{r.text}</p>
                      {r.evidence?.map((e, i) => (
                        <small key={i}>{e.path}</small>
                      ))}
                    </div>
                  ))}
                  <Button
                    variant="outline"
                    disabled={busy || result.state !== "completed"}
                    onClick={() =>
                      void act(async () => {
                        await send({
                          action: "summary",
                          request_key: result.parent,
                          conversation_id: chat,
                        });
                        await loadSnapshot(chat);
                        show(false);
                      })
                    }
                  >
                    汇总结果
                  </Button>
                </section>
              )}
            </>
          ) : null}
        </DialogContent>
      </Dialog>
    </>
  );
}
