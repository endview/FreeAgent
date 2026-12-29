import { useState } from "react";
import {
  Camera,
  Check,
  RotateCcw,
  Monitor,
  CodeXml,
  ChartNoAxesColumn,
  Microscope,
  ShieldCheck,
  PenLine,
  Box,
  Pencil,
} from "lucide-react";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogTitle,
  DialogDescription,
  DialogTrigger,
  DialogFooter,
} from "@/components/ui/dialog";
import { api } from "@/lib/api/client";
import type { RoomGroup } from "./DiscussionPage";
import "./avatar.css";

export const professional = [
  { id: "station", name: "工作站", icon: Monitor },
  { id: "code", name: "编程", icon: CodeXml },
  { id: "analytics", name: "数据分析", icon: ChartNoAxesColumn },
  { id: "research", name: "研究", icon: Microscope },
  { id: "review", name: "审核", icon: ShieldCheck },
  { id: "writing", name: "写作", icon: PenLine },
];
const names = [
  "Claude",
  "GPT",
  "DeepSeek",
  "Gemini",
  "Grok",
  "Qwen",
  "GLM",
  "Kimi",
  "MiniMax",
  "豆包",
];
const portraits = import.meta.glob<string>("./portraits/*.webp", {
  eager: true,
  query: "?url",
  import: "default",
});
const choices = names.map((name) => {
  const id = name === "豆包" ? "doubao" : name.toLowerCase();
  return { id, name, src: portraits["./portraits/" + id + ".webp"] };
});
export type HostPortrait = {
  named?: boolean;
  responsibility?: string;
  role_revision?: number;
  core_id: string;
  name?: string;
  model?: string;
  avatar_id?: string;
  avatar_revision?: number;
};
export function MemberMark({
  id,
  name,
  host,
  room,
}: {
  id: string;
  name: string;
  host?: HostPortrait;
  room?: RoomGroup;
}) {
  const selected =
    room?.assistants?.find((a) => a.id === id)?.avatar ||
    room?.member_avatars?.[id] ||
    host?.avatar_id;
  const portrait = choices.find((c) => c.id === selected);
  const role =
    professional.find((c) => c.id === selected) ??
    (host?.named === false ? professional[0] : undefined);
  const Icon = role?.icon ?? Box;
  const hash = Array.from(id).reduce(
    (n, c) => (n * 31 + c.charCodeAt(0)) >>> 0,
    0,
  );
  return portrait ? (
    <img
      alt=""
      className="member-mark"
      src={portrait.src}
      width={32}
      height={32}
    />
  ) : (
    <span
      aria-hidden="true"
      data-avatar={role?.id ?? "core"}
      title={name}
      className={"member-mark pro-mark tone-" + (hash % 4)}
    >
      <Icon size={20} />
    </span>
  );
}

