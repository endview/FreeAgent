import { useCallback, useEffect, useState } from "react";
import {
  Check,
  Inbox,
  MessagesSquare,
  Plus,
  Link2,
  RefreshCw,
  Library,
  Users,
} from "lucide-react";
import { Button } from "@/components/ui/button";
import { Choice } from "@/components/Choice";
import { useRuntime, loadNavigation } from "@/lib/store/runtime";
import { api, remote } from "@/lib/api/client";
import { RoomChat } from "./RoomChat";
import { RoomRoster } from "./RoomRoster";
import { RoomAssistants, type Assistant } from "./RoomAssistants";
import { CreateCore, type CoreDefaults } from "./CreateCore";
import {
  EnrollMember,
  type EnrollmentSnapshot,
  type EnrollmentPlan,
} from "./Enrollment";
import { MemberRename } from "./MemberRename";
import { Loading, Result, useResource } from "@/features/settings/shared";
import "./discussion.css";

export type RoomGroup = {
  grant_scopes?: Record<string, string>;
  defaults?: {
    member: string;
    revision: number;
    search_off?: boolean;
    context?: string;
  };
  reply_enabled?: boolean;
  reply_revision?: number;
  reply_tools?: boolean;
  reply_space?: string;
  reply_setup_failed?: boolean;
  cli_accounts?: Partial<Record<"codex" | "claude", boolean>>;
  agy_google?: boolean;
  assistants?: Assistant[];
  member_avatars?: Record<string, string>;
  avatar_revision?: number;
  member_names?: Record<string, string>;
  names_revision?: number;
  state: "unpaired" | "unconfigured" | "unavailable" | "ready";
  group_id?: string;
  self?: string;
  owner?: string;
  revision?: number;
  members?: string[];
  paired?: string[];
  web?: boolean;
  paused?: boolean;
};
type Group = RoomGroup;
type InstanceName = {
  core_id: string;
  name: string;
  named?: boolean;
  current?: boolean;
  display_name?: string;
  model?: string;
  state?: string;
};
type Host = {
  enrollment?: EnrollmentSnapshot;
  instances: InstanceName[];
  defaults?: CoreDefaults;
  local: boolean;
  supported: boolean;
};
export const memberName = (id: string, instances: InstanceName[] = []) => {
  const i = instances.find((row) => row.core_id === id);
  if (i?.display_name) return i.display_name;
  if (i?.current && !i.named && i.name === "core-" + id) return "主工作站";
  return i?.name || (id.length > 16 ? id.slice(0, 12) + "…" : id);
};
const status = {
  unpaired: "Codex CLI · Claude Code · Antigravity",
  unconfigured: "已连接协作邮箱，默认讨论室尚未启用。",
  unavailable: "当前 Core 没有可访问的默认讨论室。",
  ready: "Core 群聊",
};

