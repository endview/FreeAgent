import { useState } from "react";
import { Check, Search, Settings2, Users, X } from "lucide-react";
import { Button } from "@/components/ui/button";
import type { RoomGroup } from "./DiscussionPage";

import { AvatarPicker, MemberMark, type HostPortrait } from "./Avatar";
import { providers } from "./RoomAssistants";

export type MemberInfo = HostPortrait & { state?: string };

export function RoomMembers({
  update,
  group,
  instances,
  label,
  targets,
  toggle,
  onGroup,
  disabled,
  close,
  compact,
}: {
  group: RoomGroup;
  update: (v: RoomGroup) => void;
  instances: MemberInfo[];
  label: (id: string) => string;
  targets: string[];
  toggle: (id: string) => void;
  onGroup: () => void;
  disabled: boolean;
  close: () => void;
  compact: boolean;
}) {
  const [query, setQuery] = useState("");
  const members = [
    ...(group.members ?? []),
    ...(group.assistants ?? []).map((a) => a.id),
  ];
  const visible = members.filter(
    (id) =>
      label(id).toLowerCase().includes(query.trim().toLowerCase()) ||
      instances
        .find((i) => i.core_id === id)
        ?.responsibility?.toLowerCase()
        .includes(query.trim().toLowerCase()) ||
      id.includes(query.trim()),
  );
  return (
    <div className="member-rail">
      {!compact && (
        <div className="member-top">
          <Users size={16} />
          <strong>成员</strong>
          <button
            title="收起成员栏"
            aria-label="收起成员栏"
            type="button"
            onClick={close}
          >
            <X size={16} />
          </button>
        </div>
      )}
      {(compact || members.length > 6) && (
        <label className="member-search">
          <Search size={14} />
          <input
            aria-label="搜索成员"
            placeholder="搜索成员"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
          />
        </label>
      )}
      <div className="member-list">
        {!visible.length && <p>没有匹配的成员</p>}
        {visible.map((id) => {
          const i = instances.find((i) => i.core_id === id);
          const assistant = group.assistants?.find((a) => a.id === id);
          const name = label(id),
            selected = targets.includes(id);
          const duplicate = members.some((k) => k !== id && label(k) === name);
          return (
            <div
              key={id}
              title={id}
              className={"member-row" + (selected ? " picked" : "")}
            >
              {assistant ? (
                <MemberMark
                  id={id}
                  name={name}
                  host={{ core_id: id, avatar_id: assistant.avatar }}
                />
              ) : (
                <AvatarPicker
                  id={id}
                  name={name}
                  room={group}
                  host={i}
                  saved={update}
                />
              )}
              <label>
                <input
                  type="checkbox"
                  className="sr-only"
                  checked={selected}
                  disabled={
                    disabled ||
                    (!!assistant &&
                      (assistant.paused || group.self !== group.owner))
                  }
                  onChange={() => toggle(id)}
                />
                <span className="member-name">
                  <strong>{name}</strong>
                  {assistant && (
                    <small>
                      {providers[assistant.kind]}
                      {assistant.paused || group.self !== group.owner
                        ? " · 不可点名"
                        : ""}
                    </small>
                  )}
                  {i?.responsibility && (
                    <small title={i.responsibility}>{i.responsibility}</small>
                  )}
                  {id === group.self && <small>本 Core</small>}
                  {duplicate && <code>{id}</code>}
                  {i?.state === "stopped" ? (
                    <small>已停止</small>
                  ) : i?.model ? (
                    <small>{i.model}</small>
                  ) : null}
                </span>
                <span className="member-tick">
                  {selected && <Check size={14} />}
                </span>
              </label>
            </div>
          );
        })}
      </div>
      <div className="member-bottom">
        <Button type="button" variant="ghost" onClick={onGroup}>
          <Settings2 />
          成员设置
        </Button>
        {compact && (
          <Button type="button" onClick={close}>
            完成{targets.length > 0 ? " (" + targets.length + ")" : ""}
          </Button>
        )}
      </div>
    </div>
  );
}