type Props = {
  id: string;
  name: string;
  host?: HostPortrait;
  disabled?: boolean;
} & (
  | { room: RoomGroup; saved: (v: RoomGroup) => void }
  | { room?: undefined; host: HostPortrait; reload: () => Promise<unknown> }
);
export function AvatarPicker(props: Props) {
  const { id, name, room, host } = props;
  const [base, setBase] = useState<Props>();
  const [selected, select] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const current = (v: Props) =>
    (v.room
      ? v.room.assistants?.find((a) => a.id === v.id)?.avatar ||
        v.room.member_avatars?.[v.id]
      : v.host.avatar_id) ?? "";
  const mark = <MemberMark id={id} name={name} host={host} room={room} />;
  if (
    props.disabled ||
    (room &&
      (room.self !== room.owner ||
        (!room.members?.includes(id) &&
          !room.assistants?.some((a) => a.id === id))))
  )
    return mark;
  return (
    <Dialog
      open={!!base}
      onOpenChange={(open) => {
        if (busy) return;
        setBase(open ? props : undefined);
        setError("");
        select(current(props));
      }}
    >
      <DialogTrigger asChild>
        <button
          type="button"
          className="portrait-button"
          title="更换头像"
          aria-label={"更换头像 " + name}
        >
          {mark}
          <Camera size={14} />
        </button>
      </DialogTrigger>
      {base && (
        <DialogContent className="portrait-dialog">
          <DialogTitle>更换头像</DialogTitle>
          <DialogDescription>
            {base.name} · {base.room ? "讨论室成员头像" : "本机默认头像"}
          </DialogDescription>
          <strong>专业</strong>
          <div className="portrait-grid pro-grid">
            {professional.map(({ id, name, icon: Icon }) => (
              <button
                key={id}
                type="button"
                aria-pressed={id === selected}
                disabled={busy}
                onClick={() => select(id)}
              >
                <span className="pro-mark" data-avatar={id}>
                  <Icon size={24} />
                </span>
                {name}
                {id === selected && <Check size={16} />}
              </button>
            ))}
          </div>
          <strong>角色插画</strong>
          <div className="portrait-grid">
            {choices.map((c) => (
              <button
                key={c.id}
                type="button"
                aria-pressed={c.id === selected}
                disabled={busy}
                onClick={() => select(c.id)}
              >
                <img alt="" src={c.src} />
                {c.name}
                {selected === c.id && <Check size={16} />}
              </button>
            ))}
          </div>
          {error && <p role="alert">{error}</p>}
          <DialogFooter>
            <Button
              variant="ghost"
              disabled={busy || !selected}
              onClick={() => select("")}
            >
              <RotateCcw />
              恢复默认
            </Button>
            <Button
              variant="outline"
              disabled={busy}
              onClick={() => setBase(undefined)}
            >
              取消
            </Button>
            <Button
              disabled={busy || current(base) === selected}
              onClick={async () => {
                setBusy(true);
                setError("");
                try {
                  if (base.room) {
                    const v = await api<RoomGroup>(
                      "group-room/member-avatar",
                      {
                        group_id: base.room.group_id,
                        member_id: base.id,
                        revision: base.room.revision,
                        avatar_id: selected,
                        avatar_revision: base.room.avatar_revision ?? 0,
                      },
                      "PUT",
                    );
                    base.saved({ ...v, paired: room?.paired });
                  } else {
                    await api("instances", {
                      action: "avatar",
                      target: base.host.name,
                      id: base.id,
                      avatar_id: selected,
                      revision: base.host.avatar_revision ?? 0,
                    });
                    await base.reload();
                  }
                  setBase(undefined);
                } catch (e) {
                  setError((e as Error).message);
                } finally {
                  setBusy(false);
                }
              }}
            >
              {busy ? "正在保存…" : "保存头像"}
            </Button>
          </DialogFooter>
        </DialogContent>
      )}
    </Dialog>
  );
}

export function MemberDuty({
  host,
  reload,
}: {
  host: HostPortrait;
  reload: () => Promise<unknown>;
}) {
  const [base, setBase] = useState<HostPortrait>();
  const [value, setValue] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  return (
    <Dialog
      open={!!base}
      onOpenChange={(open) => {
        if (busy) return;
        setBase(open ? host : undefined);
        setValue(host.responsibility ?? "");
        setError("");
      }}
    >
      <DialogTrigger asChild>
        <Button variant="outline">
          <Pencil />
          编辑职责
        </Button>
      </DialogTrigger>
      {base && (
        <DialogContent>
          <DialogTitle>成员职责</DialogTitle>
          <DialogDescription>{base.name} · 仅用于成员展示</DialogDescription>
          <input
            className="member-duty"
            aria-label="成员职责"
            maxLength={64}
            value={value}
            placeholder="例如：检查逻辑与异常处理"
            onChange={(e) => setValue(e.target.value)}
          />
          {error && <p role="alert">{error}</p>}
          <DialogFooter>
            <Button
              variant="outline"
              disabled={busy}
              onClick={() => setBase(undefined)}
            >
              取消
            </Button>
            <Button
              disabled={busy || value.trim() === (base.responsibility ?? "")}
              onClick={async () => {
                setBusy(true);
                setError("");
                try {
                  await api("instances", {
                    action: "responsibility",
                    target: base.name,
                    id: base.core_id,
                    revision: base.role_revision ?? 0,
                    responsibility: value.trim(),
                  });
                  await reload();
                  setBase(undefined);
                } catch (e) {
                  setError((e as Error).message);
                } finally {
                  setBusy(false);
                }
              }}
            >
              保存职责
            </Button>
          </DialogFooter>
        </DialogContent>
      )}
    </Dialog>
  );
}
