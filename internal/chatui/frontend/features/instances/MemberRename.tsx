import { useState } from "react";
import { Pencil } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Choice } from "@/components/Choice";
import {
  Dialog,
  DialogTrigger,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogDescription,
  DialogFooter,
} from "@/components/ui/dialog";
import { api } from "@/lib/api/client";
import { Field } from "@/features/settings/shared";
import type { RoomGroup } from "./DiscussionPage";

export function invalidDisplayName(value: string) {
  const name = value.trim().normalize("NFC");
  return name !== "" && !/^[\p{L}\p{N}_-]{1,32}$/u.test(name);
}
export function DisplayNameField({
  draft,
  setDraft,
  placeholder,
  error,
  disabled,
}: {
  draft: string;
  setDraft: (s: string) => void;
  placeholder: string;
  error?: string;
  disabled?: boolean;
}) {
  return (
    <Field
      label="成员显示名"
      hint="留空恢复默认名称。"
      error={
        invalidDisplayName(draft)
          ? "限 1–32 个中英文字、数字、短横线或下划线。"
          : error
      }
    >
      <input
        autoFocus
        disabled={disabled}
        value={draft}
        placeholder={placeholder}
        onChange={(e) => setDraft(e.target.value)}
      />
    </Field>
  );
}

export function MemberRename({
  group,
  member,
  label,
  saved,
  reload,
}: {
  group: RoomGroup;
  member?: string;
  label: (id: string) => string;
  saved: (v: RoomGroup) => void;
  reload: () => Promise<RoomGroup>;
}) {
  const [base, setBase] = useState<RoomGroup | null>(null);
  const [id, setId] = useState(""),
    [draft, setDraft] = useState("");
  const [error, setError] = useState(""),
    [busy, setBusy] = useState(false),
    [stale, setStale] = useState(false);
  if (
    group.state !== "ready" ||
    group.owner !== group.self ||
    (member && !group.members?.includes(member))
  )
    return null;
  const choose = (who: string, v: RoomGroup) => {
    setId(who);
    setDraft(v.member_names?.[who] ?? "");
    setError("");
  };
  const name = draft.trim().normalize("NFC");
  const invalid = invalidDisplayName(name);
  return (
    <Dialog
      open={!!base}
      onOpenChange={(open) => {
        if (busy) return;
        setBase(open ? group : null);
        setStale(false);
        if (open) choose(member || group.self!, group);
      }}
    >
      <DialogTrigger asChild>
        <Button variant="ghost">
          <Pencil />
          成员改名
        </Button>
      </DialogTrigger>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>成员改名</DialogTitle>
          <DialogDescription>
            修改协作组显示名。实例名和 Core ID 保持不变。
          </DialogDescription>
        </DialogHeader>
        {base && (
          <form
            className="group-form"
            onSubmit={async (e) => {
              e.preventDefault();
              if (invalid || busy || stale) return;
              setBusy(true);
              setError("");
              try {
                const next = await api<RoomGroup>(
                  "group-room/member-name",
                  {
                    group_id: base.group_id,
                    member_id: id,
                    display_name: name,
                    revision: base.revision,
                    names_revision: base.names_revision ?? 0,
                  },
                  "PUT",
                );
                saved({ ...next, paired: group.paired });
                setBase(null);
              } catch (e) {
                setError((e as Error).message);
                if ((e as { code?: string }).code === "group_changed")
                  setStale(true);
              } finally {
                setBusy(false);
              }
            }}
          >
            {!member && (
              <Choice
                label="房间成员"
                value={id}
                onChange={(v) => choose(v, base)}
                options={(base.members ?? []).map((v) => [v, label(v)])}
              />
            )}
            <p className="form-hint">{id}</p>
            <DisplayNameField
              draft={draft}
              setDraft={(v) => {
                setDraft(v);
                setError("");
              }}
              disabled={busy}
              placeholder={label(id)}
              error={error}
            />
            <DialogFooter>
              <Button
                type="button"
                variant="ghost"
                disabled={busy}
                onClick={() => setBase(null)}
              >
                取消
              </Button>
              {stale ? (
                <Button
                  type="button"
                  disabled={busy}
                  onClick={async () => {
                    try {
                      const next = await reload();
                      setBase(null);
                      setStale(false);
                      if (next.members?.includes(id)) {
                        setBase(next);
                        choose(id, next);
                      }
                    } catch (e) {
                      setError((e as Error).message);
                    }
                  }}
                >
                  重新读取
                </Button>
              ) : (
                <Button
                  type="submit"
                  disabled={
                    busy || invalid || name === (base.member_names?.[id] ?? "")
                  }
                >
                  {busy ? "正在保存…" : "保存显示名"}
                </Button>
              )}
            </DialogFooter>
          </form>
        )}
      </DialogContent>
    </Dialog>
  );
}
