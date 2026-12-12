import { useState } from "react";
import { Camera, Check, RotateCcw } from "lucide-react";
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
  const model = host?.model?.toLowerCase().split(/[^a-z0-9]+/) ?? [];
  const selected = room?.member_avatars?.[id] || host?.avatar_id;
  const portrait = choices.find((c) =>
    selected ? c.id === selected : model.includes(c.id),
  );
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
    <span aria-hidden="true" className={"member-mark tone-" + (hash % 4)}>
      {Array.from(name)[0]?.toUpperCase()}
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
    (v.room ? v.room.member_avatars?.[v.id] : v.host.avatar_id) ?? "";
  const mark = <MemberMark id={id} name={name} host={host} room={room} />;
  if (
    props.disabled ||
    (room && (room.self !== room.owner || !room.members?.includes(id)))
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