export function GroupSettings({
  onRoom,
  onMailboxes,
  instances,
  resource,
}: {
  onRoom: () => void;
  onMailboxes?: () => void;
  instances: InstanceName[];
  resource: ReturnType<typeof useResource<Group>>;
}) {
  const { value, setValue, error, reload } = resource;
  const [notice, setNotice] = useState("");
  const [problem, setProblem] = useState("");
  if (!value)
    return (
      <>
        <Loading error={problem || error} />
        {(problem || error) && (
          <Button
            variant="outline"
            onClick={() =>
              void reload()
                .then(() => setProblem(""))
                .catch((e) => setProblem(e.message))
            }
          >
            重新读取
          </Button>
        )}
      </>
    );
  return (
    <section className="group-pane" aria-label="讨论室成员设置">
      <div className="seat-heading">
        <h2>
          {value.state === "ready"
            ? "房间成员 · " +
              ((value.members?.length || 0) + (value.assistants?.length || 0))
            : "讨论室成员"}
        </h2>
        <RoomAssistants
          group={value}
          refresh={async () => {
            await reload();
          }}
        />
        {value.state === "ready" && (
          <Button onClick={onRoom}>
            <MessagesSquare />
            进入讨论室
          </Button>
        )}
      </div>
      {value.state === "ready" && (
        <RoomRoster
          group={value}
          instances={instances}
          label={(id) => value.member_names?.[id] || memberName(id, instances)}
          update={setValue}
          reload={reload}
        />
      )}
      {value.state !== "ready" && <p role="status">{status[value.state]}</p>}
      {value.state === "unavailable" && (
        <p className="form-hint">
          成员和公网可见性由建房 Core 的本机管理员设置。
        </p>
      )}
      {!remote && value.group_id && (
        <p className="form-hint">
          协作邮箱 <span title={value.group_id}>{value.group_id}</span>
        </p>
      )}
      {!remote &&
      (value.state === "unconfigured" || value.state === "ready") &&
      (!value.owner || value.owner === value.self) ? (
        <GroupEditor
          key={(value.group_id ?? "") + ":" + value.revision}
          group={value}
          instances={instances}
          saved={(next) => {
            setValue(next);
            setNotice("讨论室设置已保存。");
          }}
          refresh={reload}
        />
      ) : null}
      <Result text={notice} />
      {remote &&
        value.state === "ready" &&
        value.reply_enabled !== undefined && (
          <ReplyToggle
            group={value}
            refresh={async () => {
              await reload();
            }}
          />
        )}
      {!remote && value.group_id && (
        <RoomReplies
          key={value.group_id}
          group={value}
          reload={reload}
          name={
            value.member_names?.[value.self ?? ""] ||
            instances.find((i) => i.core_id === value.self)?.display_name ||
            "本 Core"
          }
        />
      )}
      <div className="group-actions">
        <MemberRename
          group={value}
          label={(id) => value.member_names?.[id] || memberName(id, instances)}
          saved={(v) => {
            setValue(v);
            setNotice("成员显示名已保存。");
          }}
          reload={reload}
        />
        {!remote && onMailboxes && (
          <Button variant="outline" onClick={onMailboxes}>
            <Inbox />
            协作邮箱
          </Button>
        )}
      </div>
    </section>
  );
}

function GroupEditor({
  group,
  instances,
  saved,
  refresh,
}: {
  group: Group;
  instances: InstanceName[];
  saved: (v: Group) => void;
  refresh: () => Promise<Group>;
}) {
  const [members, setMembers] = useState(
    (group.members ?? []).filter((id) => id !== group.self),
  );
  const [web, setWeb] = useState(Boolean(group.web));
  const [busy, setBusy] = useState(false),
    [error, setError] = useState("");
  const available = [...new Set([...(group.paired ?? []), ...members])].filter(
    (id) => id !== group.self,
  );
  return (
    <form
      className="group-form"
      onSubmit={async (e) => {
        e.preventDefault();
        if (busy) return;
        setBusy(true);
        setError("");
        try {
          saved(
            await api<Group>(
              "group-room/settings",
              {
                group_id: group.group_id,
                revision: group.revision ?? 0,
                members,
                web,
                start_replies: !group.owner,
              },
              "PUT",
            ),
          );
        } catch (e) {
          setError((e as Error).message);
        } finally {
          setBusy(false);
        }
      }}
    >
      <fieldset disabled={busy}>
        <legend>默认讨论室成员</legend>
        <p className="form-hint">
          首次建房将开启本 Core 的新点名回复。新成员可阅读已有消息和共享资料。
        </p>
        {!available.length && <p>还没有其他已配对的 Core。</p>}
        {available.map((id) => (
          <label className="check-line" key={id} title={id}>
            <input
              type="checkbox"
              checked={members.includes(id)}
              onChange={(e) =>
                setMembers(
                  e.target.checked
                    ? [...members, id]
                    : members.filter((x) => x !== id),
                )
              }
            />
            {group.member_names?.[id] || memberName(id, instances)}
            {!group.paired?.includes(id) && "（已撤销配对）"}
          </label>
        ))}
      </fieldset>
      <label className="check-line">
        <input
          type="checkbox"
          disabled={busy}
          checked={web}
          onChange={(e) => setWeb(e.target.checked)}
        />
        允许已登录的公网管理员读写此讨论室
      </label>
      <Result error={error} />
      <div className="group-actions">
        <Button
          type="submit"
          disabled={busy || (!group.owner && !members.length)}
        >
          <Check />
          {busy
            ? "正在保存…"
            : group.owner
              ? "保存成员与可见性"
              : "启用默认讨论室"}
        </Button>
        {error && (
          <Button
            type="button"
            variant="outline"
            onClick={() => void refresh().catch((e) => setError(e.message))}
          >
            重新读取
          </Button>
        )}
      </div>
    </form>
  );
}

