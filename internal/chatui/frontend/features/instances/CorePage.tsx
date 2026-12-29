import { useCallback, useEffect, useRef, useState } from "react";
import {
  ArrowRight,
  MessagesSquare,
  Check,
  ChevronRight,
  ClipboardList,
  Cpu,
  Inbox,
  Link2,
  Monitor,
  Play,
  Plus,
  Pencil,
  RefreshCw,
  Server,
  Settings2,
  Square,
  X,
} from "lucide-react";
import { Button } from "@/components/ui/button";
import { Choice } from "@/components/Choice";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { api } from "@/lib/api/client";
import { Field, Result, useResource } from "@/features/settings/shared";
import "./core-page.css";
import { CreateCore, type CoreDefaults, type CoreWizard } from "./CreateCore";
import {
  EnrollMember,
  RoomAccessSettings,
  type EnrollmentSnapshot,
  type EnrollmentPlan,
} from "./Enrollment";
import { GroupSettings, memberName, type RoomGroup } from "./DiscussionPage";
import { MemberMark, AvatarPicker, MemberDuty } from "./Avatar";
import {
  MemberRename,
  DisplayNameField,
  invalidDisplayName,
} from "./MemberRename";
type Instance = {
  responsibility?: string;
  role_revision?: number;
  avatar_id?: string;
  avatar_revision?: number;
  display_name?: string;
  name_revision?: number;
  name: string;
  core_id: string;
  named: boolean;
  current: boolean;
  state: string;
  model: string;
  paired: boolean;
  receiving: boolean;
  revision: string;
};
type Settings = {
  revision: number;
  core_id: string;
  workspace_root: string;
  public_enabled: boolean;
  public_names: string[];
};
type Request = {
  id: string;
  hash: string;
  revision: number;
  operation: string;
  target: string;
  workspace?: string;
  mailbox?: string;
  model_source?: string;
  status: string;
  created: string;
  expires: string;
  reason?: string;
};
type Snapshot = {
  enrollment?: EnrollmentSnapshot;
  supported: boolean;
  enabled: boolean;
  local: boolean;
  revision: number;
  instances: Instance[];
  requests: Request[];
  settings?: Settings;
  mailboxes?: { name: string; coord_id: string; state: string }[];
  defaults?: CoreDefaults;
  wizards?: CoreWizard[];
};
const verbs: Record<string, string> = {
  create: "创建",
  start: "启动",
  stop: "停止",
  disable: "停用",
  pair: "配对",
  "mailbox.init": "创建邮箱",
  "mailbox.start": "启动邮箱",
};
const states: Record<string, string> = {
  pending: "待管理员确认",
  executing: "执行中，尚未核实",
  done: "已完成",
  expired: "已过期",
  rejected: "已拒绝",
  unverified: "结果待核实",
  preview: "预览尚未提交",
};
function requestState(r: Request, data: Snapshot | null) {
  if (r.status === "pending" && data && !data.local) {
    if (!data.enabled) return "公网管理已关闭";
    if (r.revision !== data.revision) return "主机设置已变化";
    if (r.operation === "create") return "待确认创建";
  }
  return states[r.status] ?? r.status;
}
export default function CorePage({
  section,
  onSection: setTab,
  onChat,
  onRoom,
}: {
  section: string;
  onSection: (section: string) => void;
  onChat: () => void;
  onRoom: () => void;
}) {
  const [creating, setCreating] = useState(false);
  const [joining, setJoining] = useState<EnrollmentPlan | string>();
  const [resumeWizard, setResumeWizard] = useState<CoreWizard | undefined>();
  const [data, setData] = useState<Snapshot | null>(null),
    [error, setError] = useState(""),
    [notice, setNotice] = useState(""),
    [busy, setBusy] = useState(false);
  const [selected, setSelected] = useState("");
  const [preferred, prefer] = useState(() => {
    try {return localStorage.getItem("freeagent.preferred-core") || ""} catch {return ""}
  });
  const [modal, setModal] = useState<string | null>(null),
    [name, setName] = useState(""),
    [request, setRequest] = useState<Request | null>(null);
  const [root, setRoot] = useState(""),
    [pub, setPub] = useState(false),
    [visible, setVisible] = useState<string[]>([]);
  const [mailbox, setMailbox] = useState(""),
    [modelSource, setModelSource] = useState("");
  const key = useRef(""),
    target = useRef(""),
    sequence = useRef(0),
    origin = useRef<HTMLElement | null>(null);
  const reload = useCallback(async () => {
    const version = ++sequence.current;
    const result = await api<Snapshot>("instances");
    if (version === sequence.current) {
      setData(result);
      setError("");
    }
    return result;
  }, []);
  useEffect(() => {
    reload().catch((e) => setError(e.message));
    return () => {
      ++sequence.current;
    };
  }, [reload]);
  const instance =
    data?.instances.find((i) => i.name === selected) ??
    data?.instances.find((i) => data.local && i.core_id === preferred) ??
    data?.instances.find((i) => i.current) ??
    data?.instances[0];
  const pending =
    data?.requests.filter(
      (r) =>
        r.status === "pending" &&
        (data.local ||
          (data.enabled &&
            ["create", "start", "stop"].includes(r.operation) &&
            r.revision === data.revision)),
    ).length ?? 0;
  const local = data?.local === true;
  const group = useResource<RoomGroup>(
    "group-room",
    section === "group" || Boolean(data?.instances.some((i) => i.paired)),
  );
  const instanceLabel = (i: Instance) =>
    group.value?.member_names?.[i.core_id] || memberName(i.core_id, [i]);
  const renameBase = useRef<Instance | undefined>(undefined);
  const tab =
    section === "requests" ||
    section === "group" ||
    (local && section === "mailboxes")
      ? section
      : "instances";
  const confirmingPublicCreate = !local && modal === "approve" && request?.operation === "create";
  async function perform(fn: () => Promise<void>) {
    if (busy) return;
    setBusy(true);
    setError("");
    setNotice("");
    try {
      await fn();
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }
  function open(action: string, i?: Instance, r?: Request, box?: string) {
    setMailbox(data?.mailboxes?.find((b) => b.state === "running")?.name ?? "");
    setModelSource("");
    origin.current = document.activeElement as HTMLElement;
    setModal(action);
    setError("");
    setName("");
    setRequest(r ?? null);
    key.current = crypto.randomUUID();
    target.current = box ?? i?.name ?? "";
    if (action === "rename" && i) {
      renameBase.current = i;
      setName(i.display_name ?? "");
    }
    if (action === "configure") {
      setRoot(data?.settings?.workspace_root ?? "");
      setPub(data?.settings?.public_enabled ?? false);
      setVisible(data?.settings?.public_names ?? []);
    }
  }
  const inRoom =
    group.value?.state === "ready" &&
    !!instance &&
    group.value.members?.includes(instance.core_id);
  async function entry(settings?: "providers" | "group") {
    await perform(async () => {
      if (!instance) return;
      const result = await api<{ url: string }>("instances", {
        action: "entry",
        target: instance.name,
      });
      const u = new URL(result.url);
      if (settings) {
        u.searchParams.set("view", settings === "group" ? "cores" : "settings");
        u.searchParams.set("section", settings);
      }
      window.location.assign(u.href);
    });
  }
  async function submit() {
    await perform(async () => {
      if (modal === "rename" && renameBase.current) {
        const i = renameBase.current;
        await api("instances", {
          action: "rename",
          id: i.core_id,
          target: i.name,
          display_name: name.trim().normalize("NFC"),
          revision: i.name_revision ?? 0,
        });
        setModal(null);
        await reload();
        setNotice("成员显示名已保存。");
        return;
      }
      if (modal === "configure") {
        await api("instances", {
          action: "configure",
          revision: data?.revision ?? 0,
          settings: {
            workspace_root: root,
            public_enabled: pub,
            public_names: visible,
          },
        });
        setModal(null);
        await reload();
        setNotice("主机管理设置已保存。");
        return;
      }
      if (!request) {
        if (modal === "pair" && (!mailbox || !modelSource)) {
          setError("请选择邮箱和此 Core 实际使用的模型来源。");
          return;
        }
        const p = await api<Request>("instances", {
          action: "preview",
          request_key: key.current,
          operation: modal,
          target:
            modal === "create" || modal === "mailbox.init"
              ? name.trim()
              : target.current,
          ...(modal === "pair" ? { mailbox, model_source: modelSource } : {}),
        });
        setRequest(p);
        return;
      }
      const result = await api<Request>("instances", {
        action: modal === "approve" ? "approve" : "submit",
        id: request.id,
        hash: request.hash,
        revision: request.revision,
      });
      setNotice(
        result.operation === "pair" && result.status === "done"
          ? "配对已保存；创建向导会自动激活，已有实例可在会话协作设置中激活。不会自动开启接单。"
          : result.operation === "create" && result.status === "done"
            ? "Core 已创建，保持停止。尚未接入讨论室。"
            : requestState(result, data),
      );
      setModal(null);
      setRequest(null);
      if (local && result.operation === "create" && result.status === "done")
        setSelected(result.target);
      if (result.operation.startsWith("mailbox.")) setTab("mailboxes");
      if (result.status === "pending") setTab("requests");
      await reload();
    });
  }
  return (
    <section
      className="settings-detail core-workbench"
      aria-label="多 Core 管理"
    >
      <div className="settings-content">
        <div className="cw-title">
          <div>
            <p className="cw-meta">
              <Server size={15} />
              {data
                ? data.instances.length +
                  " 个实例，" +
                  data.instances.filter((i) => i.state === "running").length +
                  " 个运行中"
                : "正在核实实例状态…"}
            </p>
          </div>
          <div className="cw-actions">
            <Button
              variant="ghost"
              disabled={busy}
              aria-label="刷新实例"
              onClick={() =>
                void perform(async () => {
                  await reload();
                  if (group.value) await group.reload();
                })
              }
            >
              <RefreshCw />
            </Button>
            {local && data?.settings && (
              <Button
                variant="outline"
                disabled={busy}
                onClick={() => open("configure")}
              >
                <Settings2 />
                主机设置
              </Button>
            )}
            {local &&
              data?.enabled &&
              data.settings?.public_enabled &&
              data.enrollment && (
                <RoomAccessSettings
                  snapshot={data.enrollment}
                  model={data.defaults?.model_id}
                  boxes={data.mailboxes ?? []}
                  members={data.instances}
                  reload={reload}
                />
              )}
            {!local && data?.enrollment?.access.enabled && (
              <Button onClick={() => setJoining("new")}>
                <Plus />
                创建并接入
              </Button>
            )}
            <Button
              variant={
                !local && data?.enrollment?.access.enabled
                  ? "outline"
                  : "default"
              }
              disabled={busy || (local ? !data?.defaults : !data?.enabled)}
              onClick={() =>
                local
                  ? (setResumeWizard(undefined), setCreating(true))
                  : open("create")
              }
            >
              <Plus />
              {local
                ? "创建 Core"
                : data?.enrollment?.access.enabled
                  ? "仅创建"
                  : "申请创建 Core"}
            </Button>
          </div>
        </div>
        <Result error={error} text={notice} />
        {!local && data?.enabled && !data.enrollment && (
          <p className="cw-note">
            仅开放创建申请。完整接入需在默认 Core 本机的「多 Core →
            接入授权」开启。
          </p>
        )}
        {!local && data?.enrollment && joining && (
          <EnrollMember
            snapshot={data.enrollment}
            targetID={
              typeof joining === "string" && joining !== "new"
                ? joining
                : undefined
            }
            resume={typeof joining === "string" ? undefined : joining}
            close={() => {
              setJoining(undefined);
              void perform(async () => {
                await reload();
              });
            }}
            refresh={async () => {
              await reload();
              await group.reload();
            }}
            onRoom={onRoom}
          />
        )}
        {data && !data.enabled && (
          <p className="cw-note cw-disabled">
            {!data.supported
              ? "此 Core 不提供主机管理，请使用默认 Core 的本机入口。"
              : local
                ? "创建向导会建议工作区目录，也可在主机设置中登记根目录。"
                : "主机管理申请未开放。请在服务器本机入口启用；当前 Core 仍可正常对话。"}
          </p>
        )}
        <div className="settings-space-tabs">
          <button
            aria-current={tab === "instances" ? "page" : undefined}
            onClick={() => setTab("instances")}
          >
            Core 成员
          </button>
          <button
            aria-current={tab === "group" ? "page" : undefined}
            onClick={() => setTab("group")}
          >
            讨论室成员
          </button>
          {local && data?.supported && (
            <button
              aria-current={tab === "mailboxes" ? "page" : undefined}
              onClick={() => setTab("mailboxes")}
            >
              协作邮箱
            </button>
          )}
          <button
            aria-current={tab === "requests" ? "page" : undefined}
            onClick={() => setTab("requests")}
          >
            管理请求{pending > 0 && <span className="cw-count">{pending}</span>}
          </button>
        </div>
        {!local &&
          data?.enrollment?.plans
            ?.filter(
              (p) => p.state !== "done" && Date.parse(p.expires) > Date.now(),
            )
            .map((p) => (
              <div className="cw-ticket" key={p.id}>
                <div>
                  <strong>
                    {p.input.name} ·{" "}
                    {p.state === "preview" ? "待确认" : "接入未完成"}
                  </strong>
                  <small>
                    已完成 {p.step}/8 步 {p.reason}
                  </small>
                </div>
                <Button variant="outline" onClick={() => setJoining(p)}>
                  {p.state === "preview" ? "核对接入" : "继续接入"}
                </Button>
              </div>
            ))}
        {!local &&
          tab === "instances" &&
          data?.enrollment?.members?.map((m) => (
            <div className="cw-ticket" key={m.core_id}>
              <MemberMark
                host={m}
                id={m.core_id}
                name={m.display_name || m.name}
              />
              <div>
                <strong>
                  {m.display_name || m.name} · {m.model}
                </strong>
                <small>
                  {m.responsibility}{" "}
                  {m.state === "running"
                    ? "运行中"
                    : m.state === "stopped"
                      ? "已停止"
                      : "待核实"}{" "}
                  ·{" "}
                  {group.value?.members?.includes(m.core_id)
                    ? "已加入讨论室"
                    : "尚未核实入房"}
                </small>
              </div>
              {group.value?.members?.includes(m.core_id) ? (
                <Button variant="outline" onClick={onRoom}>
                  进入讨论室
                </Button>
              ) : (
                <Button variant="outline" onClick={() => setJoining(m.core_id)}>
                  完成接入
                </Button>
              )}
            </div>
          ))}
        {local &&
          data?.wizards
            ?.filter((w) => w.status !== "done")
            .map((w) => (
              <div className="cw-ticket" key={w.id}>
                <div>
                  <strong>{w.options.name} · 创建未完成</strong>
                  <small>
                    已完成 {w.step}/8 步{w.reason ? ` · ${w.reason}` : ""}
                  </small>
                </div>
                <Button
                  variant="outline"
                  disabled={busy}
                  onClick={() => {
                    setResumeWizard(w);
                    setCreating(true);
                  }}
                >
                  继续创建
                </Button>
              </div>
            ))}
        {tab === "group" ? (
          <GroupSettings
            resource={group}
            onRoom={onRoom}
            onMailboxes={
              local && data?.supported ? () => setTab("mailboxes") : undefined
            }
            instances={data?.instances ?? []}
          />
        ) : tab === "instances" && instance ? (
          <div className="cw-columns">
            <div className="cw-roster" aria-label="实例列表">
              {data?.instances
                .slice()
                .sort((a, b) => Number(b.current) - Number(a.current))
                .map((i) => (
                  <button
                    key={i.core_id}
                    className="cw-instance"
                    aria-pressed={instance.core_id === i.core_id}
                    onClick={() => setSelected(i.name)}
                  >
                    <MemberMark
                      id={i.core_id}
                      name={instanceLabel(i)}
                      host={i}
                    />
                    <span>
                      <strong>{instanceLabel(i)}</strong>
                      <small>
                        {i.current && "当前 · "}
                        {i.state === "running"
                          ? "运行中"
                          : i.state === "stopped"
                            ? "已停止"
                            : "待核实"}
                      </small>
                    </span>
                    <ChevronRight size={15} />
                  </button>
                ))}
            </div>
            <div className="cw-details">
              <div className="cw-ident">
                <AvatarPicker
                  key={instance.core_id}
                  id={instance.core_id}
                  name={instanceLabel(instance)}
                  host={instance}
                  disabled={!data?.supported || (!local && !data.enabled)}
                  reload={reload}
                />
                <div>
                  <h2>{instanceLabel(instance)}</h2>
                  <p>
                    {instance.responsibility ||
                      (instance.current
                        ? "当前实例"
                        : instance.named
                          ? "独立实例"
                          : "默认实例")}
                  </p>
                  {instanceLabel(instance) !== instance.name && (
                    <small>实例名：{instance.name}</small>
                  )}
                </div>
                <span
                  className={
                    instance.state === "running" ? "cw-running" : "cw-stopped"
                  }
                >
                  {instance.state === "running" ? (
                    <Play size={12} />
                  ) : (
                    <Square size={11} />
                  )}{" "}
                  {(
                    {
                      running: "运行中",
                      stopped: "已停止",
                      unverified: "状态未核实",
                    } as Record<string, string>
                  )[instance.state] ?? "未核实"}
                </span>
              </div>
              <dl>
                {(
                  [
                    [Cpu, "默认模型", instance.model || "未配置"],
                    [
                      MessagesSquare,
                      "讨论室",
                      inRoom
                        ? "已加入"
                        : group.value?.state === "ready"
                          ? "未加入"
                          : group.value?.state === "unconfigured"
                            ? "尚未建房"
                            : "待核实",
                    ],
                    [
                      Monitor,
                      "Web 入口",
                      instance.current
                        ? local
                          ? "当前本机入口"
                          : "当前公网入口"
                        : "仅本机",
                    ],
                    [Link2, "协作邮箱", instance.paired ? "已配对" : "未配对"],
                    [
                      Inbox,
                      "委派接单",
                      instance.receiving
                        ? "已开启"
                        : instance.state === "running"
                          ? "未开启"
                          : "未核实",
                    ],
                  ] as const
                ).map(([Icon, k, v]) => (
                  <div key={k}>
                    <dt>
                      <Icon size={15} />
                      {k}
                    </dt>
                    <dd>{v}</dd>
                  </div>
                ))}
              </dl>
              <div className="cw-actions">
                {local && instance.core_id && (
                  <Button variant="outline" aria-pressed={preferred===instance.core_id}
                    onClick={()=>{
                      const next=preferred===instance.core_id?"":instance.core_id;
                      try{localStorage.setItem("freeagent.preferred-core",next);prefer(next)}
                      catch{setError("浏览器未允许保存主 Core 偏好")}
                    }}>{preferred===instance.core_id?"取消主 Core":"设为主 Core"}</Button>
                )}
                {data?.supported && (local || data.enabled) && (
                  <MemberDuty
                    key={instance.core_id}
                    host={instance}
                    reload={reload}
                  />
                )}
                {inRoom && (
                  <Button onClick={onRoom}>
                    <MessagesSquare />
                    进入讨论室
                  </Button>
                )}
                {local &&
                  inRoom &&
                  (instance.current || instance.state === "running") && (
                    <Button
                      variant="outline"
                      onClick={() =>
                        instance.current ? setTab("group") : void entry("group")
                      }
                      disabled={busy}
                    >
                      点名回复设置
                    </Button>
                  )}
                {local &&
                  !inRoom &&
                  group.value?.paired?.includes(instance.core_id) && (
                    <Button onClick={() => setTab("group")}>
                      设置讨论室成员
                    </Button>
                  )}
                {local && !instance.current && instance.state === "running" && (
                  <Button
                    variant="outline"
                    disabled={busy}
                    onClick={() => void entry()}
                  >
                    进入会话
                    <ArrowRight />
                  </Button>
                )}
                {local && !instance.paired && data?.supported && (
                  <Button
                    variant="outline"
                    disabled={busy || !data.enabled}
                    onClick={() =>
                      data.mailboxes?.some((b) => b.state === "running")
                        ? open("pair", instance)
                        : setTab("mailboxes")
                    }
                  >
                    协作接入
                  </Button>
                )}
                {group.value?.members?.includes(instance.core_id) ? (
                  <MemberRename
                    group={group.value}
                    member={instance.core_id}
                    label={() => instanceLabel(instance)}
                    saved={(v) => {
                      group.setValue(v);
                      setNotice("成员显示名已保存。");
                    }}
                    reload={group.reload}
                  />
                ) : (
                  data?.supported &&
                  (local || data.enabled) &&
                  (!data.instances.some((i) => i.paired) || group.value) && (
                    <Button
                      variant="ghost"
                      disabled={busy}
                      onClick={() => open("rename", instance)}
                    >
                      <Pencil />
                      成员改名
                    </Button>
                  )
                )}
              </div>
              <details className="cw-secondary" key={instance.core_id}>
                <summary>实例管理</summary>
                <code>Core ID: {instance.core_id}</code>
                <div className="cw-actions">
                  {local &&
                    instance.named &&
                    !instance.current &&
                    instance.state === "running" && (
                      <Button
                        variant="outline"
                        disabled={busy}
                        onClick={() => open("disable", instance)}
                      >
                        停用实例
                      </Button>
                    )}
                  {instance.current ? (
                    <Button variant="outline" onClick={onChat}>
                      进入当前会话
                      <ArrowRight />
                    </Button>
                  ) : (
                    <>
                      {local && instance.state === "running" && (
                        <>
                          <Button
                            variant="outline"
                            disabled={busy}
                            onClick={() => void entry("providers")}
                          >
                            配置模型
                          </Button>
                        </>
                      )}
                      {instance.named && data?.enabled && (
                        <Button
                          variant="outline"
                          disabled={busy}
                          onClick={() =>
                            open(
                              instance.state === "running" ? "stop" : "start",
                              instance,
                            )
                          }
                        >
                          {instance.state === "running" ? <Square /> : <Play />}
                          {local ? "" : "申请"}
                          {instance.state === "running" ? "停止" : "启动"}
                        </Button>
                      )}
                    </>
                  )}
                  {local && instance.paired && (
                    <Button
                      variant="ghost"
                      disabled={busy || !data?.enabled}
                      onClick={() =>
                        data?.mailboxes?.some((b) => b.state === "running")
                          ? open("pair", instance)
                          : setTab("mailboxes")
                      }
                    >
                      协作接入
                    </Button>
                  )}
                </div>
                <p className="cw-note">
                  {instance.current
                    ? "当前 Web 入口不能在此停止。"
                    : local
                      ? "启动实例不自动开启接单。"
                      : "此实例仅有本机入口。当前登录不授予它的会话访问权限。"}
                </p>
              </details>
            </div>
          </div>
        ) : tab === "mailboxes" && local ? (
          <section aria-label="本机协作邮箱">
            <div className="cw-title">
              <h2>协作邮箱</h2>
              <Button
                variant="outline"
                disabled={busy || !data?.enabled}
                onClick={() => open("mailbox.init")}
              >
                <Plus />
                创建邮箱
              </Button>
            </div>
            {!data?.mailboxes?.length ? (
              <p className="cw-note">尚未创建协作邮箱。</p>
            ) : (
              data.mailboxes.map((b) => (
                <div className="cw-ticket" key={b.coord_id}>
                  <Inbox size={18} />
                  <div>
                    <strong>{b.name}</strong>
                    <small>
                      {b.state === "running"
                        ? "运行中"
                        : b.state === "stopped"
                          ? "已停止"
                          : "状态未核实"}
                    </small>
                  </div>
                  {b.state === "stopped" && (
                    <Button
                      variant="outline"
                      disabled={busy || !data.enabled}
                      onClick={() =>
                        open("mailbox.start", undefined, undefined, b.name)
                      }
                    >
                      <Play />
                      启动邮箱
                    </Button>
                  )}
                  {b.state === "running" && (
                    <Button
                      variant="outline"
                      onClick={() => setTab("instances")}
                    >
                      选择要配对的 Core
                      <ArrowRight />
                    </Button>
                  )}
                </div>
              ))
            )}
          </section>
        ) : tab === "requests" ? (
          <div className="cw-tickets">
            {!data?.requests.length ? (
              <div className="cw-empty">
                <ClipboardList size={22} />
                <h2>暂无管理请求</h2>
              </div>
            ) : (
              data.requests.map((r) => (
                <div className="cw-ticket" key={r.id}>
                  <ClipboardList size={17} />
                  <div>
                    <strong>
                      {verbs[r.operation]} {r.target}
                    </strong>
                    <small>
                      {requestState(r, data)} ·{" "}
                      {new Date(r.created).toLocaleString()}
                    </small>
                    <small>请求 {r.id}</small>
                    {!local &&
                      r.operation === "create" &&
                      r.status === "done" && (
                        <p className="cw-note">
                          创建时已停止，未接入讨论室。
                          {data.enrollment?.created?.[r.id]
                            ? "当前状态见成员列表。"
                            : data.enrollment?.access.enabled
                              ? "原身份未绑定，请由主机管理员核验后从成员列表接入。"
                              : "当前状态不可见。需在主机本机完成接入。"}
                        </p>
                      )}
                    {r.reason && <p>{r.reason}</p>}
                  </div>
                  {!local &&
                    data.enrollment?.created?.[r.id] &&
                    (group.value?.members?.includes(
                      data.enrollment.created[r.id],
                    ) ? (
                      <Button size="sm" variant="outline" onClick={onRoom}>
                        进入讨论室
                      </Button>
                    ) : (
                      <Button
                        size="sm"
                        variant="outline"
                        onClick={() =>
                          setJoining(data.enrollment?.created?.[r.id])
                        }
                      >
                        完成接入
                      </Button>
                    ))}
                  {r.status === "pending" &&
                    (local ||
                      (data?.enabled &&
                        ["create", "start", "stop"].includes(r.operation) &&
                        r.revision === data.revision)) && (
                      <div className="cw-actions">
                        <Button
                          variant="outline"
                          size="sm"
                          disabled={busy}
                          onClick={() => open("approve", undefined, r)}
                        >
                          <Check />
                          {local ? "核对" : r.operation === "create" ? "确认创建" : "批准请求"}
                        </Button>
                        {local && (
                          <Button
                            variant="ghost"
                            size="sm"
                            disabled={busy}
                            onClick={() =>
                              void perform(async () => {
                                await api("instances", {
                                  action: "reject",
                                  id: r.id,
                                  hash: r.hash,
                                  revision: r.revision,
                                });
                                await reload();
                              })
                            }
                          >
                            <X />
                            拒绝
                          </Button>
                        )}
                      </div>
                    )}
                </div>
              ))
            )}
          </div>
        ) : (
          <p className="loading-label">正在读取实例…</p>
        )}
        <p className="cw-note cw-isolation">
          同一系统账号下，各 Core 的命令执行不隔离。
        </p>
      </div>
      {creating && data?.defaults && (
        <CreateCore
          defaults={data.defaults}
          resume={resumeWizard}
          onClose={() => setCreating(false)}
          onChanged={async (name) => {
            if (name) setSelected(name);
            await reload();
          }}
        />
      )}
      <Dialog
        open={modal !== null}
        onOpenChange={(v) => {
          if (!busy && !v) setModal(null);
        }}
      >
        <DialogContent
          onCloseAutoFocus={(e) => {
            e.preventDefault();
            if (origin.current?.isConnected) origin.current.focus();
          }}
        >
          {modal && (
            <form
              className="cw-form"
              onSubmit={(e) => {
                e.preventDefault();
                void submit();
              }}
            >
              <DialogHeader>
                <DialogTitle>
                  {modal === "rename"
                    ? "成员改名"
                    : modal === "configure"
                      ? "主机设置"
                      : modal.startsWith("mailbox.")
                        ? (request ? "确认" : "") + verbs[modal]
                        : modal === "approve"
                          ? confirmingPublicCreate
                            ? "确认创建 Core"
                            : "批准原管理请求"
                          : request
                            ? "确认 " +
                              (verbs[request.operation] ?? "") +
                              request.target
                            : !local && modal === "create"
                              ? "申请创建 Core"
                              : (verbs[modal] ?? "") + " Core"}
                </DialogTitle>
                <DialogDescription>
                  {modal === "rename"
                    ? "实例名：" +
                      target.current +
                      "。只修改显示名，不改变实例身份。"
                    : modal === "configure"
                      ? "仅本机可更改。管理员可确认自己的创建和启停请求。"
                      : modal === "disable"
                        ? "关闭此 Core 接单，排空本地任务，撤销它的邮箱凭据并停止。保留目录和资源共享授权；重新接入需重新配对。"
                        : modal === "mailbox.init"
                          ? "创建独立的本机邮箱数据库，不会自动启动、配对或开启接单。"
                          : modal === "mailbox.start"
                            ? "启动所选邮箱的本机服务，不更改成员或接单权限。"
                            : confirmingPublicCreate
                              ? "新 Core 保持停止，不继承凭据、不加入邮箱，也不会自动在公网显示。"
                              : request
                                ? "请核对原操作。只执行此项，不开放接单、不继承凭据。"
                                : local
                                  ? "先预览目标，再确认执行。"
                                  : modal === "create"
                                    ? "预览后提交创建申请。确认前不会创建实例。"
                                    : "先预览并提交，再到请求页确认。"}
                </DialogDescription>
              </DialogHeader>
              {modal === "rename" ? (
                <DisplayNameField
                  draft={name}
                  setDraft={setName}
                  placeholder={target.current}
                  disabled={busy}
                />
              ) : modal === "configure" ? (
                <>
                  <Field
                    label="新实例工作区根目录"
                    hint="每个实例使用该目录下同名子目录，不使用 FreeAgent 私有目录。"
                  >
                    <input
                      required
                      value={root}
                      onChange={(e) => setRoot(e.target.value)}
                    />
                  </Field>
                  <label className="check-line">
                    <input
                      type="checkbox"
                      checked={pub}
                      onChange={(e) => setPub(e.target.checked)}
                    />
                    允许公网管理员申请并确认创建及启停 Core
                  </label>
                  {pub &&
                    data?.instances
                      .filter((i) => !i.current)
                      .map((i) => (
                        <label className="check-line" key={i.name}>
                          <input
                            type="checkbox"
                            checked={visible.includes(i.name)}
                            onChange={(e) =>
                              setVisible(
                                e.target.checked
                                  ? [...visible, i.name]
                                  : visible.filter((v) => v !== i.name),
                              )
                            }
                          />
                          在公网显示 {i.name}
                        </label>
                      ))}
                </>
              ) : request ? (
                <dl className="cw-review">
                  <dt>目标</dt>
                  <dd>{request.target}</dd>
                  <dt>操作</dt>
                  <dd>{verbs[request.operation]}</dd>
                  {request.mailbox && (
                    <>
                      <dt>邮箱</dt>
                      <dd>{request.mailbox}</dd>
                      <dt>模型来源</dt>
                      <dd>{request.model_source}</dd>
                    </>
                  )}
                  {request.workspace && (
                    <>
                      <dt>工作区</dt>
                      <dd>{request.workspace}</dd>
                    </>
                  )}
                  <dt>请求号</dt>
                  <dd>{request.id}</dd>
                  <dt>有效期</dt>
                  <dd>{new Date(request.expires).toLocaleString()}</dd>
                </dl>
              ) : modal === "pair" ? (
                <>
                  <Choice
                    label="本机邮箱"
                    value={mailbox}
                    options={(data?.mailboxes ?? [])
                      .filter((b) => b.state === "running")
                      .map((b) => [b.name, b.name])}
                    onChange={setMailbox}
                  />
                  <Choice
                    label="此 Core 的模型来源"
                    value={modelSource}
                    options={[
                      ["local", "本机"],
                      ["official", "官方"],
                      ["relay", "中转"],
                    ]}
                    onChange={setModelSource}
                  />
                  <p className="cw-note">
                    仅保存配对凭据。确认无在途任务后，分别重启双方 Owner；默认
                    Core 需通过本机维护重启。不会自动开启接单。
                  </p>
                </>
              ) : modal === "create" || modal === "mailbox.init" ? (
                <Field
                  label={modal === "mailbox.init" ? "邮箱名称" : "实例名称"}
                  hint={
                    modal === "mailbox.init"
                      ? "小写字母开头，最多 40 位，可用数字和连字符。"
                      : "小写字母开头，最多 48 位，可用数字和连字符。"
                  }
                >
                  <input
                    required
                    autoFocus
                    maxLength={modal === "mailbox.init" ? 40 : 48}
                    value={name}
                    onChange={(e) => {
                      setName(e.target.value);
                      key.current = crypto.randomUUID();
                    }}
                    pattern={
                      modal === "mailbox.init"
                        ? "[a-z][a-z0-9\\-]{0,39}"
                        : "[a-z][a-z0-9\\-]{0,47}"
                    }
                    placeholder="例如 research"
                  />
                </Field>
              ) : (
                <p>
                  {target.current}：{verbs[modal]}
                </p>
              )}
              <Result error={error} />
              <DialogFooter>
                <Button
                  type="button"
                  variant="outline"
                  disabled={busy}
                  onClick={() => setModal(null)}
                >
                  取消
                </Button>
                <Button
                  type="submit"
                  disabled={
                    busy ||
                    (modal === "rename" &&
                      (invalidDisplayName(name) ||
                        name.trim() ===
                          (renameBase.current?.display_name ?? "")))
                  }
                >
                  {busy
                    ? "正在处理…"
                    : modal === "rename"
                      ? "保存显示名"
                      : modal === "configure"
                        ? "保存设置"
                        : modal === "approve"
                          ? confirmingPublicCreate
                            ? "确认创建"
                            : "确认批准"
                          : request
                            ? local
                              ? "确认执行"
                              : "提交请求"
                            : "预览操作"}
                </Button>
              </DialogFooter>
            </form>
          )}
        </DialogContent>
      </Dialog>
    </section>
  );
}
