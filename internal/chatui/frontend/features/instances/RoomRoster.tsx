import { useState } from "react";
import {
  CircleCheck,
  Star,
  Server,
  Terminal,
  Globe,
  MessagesSquare,
} from "lucide-react";
import { api, remote } from "@/lib/api/client";
import { Button } from "@/components/ui/button";
import type { RoomGroup } from "./DiscussionPage";
import { RoomAssistants, providers } from "./RoomAssistants";
import { AvatarPicker, type HostPortrait } from "./Avatar";
import "./room-roster.css";

const efforts: Record<string, string> = {
  low: "低",
  medium: "中",
  high: "高",
  xhigh: "极高",
  max: "最高",
  none: "关闭",
  minimal: "最低",
};
export function RoomRoster({
  group,
  instances,
  label,
  update,
  reload,
}: {
  group: RoomGroup;
  instances: HostPortrait[];
  label: (id: string) => string;
  update: (v: RoomGroup) => void;
  reload: () => Promise<unknown>;
}) {
  const [busy, setBusy] = useState(false),
    [error, setError] = useState("");
  const owner = group.self === group.owner;
  const cfg = group.defaults ?? { revision: 0, member: "" };
  const rows = [
    ...(group.members || []),
    ...(group.assistants || []).map((a) => a.id),
  ];
  const save = async (
    member: string,
    searchOff = !!cfg.search_off,
    context = cfg.context,
  ) => {
    if (!owner || busy) return;
    setBusy(true);
    setError("");
    try {
      const v = await api<RoomGroup>(
        "group-room/defaults",
        {
          group_id: group.group_id,
          revision: group.revision,
          defaults: {
            revision: cfg.revision,
            member,
            search_off: searchOff,
            context,
          },
        },
        "PUT",
      );
      update({ ...v, paired: group.paired });
    } catch (e) {
      setError((e as Error).message);
      await reload().catch(() => {});
    } finally {
      setBusy(false);
    }
  };
  return (
    <>
      <div className="seat-grid">
        {rows.map((id) => {
          const a = group.assistants?.find((v) => v.id === id),
            host = instances.find((i) => i.core_id === id);
          const name = a?.name ?? label(id),
            active = cfg.member === id;
          const unavailable = a
            ? remote && !a.web
              ? "仅本机"
              : a.paused
                ? "已暂停"
                : !owner
                  ? "仅建房 Core"
                  : ""
            : id === group.self && group.reply_enabled === false
              ? "未开启回复"
              : "";
          const effort = a?.options?.effort;
          return (
            <article
              aria-label={name}
              key={id}
              className="seat"
              data-default={active}
            >
              <div className="seat-heading">
                <h3 title={name}>{name}</h3>
                {a && owner && (
                  <RoomAssistants
                    focus={a}
                    group={group}
                    refresh={async () => {
                      await reload();
                    }}
                  />
                )}
              </div>
              <div className="seat-photo">
                <AvatarPicker
                  id={id}
                  name={name}
                  room={group}
                  host={host}
                  disabled={busy || !!(a && remote && !a.web)}
                  saved={update}
                />
              </div>
              <div className="seat-kind">
                {a ? <Terminal size={15} /> : <Server size={15} />}
                {a
                  ? providers[a.kind]
                  : id === group.self
                    ? "当前 Core"
                    : "Core 成员"}
              </div>
              <dl>
                {[
                  ["模型", a?.options?.model || host?.model || "默认模型"],
                  ["思考", effort ? efforts[effort] || effort : "自动"],
                  [
                    "联网",
                    !a
                      ? "Core 配置"
                      : a.options?.search_off
                        ? "关闭"
                        : a.kind === "agy"
                          ? "原生 · 试验"
                          : "原生搜索",
                  ],
                ].map(([k, v]) => (
                  <div key={k}>
                    <dt>{k}</dt>
                    <dd title={v}>{v}</dd>
                  </div>
                ))}
              </dl>
              <Button
                variant="outline"
                disabled={busy || !owner || (!active && !!unavailable)}
                aria-pressed={active}
                title={active ? "取消默认回复" : "设为默认回复"}
                onClick={() => void save(active ? "" : id)}
              >
                {active ? <CircleCheck /> : <Star />}
                {unavailable || (active ? "默认回复" : "设为默认")}
              </Button>
            </article>
          );
        })}
      </div>
      {owner && (
        <div className="seat-prefs">
          <div className="flex flex-wrap items-center justify-between gap-2 py-3">
            <strong>房间上下文</strong>
            <div
              role="group"
              aria-label="房间上下文"
              className="flex flex-wrap gap-1"
            >
              {[
                ["shared", "共享房间"],
                ["private", "独立往来"],
                ["single", "仅本条"],
              ].map(([id, title]) => (
                <Button
                  key={id}
                  size="sm"
                  variant={cfg.context === id ? "default" : "outline"}
                  disabled={busy || cfg.context === id}
                  aria-pressed={cfg.context === id}
                  onClick={() => {
                    if (
                      id === "shared" &&
                      !window.confirm(
                        "共享最近 50 条公开发言（最多 64 KiB），可能包含其他成员引用的资料。确定切换？",
                      )
                    )
                      return;
                    void save(cfg.member, !!cfg.search_off, id);
                  }}
                >
                  {title}
                </Button>
              ))}
              {!cfg.context && <small>沿用原授权</small>}
            </div>
          </div>
          <label>
            <MessagesSquare size={18} />
            未点名时自动回复
            <input
              type="checkbox"
              role="switch"
              checked={!!cfg.member}
              disabled={
                busy ||
                (!cfg.member &&
                  !group.reply_enabled &&
                  !group.assistants?.some((a) => !a.paused))
              }
              onChange={(e) =>
                void save(
                  e.target.checked
                    ? (group.reply_enabled
                        ? group.self
                        : group.assistants?.find((a) => !a.paused)?.id) || ""
                    : "",
                )
              }
            />
          </label>
          <label>
            <Globe size={18} />
            优先使用助手原生搜索
            <input
              role="switch"
              type="checkbox"
              disabled={busy}
              checked={!cfg.search_off}
              onChange={(e) => void save(cfg.member, !e.target.checked)}
            />
          </label>
        </div>
      )}
      {error && <p role="alert">{error}</p>}
    </>
  );
}