function ReplyToggle({
  group,
  refresh,
}: {
  group: Group;
  refresh: () => Promise<void>;
}) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  async function change(enabled: boolean, tools: boolean) {
    if (
      busy ||
      !window.confirm(
        enabled
          ? "本 Core 将接收新点名，可能产生模型费用。不会补跑旧消息。"
          : "停止接收本 Core 的新点名？",
      )
    )
      return;
    setBusy(true);
    setError("");
    try {
      await api(
        "group-room/replies",
        {
          group_id: group.group_id,
          revision: group.revision,
          reply_revision: group.reply_revision ?? 0,
          enabled,
          tools,
          space_id: group.reply_space || "",
        },
        "PUT",
      );
      await Promise.all([refresh(), loadNavigation()]);
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }
  return (
    <div className="flex flex-wrap items-center gap-2">
      <Button
        disabled={busy}
        size="sm"
        variant={group.reply_enabled ? "outline" : "default"}
        onClick={() => void change(!group.reply_enabled, true)}
      >
        <MessagesSquare size={15} />
        {group.reply_enabled ? "关闭本 Core 回复" : "开启本 Core 回复"}
      </Button>
      {group.reply_enabled && remote && (
        <label className="check-line">
          <input
            type="checkbox"
            checked={!!group.reply_tools}
            disabled={busy}
            onChange={(e) => void change(true, e.target.checked)}
          />
          允许查阅房间资料
        </label>
      )}
      <Result error={error} />
    </div>
  );
}

function RoomReplies({
  name,
  group,
  reload,
}: {
  name: string;
  group: Group;
  reload: () => Promise<unknown>;
}) {
  const { spaces } = useRuntime();
  const [rooms, setRooms] = useState(!!group.reply_enabled),
    [space, setSpace] = useState(group.reply_space || "");
  const [tools, setTools] = useState(!!group.reply_tools);
  const [busy, setBusy] = useState(false),
    [error, setError] = useState(""),
    [notice, setNotice] = useState("");
  const saved = group.reply_revision !== undefined;
  useEffect(() => {
    setSpace(group.reply_space || "");
    setRooms(!!group.reply_enabled);
    setTools(!!group.reply_tools);
  }, [
    group.reply_space,
    group.reply_enabled,
    group.reply_tools,
    group.reply_revision,
  ]);
  const available = spaces.filter(
    (s) => s.source === "local" && s.id !== "local",
  );
  return (
    <details className="group-replies">
      <summary>
        {name} 的点名回复
        {group.reply_enabled ? " · 已开启" : " · 未开启"}
      </summary>
      <form
        className="group-form"
        onSubmit={async (e) => {
          e.preventDefault();
          if (!saved || busy) return;
          setBusy(true);
          setError("");
          setNotice("");
          try {
            await api(
              "group-room/replies",
              {
                group_id: group.group_id,
                revision: group.revision,
                reply_revision: group.reply_revision,
                enabled: rooms,
                tools,
                space_id: space,
              },
              "PUT",
            );
            setNotice("点名回复设置已保存。");
            await Promise.all([reload(), loadNavigation()]);
          } catch (e) {
            setError((e as Error).message);
          } finally {
            setBusy(false);
          }
        }}
      >
        <label className="check-line">
          <input
            type="checkbox"
            disabled={!saved || busy}
            checked={rooms}
            onChange={(e) => setRooms(e.target.checked)}
          />
          接收讨论室点名
        </label>
        {rooms && (
          <label className="check-line">
            <input
              type="checkbox"
              disabled={busy || !saved}
              checked={tools}
              onChange={(e) => setTools(e.target.checked)}
            />
            允许使用房间资料工具
          </label>
        )}
        {rooms && (
          <Choice
            label="讨论室专用本地空间"
            value={space}
            onChange={setSpace}
            options={[
              ["", "自动创建专用空间"],
              ...available.map((s): [string, string] => [s.id, s.title]),
            ]}
          />
        )}
        {rooms && !group.reply_enabled && (
          <p className="form-hint">仅处理新点名，可能产生模型费用。</p>
        )}
        <Result error={error} text={notice} />
        <div className="group-actions">
          <Button
            type="submit"
            variant="outline"
            disabled={
              !saved ||
              busy ||
              (rooms && !!space && !available.some((s) => s.id === space))
            }
          >
            <Check />
            保存点名设置
          </Button>
          {error && (
            <Button type="button" variant="ghost" onClick={() => void reload()}>
              重新读取
            </Button>
          )}
        </div>
      </form>
    </details>
  );
}

