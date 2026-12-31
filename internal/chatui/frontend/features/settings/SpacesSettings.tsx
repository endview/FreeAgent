import { useEffect, useState } from "react";
import { api } from "@/lib/api/client";
import { loadNavigation, loadSnapshot, useRuntime } from "@/lib/store/runtime";
import { Button } from "@/components/ui/button";
import { Choice } from "@/components/Choice";
import { Field, Result } from "./shared";
import type { Space } from "@/lib/api/types";
import { useManagement } from "@/features/conversations/Management";
import { SpaceCapabilityDefaults } from "./SpaceCapabilityDefaults";
import { ChevronRight, Folder } from "lucide-react";
import { useResourceList } from "./ResourceList";

const modes: [string, string][] = [
  ["inherit", "继承 Core"],
  ["none", "仅聊天"],
  ["ask", "修改前确认"],
  ["workspace", "工作区可写"],
  ["full", "完全访问"],
];
const platforms: Record<string, string> = {
  local: "本地",
  telegram: "Telegram",
  weixin: "微信",
  qq: "QQ",
  lark: "飞书 / Lark",
};

export default function SpacesSettings() {
  const state = useRuntime();
  const [expanded, setExpanded] = useState("");
  const list = useResourceList(
    state.spaces,
    "空间或来源",
    (s) => [s.title, s.source, platforms[s.source]].join(" "),
    [
      ["本地", (s) => s.source === "local"],
      ["外部", (s) => s.source !== "local"],
      ["多对话", (s) => !!s.multi_conversation_enabled],
    ],
  );
  const [title, setTitle] = useState(""),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false);
  async function change(kind: string, args: Record<string, unknown>) {
    setBusy(true);
    setError("");
    try {
      await api("spaces", { kind, arguments: args, confirmed: true });
      await loadNavigation();
      await loadSnapshot();
      return true;
    } catch (error) {
      setError((error as Error).message);
      return false;
    } finally {
      setBusy(false);
    }
  }
  return (
    <>
      <form
        className="inline-form"
        onSubmit={(event) => {
          event.preventDefault();
          void change("space.create", { title }).then((saved) => {
            if (saved) {
              setTitle("");
              list.reset();
            }
          });
        }}
      >
        <Field label="新空间名称">
          <input
            required
            maxLength={80}
            value={title}
            onChange={(event) => setTitle(event.target.value)}
          />
        </Field>
        <Button type="submit" variant="outline" disabled={busy}>
          创建空间
        </Button>
      </form>
      <Result error={error} />
      {list.controls}
      {state.spaces.map((space) => (
        <SpaceEditor
          key={space.id}
          hidden={!list.rows.includes(space)}
          expanded={expanded === space.id}
          toggle={() => setExpanded(expanded === space.id ? "" : space.id)}
          space={space}
          chat={state.selected}
          busy={busy}
          onChange={change}
        />
      ))}
    </>
  );
}
function SpaceEditor({
  space,
  hidden,
  expanded,
  toggle,
  chat,
  busy,
  onChange,
}: {
  space: Space;
  hidden: boolean;
  expanded: boolean;
  toggle: () => void;
  chat: string;
  busy: boolean;
  onChange: (kind: string, args: Record<string, unknown>) => Promise<boolean>;
}) {
  const management = useManagement();
  const [title, setTitle] = useState(space.title),
    [mode, setMode] = useState<string>(space.permission || "none");
  useEffect(() => setMode(space.permission || "none"), [space.permission]);
  return (
    <section className="settings-section resource-record" hidden={hidden}>
      <h2>
        <button
          className="resource-summary"
          type="button"
          onClick={toggle}
          aria-expanded={expanded}
          aria-label={space.title}
        >
          <Folder size={17} aria-hidden="true" />
          <strong>{space.title}</strong>
          <span>{platforms[space.source] || space.source}</span>
          <span>
            {modes.find(([id]) => id === (space.permission || "none"))?.[1] ??
              space.permission}
          </span>
          <span>{space.multi_conversation_enabled ? "多对话" : "单对话"}</span>
          <ChevronRight size={16} aria-hidden="true" />
        </button>
      </h2>
      <div className="resource-detail" hidden={!expanded}>
        <SpaceCapabilityDefaults space={space.id} />
        <Field label={`${space.title} 名称`}>
          <input
            value={title}
            onChange={(event) => setTitle(event.target.value)}
          />
        </Field>
        <div className="provider-actions">
          <Button
            variant="outline"
            onClick={() => management.navigate("manage", space.id)}
          >
            管理内容
          </Button>
          <Button
            variant="outline"
            disabled={busy || !title.trim()}
            onClick={() =>
              onChange("space.rename", { space_id: space.id, title })
            }
          >
            重命名
          </Button>
          {space.id !== "local" && (
            <Button
              variant="ghost"
              disabled={busy}
              onClick={() =>
                management.open({
                  action: "delete_space",
                  space_id: space.id,
                  trash_conversations: true,
                })
              }
            >
              删除空间
            </Button>
          )}
        </div>
        <Field label={`${space.title} 权限`}>
          <Choice
            label={`${space.title} 权限`}
            value={mode}
            options={modes}
            onChange={setMode}
          />
        </Field>
        <Button
          variant="outline"
          disabled={busy}
          onClick={() => {
            if (
              window.confirm(
                mode === "inherit"
                  ? "整个空间继承 Core 权限？今后提高 Core 上限也会提高此空间权限，包括完全访问。"
                  : `更改整个空间的权限为 ${mode}？影响空间内所有对话，仍受 Core 和入口上限约束。`,
              )
            )
              void onChange("space.set_permission", {
                space_id: space.id,
                mode,
              });
          }}
        >
          保存空间权限
        </Button>
        <label className="check-line">
          <input
            type="checkbox"
            checked={Boolean(space.owner_private)}
            disabled={busy}
            onChange={(event) => {
              const owner_private = event.target.checked;
              if (
                window.confirm(
                  owner_private
                    ? "确认这是本人使用的私聊空间，并授予私人默认上下文和能力？"
                    : "取消此空间的私人默认上下文授权？",
                )
              )
                void onChange("space.set_permission", {
                  space_id: space.id,
                  selection: {
                    ...space.selection,
                    mode: space.permission || "none",
                    owner_private,
                  },
                });
            }}
          />
          Owner 私聊空间（私人默认上下文）
        </label>
        {space.source !== "local" && (
          <label className="check-line">
            <input
              type="checkbox"
              disabled={busy}
              checked={Boolean(space.multi_conversation_enabled)}
              onChange={(event) => {
                if (
                  window.confirm(
                    event.target.checked
                      ? "开启外部聊天的多对话功能？"
                      : "关闭多对话并使用默认对话？",
                  )
                )
                  void onChange("space.set_multi", {
                    space_id: space.id,
                    enabled: event.target.checked,
                  });
              }}
            />
            开启多对话
          </label>
        )}
        {chat && (
          <div className="provider-actions">
            <Button
              variant="ghost"
              disabled={busy}
              onClick={() =>
                management.open({
                  action: "move",
                  space_id: space.id,
                  ids: [chat],
                })
              }
            >
              把当前对话移入此空间
            </Button>
            {space.source !== "local" && (
              <Button
                variant="ghost"
                disabled={busy}
                onClick={() =>
                  onChange("space.set_default", {
                    space_id: space.id,
                    conversation_id: chat,
                  })
                }
              >
                将当前对话设为默认
              </Button>
            )}
            {space.source !== "local" && (
              <Button
                variant="ghost"
                disabled={busy}
                onClick={() => {
                  if (
                    window.confirm("将当前对话设为此外部空间接下来使用的对话？")
                  )
                    void onChange("space.set_active", {
                      space_id: space.id,
                      conversation_id: chat,
                    });
                }}
              >
                切换外部当前对话
              </Button>
            )}
          </div>
        )}
      </div>
    </section>
  );
}
