import { useCallback, useEffect, useState } from "react";
import {
  Check,
  Inbox,
  MessagesSquare,
  RefreshCw,
  Library,
  Users,
} from "lucide-react";
import { Button } from "@/components/ui/button";
import { Choice } from "@/components/Choice";
import { useRuntime } from "@/lib/store/runtime";
import { api, remote } from "@/lib/api/client";
import { RoomChat } from "./RoomChat";
import { MemberRename } from "./MemberRename";
import { Loading, Result, useResource } from "@/features/settings/shared";
import "./discussion.css";

export type RoomGroup = {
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
type InstanceName = { core_id: string; name: string; display_name?: string };
const memberName = (id: string, instances: InstanceName[] = []) => {
  const i = instances.find((row) => row.core_id === id);
  return (
    i?.display_name || i?.name || (id.length > 16 ? id.slice(0, 12) + "…" : id)
  );
};
const status = {
  unpaired: "当前 Core 尚未配对协作邮箱。",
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
    <section className="group-pane" aria-label="协作组设置">
      <h2>协作组</h2>
      {value.state !== "ready" && <p role="status">{status[value.state]}</p>}
      {value.state === "unpaired" && (
        <p className="form-hint">
          请在默认 Core 的本机「多 Core → 协作邮箱」准备邮箱，再在「实例列表 →
          协作接入」将各 Core 配对到同一邮箱。
        </p>
      )}
      {(value.state === "unavailable" ||
        (remote && value.state === "ready")) && (
        <p className="form-hint">
          成员和公网可见性由建房 Core 的本机管理员设置。
        </p>
      )}
      {value.group_id && (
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
            setNotice("协作组设置已保存。");
          }}
          refresh={reload}
        />
      ) : (
        value.members && (
          <>
            <h3>房间成员</h3>
            <ul>
              {value.members.map((id) => (
                <li key={id} title={id}>
                  {value.member_names?.[id] || memberName(id, instances)}
                  {id === value.self ? "（当前 Core）" : ""}
                </li>
              ))}
            </ul>
          </>
        )
      )}
      <Result text={notice} />
      {!remote && value.group_id && <RoomReplies />}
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
        {value.state === "ready" && (
          <Button variant="outline" onClick={onRoom}>
            <MessagesSquare />
            进入讨论室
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
          当前 Core 是房间成员。勾选其他已配对的
          Core；新增成员可阅读此房间已有的消息。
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

type ReplySettings = {
  room_tools?: boolean;
  enabled: boolean;
  rooms: boolean;
  writes: boolean;
  revision: number;
  space_id: string;
};
function RoomReplies() {
  const { spaces } = useRuntime();
  const [saved, setSaved] = useState<ReplySettings | null>(null);
  const [rooms, setRooms] = useState(false),
    [space, setSpace] = useState("");
  const [tools, setTools] = useState(false);
  const [busy, setBusy] = useState(false),
    [error, setError] = useState(""),
    [notice, setNotice] = useState("");
  const accept = useCallback((v: ReplySettings) => {
    setSaved(v);
    setRooms(v.enabled && v.rooms);
    setTools(Boolean(v.room_tools));
    setSpace(v.space_id);
  }, []);
  const read = useCallback(
    async (signal?: AbortSignal) => {
      try {
        const v = await api<ReplySettings>(
          "attach/coordination",
          { action: "settings" },
          undefined,
          signal,
        );
        if (!signal?.aborted) {
          accept(v);
          setError("");
        }
      } catch (e) {
        if (!signal?.aborted) setError((e as Error).message);
      }
    },
    [accept],
  );
  useEffect(() => {
    const abort = new AbortController();
    void read(abort.signal);
    return () => abort.abort();
  }, [read]);
  return (
    <details className="group-replies">
      <summary>本 Core 的点名回复</summary>
      <form
        className="group-form"
        onSubmit={async (e) => {
          e.preventDefault();
          if (!saved || busy) return;
          setBusy(true);
          setError("");
          setNotice("");
          try {
            accept(
              await api<ReplySettings>("attach/coordination", {
                action: "configure",
                revision: saved.revision,
                enabled: rooms || saved.enabled,
                target: space,
                arguments: {
                  rooms,
                  writes: saved.writes,
                  room_tools: rooms && tools,
                },
              }),
            );
            setNotice("点名回复设置已保存。");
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
            options={spaces
              .filter((s) => s.source === "local" && s.id !== "local")
              .map((s) => [s.id, s.title])}
          />
        )}
        <Result error={error} text={notice} />
        <div className="group-actions">
          <Button
            type="submit"
            variant="outline"
            disabled={!saved || busy || (rooms && !space)}
          >
            <Check />
            保存点名设置
          </Button>
          {error && (
            <Button type="button" variant="ghost" onClick={() => void read()}>
              重新读取
            </Button>
          )}
        </div>
      </form>
    </details>
  );
}

export default function DiscussionPage({ onGroup }: { onGroup: () => void }) {
  const {
    value,
    setValue,
    error: loadError,
    reload,
  } = useResource<Group>("group-room");
  const aliases = useResource<{ instances: InstanceName[] }>(
    "instances",
    value?.state === "ready",
  );
  const [error, setError] = useState(""),
    [libraryRequest, setLibraryRequest] = useState(0);
  const refresh = useCallback(async () => {
    try {
      await reload();
      setError("");
    } catch (e) {
      setValue(null);
      setError((e as Error).message);
    }
  }, [reload, setValue]);
  return (
    <section className="room-workbench" aria-label="讨论室">
      <header className="room-header">
        <div className="room-heading">
          <MessagesSquare aria-hidden="true" />
          <div>
            <h1>{value?.state === "ready" ? "Core 群聊" : "讨论室"}</h1>
            {value?.state === "ready" && (
              <small>
                {value.members?.length ?? 0} 位成员
                {value.paused ? " · 已暂停" : ""}
              </small>
            )}
          </div>
        </div>
        <div className="group-actions">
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
            title="协作组"
            aria-label="协作组"
            onClick={onGroup}
          >
            <Users />
            <span>协作组</span>
          </Button>
        </div>
      </header>
      {!value ? (
        <Loading error={error || loadError} />
      ) : value.state !== "ready" ? (
        <div className="room-empty">
          <MessagesSquare aria-hidden="true" />
          <h2>{status[value.state]}</h2>
          <Button variant="outline" onClick={onGroup}>
            查看协作组
          </Button>
        </div>
      ) : (
        <RoomChat
          key={value.group_id}
          group={value}
          label={(id) =>
            value.member_names?.[id] ||
            memberName(id, aliases.value?.instances ?? [])
          }
          refresh={refresh}
          update={setValue}
          libraryRequest={libraryRequest}
        />
      )}
    </section>
  );
}