export default function DiscussionPage({
  onManage,
  openChat,
}: {
  openChat: (id: string) => Promise<void>;
  onManage: (section: string) => void;
}) {
  const {
    value,
    setValue,
    error: loadError,
    reload,
  } = useResource<Group>("group-room");
  const aliases = useResource<Host>(
    "instances",
    !!value && (remote || value.state !== "unavailable"),
  );
  const [creating, setCreating] = useState(false);
  const [joining, setJoining] = useState<"new" | EnrollmentPlan>();
  const enrollment = remote ? aliases.value?.enrollment : undefined;
  const paused = enrollment?.plans?.find(
    (p) =>
      (p.state === "paused" || p.state === "running") &&
      Date.parse(p.expires) > Date.now(),
  );
  const roster = [...(aliases.value?.instances ?? [])];
  for (const m of enrollment?.members ?? [])
    if (!roster.some((i) => i.core_id === m.core_id)) roster.push(m);
  const [panel, setPanel] = useState(0);
  const host =
    !remote && aliases.value?.local && aliases.value.supported
      ? aliases.value
      : null;
  const hasCandidates = value?.paired?.some((id) => id !== value.self);
  const onGroup = () => onManage("group");
  const [error, setError] = useState(""),
    [libraryRequest, setLibraryRequest] = useState(0);
  const refresh = useCallback(async () => {
    try {
      const next = await reload();
      if (remote || next.state !== "unavailable")
        await aliases.reload().catch(() => aliases.setValue(null));
      setError("");
    } catch (e) {
      setValue(null);
      setError((e as Error).message);
    }
  }, [reload, setValue, aliases.reload, aliases.setValue]);
  return (
    <section className="room-workbench" aria-label="讨论室">
      {value?.state === "ready" && (
        <header className="room-header">
          <div className="room-heading">
            <MessagesSquare aria-hidden="true" />
            <div>
              <h1>{value?.state === "ready" ? "Core 群聊" : "讨论室"}</h1>
              {value?.state === "ready" && (
                <small>
                  {(value.members?.length ?? 0) +
                    (value.assistants?.length ?? 0)}{" "}
                  位成员
                  {value.reply_enabled && " · 本 Core 已接收点名"}
                  {value.paused ? " · 已暂停" : ""}
                </small>
              )}
            </div>
          </div>
          <div className="group-actions">
            {value.reply_enabled === false && (
              <ReplyToggle group={value} refresh={refresh} />
            )}
            <LocalDiscussions openChat={openChat}/>
            {!remote && <LocalRoom />}
            <RoomAssistants group={value} refresh={refresh} />
            {enrollment?.access.enabled && (
              <Button
                variant="ghost"
                title="添加讨论成员"
                aria-label="添加讨论成员"
                onClick={() => setJoining(paused ?? "new")}
              >
                <Plus />
                <span>{paused ? "继续接入" : "添加成员"}</span>
              </Button>
            )}
            {value?.state === "ready" && (
              <Button
                variant="ghost"
                title="共享资料"
                aria-label="共享资料"
                onClick={() => setLibraryRequest((v) => v + 1)}
              >
                <Library />
                <span>共享资料</span>
              </Button>
            )}
            <Button
              variant="ghost"
              title="刷新讨论室"
              aria-label="刷新讨论室"
              onClick={() => void refresh()}
            >
              <RefreshCw />
            </Button>
            <Button
              variant="outline"
              title="讨论室成员"
              aria-label="讨论室成员"
              onClick={() => setPanel((v) => v + 1)}
            >
              <Users />
              <span>成员</span>
            </Button>
          </div>
        </header>
      )}
      {!value ? (
        <div className="room-empty">
          <Loading error={error || loadError} />
          {(error || loadError) && (
            <Button onClick={() => void refresh()}>重新读取</Button>
          )}
        </div>
      ) : value.state !== "ready" ? (
        <div className="room-empty room-start">
          <div className="room-start-symbol">
            <MessagesSquare aria-hidden="true" />
          </div>
          <LocalDiscussions openChat={openChat}/>
            {!remote && <LocalRoom />}
          {value.state !== "unavailable" && (
            <>
              <h2>添加第一位讨论成员</h2>
              <p>Codex CLI · Claude Code · Antigravity</p>
              <RoomAssistants group={value} refresh={refresh} />
            </>
          )}
          {enrollment?.access.first_room ? (
            <>
              <Button
                onClick={() => setJoining(paused ?? "new")}
                aria-label="添加讨论成员"
              >
                <Plus />
                {paused ? "继续接入" : "新建或接入成员"}
              </Button>
            </>
          ) : value.state === "unavailable" ? (
            <>
              <h2>当前入口无法访问讨论室</h2>
              <p>
                需要建房 Core 的本机管理员确认成员{remote && "和公网访问权限"}。
              </p>
              <div className="group-actions">
                <Button onClick={() => void refresh()}>
                  <RefreshCw />
                  重新检查
                </Button>
                <Button variant="outline" onClick={onGroup}>
                  <Users />
                  查看成员设置
                </Button>
              </div>
            </>
          ) : remote ? (
            <Button variant="outline" onClick={onGroup}>
              <Users />
              讨论室成员
            </Button>
          ) : value.state === "unconfigured" && hasCandidates ? (
            <>
              <h2>选择一起讨论的成员</h2>
              <p>已有 Core 可以加入，点名回复需在各自的 Core 开启。</p>
              <Button onClick={onGroup}>
                <Users />
                选择成员
              </Button>
            </>
          ) : (
            <>
              <p>
                {host
                  ? "新建一个 Core，或将已有成员接入同一个协作邮箱。"
                  : aliases.error ||
                    (aliases.value
                      ? "请从默认 Core 的本机入口添加成员。"
                      : "正在检查可用成员…")}
              </p>
              <div className="group-actions">
                {host?.defaults && (
                  <Button onClick={() => setCreating(true)}>
                    <Plus />
                    新建 Core
                  </Button>
                )}
                {host && (
                  <Button
                    variant="outline"
                    onClick={() => onManage("instances")}
                  >
                    <Link2 />
                    接入已有 Core
                  </Button>
                )}
                <Button variant="ghost" onClick={() => void refresh()}>
                  <RefreshCw />
                  重新检查
                </Button>
              </div>
            </>
          )}
        </div>
      ) : (
        <RoomChat
          key={value.group_id}
          openChat={openChat}
          group={value}
          label={(id) =>
            value.assistants?.find((a) => a.id === id)?.name ||
            value.member_names?.[id] ||
            memberName(id, roster)
          }
          refresh={refresh}
          update={setValue}
          libraryRequest={libraryRequest}
          memberRequest={panel}
          onGroup={onGroup}
          instances={roster}
        />
      )}
      {joining && enrollment && (
        <EnrollMember
          snapshot={enrollment}
          resume={joining === "new" ? undefined : joining}
          close={() => {
            setJoining(undefined);
            void refresh();
          }}
          refresh={refresh}
        />
      )}
      {creating && host?.defaults && (
        <CreateCore
          forRoom
          defaults={host.defaults}
          onChanged={async () => {
            await aliases.reload();
          }}
          onClose={() => {
            setCreating(false);
            void refresh();
          }}
        />
      )}
    </section>
  );
}
import { LocalDiscussions } from "./LocalDiscussions";
import { LocalRoom } from "./LocalRoom";
