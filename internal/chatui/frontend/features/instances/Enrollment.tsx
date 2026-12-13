import { useState, useRef, useEffect } from "react";
import { Check, UserPlus, Send, ShieldCheck, RotateCw } from "lucide-react";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogTitle,
  DialogDescription,
  DialogFooter,
} from "@/components/ui/dialog";
import { api } from "@/lib/api/client";
import { professional, type HostPortrait } from "./Avatar";
import type { RoomGroup } from "./DiscussionPage";
import "./enrollment.css";

type Access = {
  enabled: boolean;
  revision: number;
  limit: number;
  mailbox?: string;
  existing?: string[];
  model_id?: string;
  allow_copy: boolean;
  allow_tools: boolean;
  first_room?: boolean;
};
type Candidate = HostPortrait & {
  name: string;
  state: string;
  display_name?: string;
  paired?: boolean;
};
export type EnrollmentPlan = {
  id: string;
  hash: string;
  step: number;
  core_id?: string;
  state: string;
  reason?: string;
  expires: string;
  input: {
    name: string;
    existing_id?: string;
    replies: boolean;
    tools: boolean;
    responsibility?: string;
    avatar?: string;
  };
  model: string;
  copy: boolean;
  first_room?: boolean;
};
export type EnrollmentSnapshot = {
  access: Access;
  members?: Candidate[];
  plans?: EnrollmentPlan[];
  created?: Record<string, string>;
  reason?: string;
};
type Reload = () => Promise<unknown>;
export function RoomAccessSettings({
  snapshot,
  model,
  boxes,
  members,
  reload,
}: {
  snapshot: EnrollmentSnapshot;
  model?: string;
  boxes: { name: string; state: string }[];
  members: Candidate[];
  reload: Reload;
}) {
  const [draft, setDraft] = useState<Access>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const open = () => {
    setError("");
    setDraft({
      ...snapshot.access,
      limit: snapshot.access.limit || 6,
      mailbox:
        snapshot.access.mailbox ||
        boxes.find((b) => b.state === "running")?.name ||
        "",
      model_id: model,
    });
  };
  const save = async () => {
    setBusy(true);
    try {
      await api("instances", { action: "enroll.policy", room_access: draft });
      await reload();
      setDraft(undefined);
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  return (
    <Dialog
      open={!!draft}
      onOpenChange={(next) => {
        if (!next && !busy) setDraft(undefined);
      }}
    >
      <Button variant="outline" onClick={open}>
        <ShieldCheck />
        接入授权
      </Button>
      {draft && (
        <DialogContent className="join-dialog">
          <DialogTitle>公网接入授权</DialogTitle>
          <DialogDescription>
            仅限当前管理账号 · 当前主机的默认讨论室
          </DialogDescription>
          <label className="join-toggle">
            <input
              type="checkbox"
              checked={draft.enabled}
              onChange={(e) =>
                setDraft({ ...draft, enabled: e.target.checked })
              }
            />
            允许创建、启动并接入讨论室
          </label>
          {draft.enabled && (
            <>
              <label>
                已运行的协作邮箱
                <select
                  value={draft.mailbox}
                  onChange={(e) =>
                    setDraft({ ...draft, mailbox: e.target.value })
                  }
                >
                  <option value="">选择建房方使用的邮箱</option>
                  {boxes
                    .filter((b) => b.state === "running")
                    .map((b) => (
                      <option key={b.name} value={b.name}>
                        {b.name}
                      </option>
                    ))}
                </select>
              </label>
              <label className="join-toggle">
                <input
                  type="checkbox"
                  checked={draft.first_room ?? false}
                  onChange={(e) =>
                    setDraft({ ...draft, first_room: e.target.checked })
                  }
                />
                未建房时，允许首次接入建立默认讨论室并开放公网管理员访问
              </label>
              <label>
                主机命名实例总数上限
                <input
                  type="number"
                  min={1}
                  max={32}
                  value={draft.limit}
                  onChange={(e) =>
                    setDraft({ ...draft, limit: Number(e.target.value) })
                  }
                />
              </label>
              <div className="join-note">
                授权模型：{model || "请先配置默认模型"}
              </div>
              <label className="join-toggle">
                <input
                  type="checkbox"
                  checked={draft.allow_copy}
                  onChange={(e) =>
                    setDraft({ ...draft, allow_copy: e.target.checked })
                  }
                />
                允许为未配置的成员复制该模型的独立凭据
              </label>
              <label className="join-toggle">
                <input
                  type="checkbox"
                  checked={draft.allow_tools}
                  onChange={(e) =>
                    setDraft({ ...draft, allow_tools: e.target.checked })
                  }
                />
                允许申请查阅房间资料
              </label>
              {members.some((m) => m.named) && (
                <fieldset>
                  <legend>另行核验的已有成员</legend>
                  {members
                    .filter((m) => m.named)
                    .map((m) => (
                      <label className="join-toggle" key={m.core_id}>
                        <input
                          type="checkbox"
                          checked={draft.existing?.includes(m.core_id) ?? false}
                          onChange={(e) =>
                            setDraft({
                              ...draft,
                              existing: e.target.checked
                                ? [...(draft.existing ?? []), m.core_id]
                                : draft.existing?.filter(
                                    (id) => id !== m.core_id,
                                  ),
                            })
                          }
                        />
                        <span>
                          {m.name} ·{" "}
                          {m.state === "running" ? "已启动" : "未就绪"}
                          <small>{m.core_id}</small>
                        </span>
                      </label>
                    ))}
                </fieldset>
              )}
              <p className="join-note">
                新成员能看到房间历史和共享资料。修改账号凭据或主机设置后需重新授权。
              </p>
            </>
          )}
          {(error || snapshot.reason) && (
            <p role="alert">{error || snapshot.reason}</p>
          )}
          <DialogFooter>
            <Button
              variant="outline"
              disabled={busy}
              onClick={() => setDraft(undefined)}
            >
              取消
            </Button>
            <Button
              onClick={() => void save()}
              disabled={
                busy ||
                (draft.enabled &&
                  (!model ||
                    !draft.mailbox ||
                    !Number.isInteger(draft.limit) ||
                    draft.limit < 1 ||
                    draft.limit > 32))
              }
            >
              {draft.enabled ? "保存接入授权" : "关闭接入授权"}
            </Button>
          </DialogFooter>
        </DialogContent>
      )}
    </Dialog>
  );
}

const steps = [
  "核对身份和工作区",
  "启动成员",
  "核对模型",
  "准备专用空间",
  "连接协作组",
  "激活收发",
  "设置点名",
  "加入讨论室",
];
type TestResponse = {
  posts: { id: string; owner: string; parent?: string; text: string }[];
};
function TestMention({
  plan,
  refresh,
}: {
  plan: EnrollmentPlan;
  refresh: Reload;
}) {
  const [msg, setMsg] = useState("");
  const [pending, setPending] = useState(false);
  const [ok, setOk] = useState(false);
  const live = useRef(true);
  const request = useRef("");
  useEffect(() => {
    live.current = true;
    return () => {
      live.current = false;
    };
  }, []);
  async function test() {
    if (!plan.core_id || pending) return;
    setPending(true);
    setMsg("");
    try {
      const group = await api<RoomGroup>("group-room");
      if (
        group.state !== "ready" ||
        group.paused ||
        !group.members?.includes(plan.core_id)
      )
        throw Error("当前成员不在可用的讨论室中");
      const id = (request.current ||= crypto.randomUUID());
      const code = id.slice(0, 8);
      await api("group-room/posts", {
        group_id: group.group_id,
        revision: group.revision,
        request_id: id,
        text: "接入测试，请回复编号 " + code,
        targets: [plan.core_id],
        use_tools: false,
      });
      setMsg("已点名，等待回复 · " + code);
      for (let n = 0; n < 30 && live.current; n++) {
        await new Promise((resolve) => setTimeout(resolve, 2000));
        if (!live.current) return;
        const h = await api<TestResponse>(
          "group-room/posts?group_id=" +
            encodeURIComponent(group.group_id ?? ""),
        );
        const reply = h.posts.find(
          (p) => p.owner === plan.core_id && p.parent === "group-post-" + id,
        );
        if (reply) {
          setOk(true);
          setMsg("试答成功 · " + reply.text);
          await refresh();
          return;
        }
      }
      setMsg("暂未收到回复，可在讨论室继续查看。");
    } catch (e) {
      setMsg((e as Error).message);
    } finally {
      setPending(false);
    }
  }
  return (
    <div className="join-test">
      <small>测试点名全房间可见，可能产生模型用量。</small>
      {!ok && (
        <Button
          disabled={pending}
          variant="outline"
          onClick={() => void test()}
        >
          <Send />
          {pending ? "正在试答…" : "发送测试点名"}
        </Button>
      )}
      {msg && <p role="status">{msg}</p>}
    </div>
  );
}
export function EnrollMember({
  snapshot,
  resume,
  targetID,
  close,
  refresh,
  onRoom,
}: {
  snapshot: EnrollmentSnapshot;
  resume?: EnrollmentPlan;
  targetID?: string;
  close: () => void;
  refresh: Reload;
  onRoom?: () => void;
}) {
  const [existing, setExisting] = useState(targetID ?? "");
  const [name, setName] = useState("");
  const [role, setRole] = useState("");
  const [avatar, setAvatar] = useState("");
  const [replies, setReplies] = useState(true);
  const [tools, setTools] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [plan, setPlan] = useState(resume);
  const key = useRef("");
  const access = snapshot.access;
  const target = snapshot.members?.find((m) => m.core_id === existing);
  async function preview() {
    setBusy(true);
    setError("");
    try {
      const draft = {
        name: target?.name ?? name.trim(),
        existing_id: existing,
        avatar: target ? "" : avatar,
        responsibility: target ? "" : role.trim(),
        replies,
        tools,
      };
      const p = await api<EnrollmentPlan>("instances", {
        action: "enroll.preview",
        request_key: (key.current ||= crypto.randomUUID()),
        revision: access.revision,
        enrollment: draft,
      });
      setPlan(p);
    } catch (e) {
      setError((e as Error).message);
      key.current = "";
    } finally {
      setBusy(false);
    }
  }
  async function advance(initial: EnrollmentPlan) {
    setBusy(true);
    setError("");
    let p = initial;
    try {
      while (p.step < steps.length) {
        const next = await api<EnrollmentPlan>("instances", {
          action: "enroll.step",
          id: p.id,
          hash: p.hash,
          step: p.step + 1,
        });
        if (next.id !== p.id || next.hash !== p.hash)
          throw Error("接入计划已变化，请刷新");
        setPlan(next);
        if (next.state === "paused") break;
        if (next.step <= p.step) throw Error("接入状态待核实，请刷新");
        p = next;
      }
      await refresh();
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }
  const done = plan?.state === "done";
  const expired = !!plan && !done && Date.parse(plan.expires) <= Date.now();
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !busy) close();
      }}
    >
      <DialogContent className="join-dialog">
        <DialogTitle>
          {done ? "已加入讨论室" : plan ? "确认接入设置" : "添加讨论成员"}
        </DialogTitle>
        <DialogDescription>
          {plan
            ? plan.input.name + " · " + plan.model
            : "本机成员 · 默认讨论室"}
        </DialogDescription>
        {!plan ? (
          <fieldset disabled={busy} className="join-fields">
            <label>
              成员
              <select
                value={existing}
                onChange={(e) => {
                  setExisting(e.target.value);
                  key.current = "";
                }}
              >
                <option value="">新建 Core</option>
                {snapshot.members?.map((m) => (
                  <option key={m.core_id} value={m.core_id}>
                    接入 {m.display_name || m.name} · {m.core_id.slice(-8)}
                  </option>
                ))}
              </select>
            </label>
            {!target ? (
              <>
                <label>
                  实例名称
                  <input
                    value={name}
                    placeholder="例如 dd"
                    maxLength={32}
                    onChange={(e) => setName(e.target.value)}
                  />
                </label>
                <label>
                  成员职责
                  <input
                    value={role}
                    placeholder="例如 检查逻辑与异常处理"
                    maxLength={64}
                    onChange={(e) => setRole(e.target.value)}
                  />
                </label>
                <div className="portrait-grid pro-grid">
                  {professional.map(({ id, name, icon: Icon }) => (
                    <button
                      type="button"
                      aria-pressed={avatar === id}
                      key={id}
                      onClick={() => setAvatar(avatar === id ? "" : id)}
                    >
                      <span className="pro-mark" data-avatar={id}>
                        <Icon size={24} />
                      </span>
                      {name}
                    </button>
                  ))}
                </div>
              </>
            ) : (
              <small>
                {target.name} · {target.core_id}
              </small>
            )}
            <p className="join-note">
              模型：
              {target?.model && target.model !== "未配置"
                ? target.model
                : access.model_id}{" "}
              · 启动并加入当前讨论室
            </p>
            <label className="join-toggle">
              <input
                type="checkbox"
                checked={replies}
                onChange={(e) => {
                  setReplies(e.target.checked);
                  if (!e.target.checked) setTools(false);
                }}
              />
              接收讨论室点名
            </label>
            {access.allow_tools && (
              <label className="join-toggle">
                <input
                  type="checkbox"
                  checked={tools}
                  disabled={!replies}
                  onChange={(e) => setTools(e.target.checked)}
                />
                允许房间资料工具
              </label>
            )}
          </fieldset>
        ) : (
          <>
            {plan.core_id && <small>成员 ID：{plan.core_id}</small>}
            {!done && (
              <div className="join-note">
                {plan.input.existing_id ? "接入已有实例" : "创建独立实例"}
                {plan.first_room
                  ? "，启动并建立默认讨论室，允许公网管理员访问。"
                  : "，启动并加入当前讨论室。"}
                {plan.copy && "将在服务器端复制独立的模型凭据。"}
                <strong>成员可以看到房间历史和共享资料。</strong>
                {plan.input.replies
                  ? "开启点名回复"
                  : "不新增点名回复授权"} ·{" "}
                {plan.input.tools ? "允许房间资料工具" : "不新增资料工具授权"}
                {plan.input.responsibility && (
                  <small>职责：{plan.input.responsibility}</small>
                )}
              </div>
            )}
            <ol className="join-progress">
              {steps.map((s, i) => (
                <li
                  key={s}
                  data-complete={plan.step > i}
                  aria-current={!done && i === plan.step ? "step" : undefined}
                >
                  {plan.step > i ? <Check size={15} /> : <span>{i + 1}</span>}
                  {i === 6 && !plan.input.replies ? "保留原有权限" : s}
                </li>
              ))}
            </ol>
            {plan.reason && <p role="alert">{plan.reason}</p>}
            {expired && (
              <p role="alert">原预览已过期，请刷新并重新核对目标。</p>
            )}
            {done && plan.input.replies && (
              <TestMention plan={plan} refresh={refresh} />
            )}
            {done && !plan.input.replies && (
              <small>已入房，未新增点名回复授权。</small>
            )}
          </>
        )}
        {error && <p role="alert">{error}</p>}
        <DialogFooter>
          {plan && !done && (
            <Button
              variant="ghost"
              disabled={busy}
              onClick={() => {
                setPlan(undefined);
                setError("");
                key.current = "";
                setExisting(
                  snapshot.members?.find((m) => m.core_id === plan.core_id)
                    ?.core_id ?? "",
                );
                setName(plan.input.name);
                setRole(plan.input.responsibility ?? "");
                setAvatar(plan.input.avatar ?? "");
                setReplies(plan.input.replies);
                setTools(plan.input.tools && access.allow_tools);
              }}
            >
              重新选择
            </Button>
          )}
          <Button variant="outline" disabled={busy} onClick={close}>
            {done ? "完成" : "关闭"}
          </Button>
          {done && onRoom ? (
            <Button
              onClick={() => {
                close();
                onRoom();
              }}
            >
              进入讨论室
            </Button>
          ) : (
            !done &&
            (plan ? (
              <Button
                disabled={busy || expired}
                onClick={() => void advance(plan)}
              >
                {busy ? (
                  "正在接入…"
                ) : plan.state !== "preview" ? (
                  <>
                    <RotateCw />
                    继续接入
                  </>
                ) : plan.input.existing_id ? (
                  "确认接入"
                ) : (
                  "确认创建并接入"
                )}
              </Button>
            ) : (
              <Button
                disabled={busy || (!target && !name.trim())}
                onClick={() => void preview()}
              >
                <UserPlus />
                预览接入设置
              </Button>
            ))
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
