import { lazy, Suspense, useEffect, useState } from "react";
import { api, apiText, remote } from "@/lib/api/client";
import { useResourceList } from "./ResourceList";
import { loadEnvironment } from "@/lib/store/runtime";
import { clearFormDraft } from "@/lib/drafts";
import { extensionStatus } from "@/lib/presentation/capabilities.mjs";
import type { ExtensionTurnSetting } from "@/lib/api/types";
import { Button } from "@/components/ui/button";
import { Toggle } from "@/components/Choice";
import {
  Field,
  SettingsFold,
  Loading,
  Result,
  lines,
  useFormDraft,
  useResource,
} from "./shared";

const AffectWeavePage = lazy(() => import("./AffectWeavePage"));

interface MCP {
  id: string;
  enabled: boolean;
  state?: string;
  connected?: boolean;
  command: string;
  args?: string[];
  cwd?: string;
  env_from?: Record<string, string>;
  env_names?: string[];
  hidden_tools?: string[];
  trust_read_only_hint: boolean;
  tools?: { name: string; exposed_name?: string; description?: string }[];
  tool_count?: number;
}
interface Skill {
  name: string;
  description: string;
  trigger: string;
  source: string;
  enabled: boolean;
  available: boolean;
  workspace_trusted: boolean;
  body?: string;
  files?: { path: string }[];
}
interface Extension {
  settings_schema?: {
    properties?: Record<
      string,
      {
        type?: string;
        title?: string;
        description?: string;
        default?: unknown;
        items?: { type?: string };
      }
    >;
  };
  storage?: string;
  error?: string;
  turn_settings?: ExtensionTurnSetting[];
  storage_ready?: boolean;
  id: string;
  name: string;
  description: string;
  source: string;
  enabled: boolean;
  available: boolean;
  required: boolean;
  state: string;
  workspace_trusted: boolean;
  settings?: Record<string, unknown>;
  env_from?: Record<string, string>;
  version?: string;
}

export function MCPSettings() {
  const resource = useResource<{ servers: MCP[] }>("mcp");
  const list = useResourceList(
    resource.value?.servers ?? [],
    "MCP 服务",
    (s) => [s.id, ...(s.tools || []).map((t) => t.name)].join(" "),
    [
      ["已启用", (s) => s.enabled],
      ["已连接", (s) => !!s.connected],
      ["已停用", (s) => !s.enabled],
    ],
  );
  const [selected, setSelected] = useState("");
  const [creating, setCreating] = useState(false);
  if (!resource.value) return <Loading error={resource.error} />;
  const server = resource.value.servers.find((item) => item.id === selected);
  return (
    <>
      <p className="settings-intro">默认不信任 MCP 声明的只读属性。</p>
      {list.controls}
      <div className="providers-layout resource-overview">
        <nav className="provider-list" aria-label="MCP 服务">
          {list.rows.map((item) => (
            <button
              key={item.id}
              aria-current={item.id === selected || undefined}
              className={item.id === selected ? "selected" : ""}
              onClick={() => {
                setCreating(false);
                setSelected(item.id);
              }}
            >
              <strong>{item.id}</strong>
              <small>
                {!item.enabled
                  ? "已停用"
                  : item.connected
                    ? "已连接"
                    : "未连接"}{" "}
                · {item.tool_count || 0} 个工具
              </small>
            </button>
          ))}
          <Button
            variant="outline"
            onClick={() => {
              setCreating(true);
              setSelected("");
            }}
          >
            新增 MCP
          </Button>
        </nav>
        {creating || server || !resource.value.servers.length ? (
          <MCPEditor
            key={server?.id || "new"}
            server={server}
            onSaved={async (id) => {
              await resource.reload();
              list.reset();
              setCreating(false);
              setSelected(id);
              await loadEnvironment();
            }}
          />
        ) : (
          <p className="form-hint resource-editor-empty">
            选择一个 MCP 服务查看配置，或点击“新增 MCP”。
          </p>
        )}
      </div>
    </>
  );
}
function objectJSON(raw: string, label: string): Record<string, unknown> {
  const value: unknown = JSON.parse(raw || "{}");
  if (!value || Array.isArray(value) || typeof value !== "object")
    throw new Error(label + "必须是 JSON 对象。");
  return value as Record<string, unknown>;
}
function MCPEditor({
  server,
  onSaved,
}: {
  server?: MCP;
  onSaved: (id: string) => Promise<void>;
}) {
  const draftID = "mcp:" + (server?.id || "new");
  const [form, change] = useFormDraft(draftID, {
    id: server?.id || "",
    enabled: server?.enabled || false,
    command: server?.command || "",
    args: (server?.args || []).join("\n"),
    cwd: server?.cwd || "",
    envFrom: JSON.stringify(server?.env_from || {}, null, 2),
    environmentJSON: "",
    hiddenTools: (server?.hidden_tools || []).join("\n"),
    trustReadOnlyHint: server?.trust_read_only_hint || false,
  });
  const [busy, setBusy] = useState(false),
    [error, setError] = useState(""),
    [result, setResult] = useState(""),
    [logs, setLogs] = useState("");
  async function perform(action: () => Promise<void>) {
    setBusy(true);
    setError("");
    setResult("");
    try {
      await action();
    } catch (error) {
      setError((error as Error).message);
    } finally {
      setBusy(false);
    }
  }
  function config() {
    const envFrom = objectJSON(form.envFrom, "环境变量映射");
    if (Object.values(envFrom).some((value) => typeof value !== "string"))
      throw new Error("环境变量映射的值必须是变量名。");
    return {
      enabled: form.enabled,
      command: form.command,
      args: lines(form.args),
      cwd: form.cwd,
      envFrom,
      ...(form.environmentJSON.trim()
        ? { env: objectJSON(form.environmentJSON, "秘密环境变量") }
        : {}),
      hiddenTools: lines(form.hiddenTools),
      trustReadOnlyHint: form.trustReadOnlyHint,
    };
  }
  return (
    <form
      className="provider-editor"
      onSubmit={(event) => {
        event.preventDefault();
        void perform(async () => {
          const value = config();
          await api(
            server ? `mcp/${encodeURIComponent(server.id)}/update` : "mcp",
            server ? value : { id: form.id, config: value },
          );
          clearFormDraft(draftID);
          await onSaved(form.id);
          setResult("MCP 配置已保存。");
        });
      }}
    >
      <fieldset disabled={busy}>
        <Field label="服务 ID">
          <input
            required
            disabled={Boolean(server)}
            value={form.id}
            onChange={(event) => change({ ...form, id: event.target.value })}
          />
        </Field>
        <label className="check-line">
          <input
            type="checkbox"
            checked={form.enabled}
            onChange={(event) =>
              change({ ...form, enabled: event.target.checked })
            }
          />
          启用服务
        </label>
        <Field label="启动程序">
          <input
            required
            value={form.command}
            onChange={(event) =>
              change({ ...form, command: event.target.value })
            }
          />
        </Field>
        <Field label="启动参数（每行一个）">
          <textarea
            rows={3}
            value={form.args}
            onChange={(event) => change({ ...form, args: event.target.value })}
          />
        </Field>
        <Field label="工作目录">
          <input
            value={form.cwd}
            onChange={(event) => change({ ...form, cwd: event.target.value })}
          />
        </Field>
        <SettingsFold
          title="环境变量与工具过滤"
          summary={
            form.environmentJSON
              ? "有未提交的环境变量"
              : `已保存 ${server?.env_names?.length ?? 0} 个变量 · 隐藏 ${lines(form.hiddenTools).length} 个工具`
          }
        >
          <Field
            label="环境变量映射（JSON）"
            hint="仅填写已有环境变量的名称，不在这里填写秘密。"
          >
            <textarea
              rows={4}
              value={form.envFrom}
              onChange={(event) =>
                change({ ...form, envFrom: event.target.value })
              }
            />
          </Field>
          <Field
            label="直接环境变量（JSON；留空保留）"
            hint={`仅当前内存保存草稿，已保存值不回读。已有名称：${(server?.env_names || []).join("、") || "无"}；提交 {} 可清除。AI 不能填写这些秘密。`}
          >
            <input
              type="password"
              autoComplete="off"
              value={form.environmentJSON}
              onChange={(event) =>
                change({ ...form, environmentJSON: event.target.value })
              }
            />
          </Field>
          <Field label="隐藏工具（每行一个）">
            <textarea
              rows={3}
              value={form.hiddenTools}
              onChange={(event) =>
                change({ ...form, hiddenTools: event.target.value })
              }
            />
          </Field>
        </SettingsFold>
        <label className="check-line">
          <input
            type="checkbox"
            checked={form.trustReadOnlyHint}
            onChange={(event) =>
              change({ ...form, trustReadOnlyHint: event.target.checked })
            }
          />
          信任服务声明的只读提示
        </label>
        <div className="provider-actions">
          <Button type="submit">保存 MCP</Button>
          <Button
            type="button"
            variant="outline"
            disabled={!form.id || !form.command}
            onClick={() =>
              void perform(async () => {
                const status = await api<{
                  connected?: boolean;
                  tool_count?: number;
                }>(`mcp/${encodeURIComponent(form.id)}/test`, config());
                setResult(
                  status.connected
                    ? `连接成功，发现 ${status.tool_count || 0} 个工具。`
                    : "连接未就绪，请查看日志。",
                );
              })
            }
          >
            测试连接
          </Button>
          {server && (
            <>
              <Button
                type="button"
                variant="ghost"
                onClick={() =>
                  void perform(async () => {
                    await api(
                      `mcp/${encodeURIComponent(server.id)}/restart`,
                      {},
                    );
                    await onSaved(server.id);
                    setResult("服务已重启。");
                  })
                }
              >
                重启
              </Button>
              <Button
                type="button"
                variant="ghost"
                disabled={remote}
                onClick={() =>
                  void perform(async () =>
                    setLogs(
                      await apiText(
                        `mcp/${encodeURIComponent(server.id)}/logs`,
                      ),
                    ),
                  )
                }
              >
                {remote ? "日志请在本机查看" : "日志"}
              </Button>
              <Button
                type="button"
                variant="ghost"
                onClick={() => {
                  if (window.confirm("删除此 MCP 配置？"))
                    void perform(async () => {
                      await api(
                        `mcp/${encodeURIComponent(server.id)}/delete`,
                        {},
                      );
                      clearFormDraft(draftID);
                      await onSaved("");
                    });
                }}
              >
                删除
              </Button>
            </>
          )}
        </div>
      </fieldset>
      <Result error={error} text={result} />
      {server?.tools?.length ? (
        <details className="settings-section">
          <summary>{server.tools.length} 个工具</summary>
          <ul>
            {server.tools.map((tool) => (
              <li key={tool.name}>
                <code>{tool.exposed_name || tool.name}</code> {tool.description}
              </li>
            ))}
          </ul>
        </details>
      ) : null}
      {logs && <pre className="settings-output">{logs}</pre>}
    </form>
  );
}

export function SkillSettings() {
  const resource = useResource<{ skills: Skill[] }>("skills");
  const list = useResourceList(
    resource.value?.skills ?? [],
    "Skill",
    (s) => [s.name, s.description, s.source, s.trigger].join(" "),
    [
      ["已开启", (s) => s.enabled],
      ["已关闭", (s) => !s.enabled],
      ["不可用", (s) => !s.available],
    ],
  );
  const [selected, setSelected] = useState("");
  const [detail, setDetail] = useState<Skill | null>(null);
  const [path, setPath] = useState(""),
    [busy, setBusy] = useState(false),
    [error, setError] = useState("");
  async function perform(action: () => Promise<void>) {
    setBusy(true);
    setError("");
    try {
      await action();
      await resource.reload();
      await loadEnvironment();
    } catch (error) {
      setError((error as Error).message);
    } finally {
      setBusy(false);
    }
  }
  const skill =
    detail?.name === selected
      ? detail
      : resource.value?.skills.find((item) => item.name === selected);
  if (!resource.value) return <Loading error={resource.error} />;
  return (
    <>
      <p className="settings-intro">工作区 Skill 需单独授权。</p>
      <details
        className="extension-import"
        open={!resource.value.skills.length}
      >
        <summary>导入新的 Skill</summary>
        <form
          className="inline-form"
          onSubmit={(event) => {
            event.preventDefault();
            void perform(async () => {
              const item = await api<Skill>("skills", { path });
              list.reset();
              setSelected(item.name);
              setDetail(item);
              setPath("");
            });
          }}
        >
          <Field label="Skill 文件夹绝对路径（Core 所在机器）">
            <input
              required
              value={path}
              onChange={(event) => setPath(event.target.value)}
              disabled={busy}
            />
          </Field>
          <Button
            type="submit"
            variant="outline"
            disabled={busy || !path.trim()}
          >
            导入 Skill
          </Button>
        </form>
      </details>
      <Result error={error} />
      {list.controls}
      <div
        className={`providers-layout resource-overview${resource.value.skills.length ? "" : " resource-empty"}`}
      >
        <nav className="provider-list" aria-label="Skill 列表">
          {list.rows.map((item) => (
            <button
              key={item.name}
              aria-current={item.name === selected || undefined}
              className={selected === item.name ? "selected" : ""}
              onClick={() => {
                setSelected(item.name);
                api<Skill>(`skills/${encodeURIComponent(item.name)}/view`)
                  .then(setDetail)
                  .catch((error) => setError(error.message));
              }}
            >
              <strong>{item.name}</strong>
              <small>
                {!item.available
                  ? "不可用"
                  : item.enabled
                    ? "已开启"
                    : "已关闭"}{" "}
                · {item.source}
              </small>
            </button>
          ))}
        </nav>
        <section className="provider-editor">
          {skill ? (
            <>
              <h2>{skill.name}</h2>
              <p>{skill.description}</p>
              <p className="form-hint">
                {skill.source} · {skill.trigger}
              </p>
              <div className="setting-line">
                <span>全局启用</span>
                <Toggle
                  label="启用 Skill"
                  checked={skill.enabled}
                  onChange={(enabled) =>
                    void perform(async () => {
                      await api(
                        `skills/${encodeURIComponent(skill.name)}/update`,
                        { enabled },
                      );
                      setDetail(null);
                    })
                  }
                />
              </div>
              {skill.source === "workspace" && (
                <Button
                  variant="outline"
                  disabled={busy}
                  onClick={() => {
                    if (
                      window.confirm(
                        skill.workspace_trusted
                          ? "取消信任当前工作区？"
                          : "信任当前工作区的 Skill？其中内容可以影响模型上下文。",
                      )
                    )
                      void perform(async () => {
                        await api("skills/trust", {
                          trusted: !skill.workspace_trusted,
                        });
                        setDetail(null);
                      });
                  }}
                >
                  {skill.workspace_trusted ? "取消信任工作区" : "信任工作区"}
                </Button>
              )}
              <details className="settings-section">
                <summary>查看 Skill 内容</summary>
                <pre className="settings-output">
                  {skill.body || "正在读取…"}
                </pre>
              </details>
              <Button
                variant="ghost"
                disabled={busy || skill.source !== "user"}
                onClick={() => {
                  if (
                    window.confirm(
                      "删除导入的 Skill？停用不会删除，删除后需重新导入。",
                    )
                  )
                    void perform(async () => {
                      await api(
                        `skills/${encodeURIComponent(skill.name)}/delete`,
                        {},
                      );
                      setSelected("");
                      setDetail(null);
                    });
                }}
              >
                删除 Skill
              </Button>
            </>
          ) : (
            <p className="form-hint">
              {resource.value.skills.length
                ? "选择一个 Skill 查看内容和状态。"
                : "暂无 Skill"}
            </p>
          )}
        </section>
      </div>
    </>
  );
}

export function ExtensionSettings() {
  const resource = useResource<{ extensions: Extension[] }>("extensions");
  const list = useResourceList(
    resource.value?.extensions ?? [],
    "扩展",
    (s) => [s.name, s.id, s.description, s.source].join(" "),
    [
      ["已启用", (s) => s.enabled],
      ["未启用", (s) => !s.enabled],
      ["需处理", (s) => ["warning", "error"].includes(extensionStatus(s).tone)],
    ],
  );
  const [selected, setSelected] = useState("");
  const [path, setPath] = useState(""),
    [error, setError] = useState("");
  if (!resource.value) return <Loading error={resource.error} />;
  const extension = resource.value.extensions.find(
    (item) => item.id === selected,
  );
  async function reload() {
    await resource.reload();
    await loadEnvironment();
  }
  return (
    <>
      <p className="settings-intro">停用保留数据，启用不扩大工具权限。</p>
      <details
        className="extension-import"
        open={resource.value.extensions.length === 0}
      >
        <summary>导入新的扩展</summary>
        <form
          className="inline-form"
          onSubmit={async (event) => {
            event.preventDefault();
            setError("");
            try {
              const item = await api<Extension>("extensions", { path });
              await reload();
              list.reset();
              setSelected(item.id);
              setPath("");
            } catch (error) {
              setError((error as Error).message);
            }
          }}
        >
          <Field label="扩展文件夹绝对路径（Core 所在机器）">
            <input
              required
              value={path}
              onChange={(event) => setPath(event.target.value)}
            />
          </Field>
          <Button type="submit" variant="outline" disabled={!path.trim()}>
            导入扩展
          </Button>
        </form>
      </details>
      <Result error={error} />
      {list.controls}
      <div
        className={`providers-layout resource-overview${resource.value.extensions.length ? "" : " resource-empty"}`}
      >
        <nav className="provider-list" aria-label="扩展列表">
          {list.rows.map((item) => (
            <button
              key={item.id}
              aria-current={item.id === selected || undefined}
              className={selected === item.id ? "selected" : ""}
              onClick={() => setSelected(item.id)}
            >
              <strong>{item.name || item.id}</strong>
              <small data-tone={extensionStatus(item).tone}>
                {extensionStatus(item).label}
              </small>
            </button>
          ))}
        </nav>
        <section className="provider-editor">
          {extension ? (
            <ExtensionEditor
              key={extension.id}
              item={extension}
              onSaved={reload}
            />
          ) : (
            <p className="form-hint">
              {resource.value.extensions.length
                ? "选择一个扩展查看状态和配置。"
                : "暂无扩展"}
            </p>
          )}
        </section>
      </div>
    </>
  );
}
function ExtensionEditor({
  item,
  onSaved,
}: {
  item: Extension;
  onSaved: () => Promise<void>;
}) {
  const draftID = "extension:" + item.id;
  const [form, change] = useFormDraft(draftID, {
    settings: JSON.stringify(item.settings || {}, null, 2),
    envFrom: JSON.stringify(item.env_from || {}, null, 2),
    settingsBase: JSON.stringify(item.settings || {}, null, 2),
    envBase: JSON.stringify(item.env_from || {}, null, 2),
  });
  const status = extensionStatus(item);
  const settingsJSON = JSON.stringify(item.settings || {}, null, 2);
  const envJSON = JSON.stringify(item.env_from || {}, null, 2);
  const dirty =
    form.settings !== form.settingsBase || form.envFrom !== form.envBase;
  useEffect(() => {
    if (
      !dirty &&
      (settingsJSON !== form.settingsBase || envJSON !== form.envBase)
    )
      change({
        settings: settingsJSON,
        envFrom: envJSON,
        settingsBase: settingsJSON,
        envBase: envJSON,
      });
  }, [settingsJSON, envJSON]);
  const [busy, setBusy] = useState(false),
    [error, setError] = useState(""),
    [result, setResult] = useState(""),
    [logs, setLogs] = useState("");
  async function perform(action: () => Promise<void>) {
    setBusy(true);
    setError("");
    setResult("");
    try {
      await action();
      await onSaved();
    } catch (error) {
      setError((error as Error).message);
    } finally {
      setBusy(false);
    }
  }
  const prefix = `extensions/${encodeURIComponent(item.id)}`;
  let settings: Record<string, unknown> | null = null;
  try {
    settings = objectJSON(form.settings, "设置");
  } catch {
    // Keep an unfinished JSON draft editable; selectors resume when valid.
  }
  return (
    <>
      <h2>{item.name || item.id}</h2>
      <p>{item.description}</p>
      <p className="form-hint">
        {item.version} · {item.source === "user" ? "已安装扩展" : "工作区扩展"}
      </p>
      <div className={`capability-status capability-status-${status.tone}`}>
        <strong>{status.label}</strong>
        <p>{status.detail}</p>
      </div>
      <fieldset disabled={busy}>
        <div className="setting-line">
          <div>
            <span>全局启用</span>
            <small className="form-hint">
              开关立即保存；在对话输入区选中后，本轮才能使用扩展能力。
            </small>
          </div>
          <Toggle
            label="启用扩展"
            checked={item.enabled}
            onChange={(enabled) =>
              void perform(async () => {
                await api(prefix + "/update", { enabled });
              })
            }
          />
        </div>
      </fieldset>
      {item.id === "cc.endview.affectweave" && (
        <Suspense fallback={<Loading />}>
          <AffectWeavePage
            id={item.id}
            enabled={item.enabled}
            storageReady={Boolean(item.storage_ready)}
            settings={item.settings || {}}
            onSaved={onSaved}
          />
        </Suspense>
      )}
      <section className="settings-section">
        <h3>扩展默认设置</h3>
        {settings &&
          Object.entries(item.settings_schema?.properties || {})
            .filter(
              ([, field]) =>
                field.type === "boolean" ||
                field.type === "string" ||
                (field.type === "array" && field.items?.type === "string"),
            )
            .map(([key, field]) => (
              <Field
                key={key}
                label={field.title || key}
                hint={field.description}
              >
                {field.type === "boolean" ? (
                  <Toggle
                    label={field.title || key}
                    checked={Boolean(settings?.[key] ?? field.default ?? false)}
                    onChange={(value) =>
                      change({
                        ...form,
                        settings: JSON.stringify(
                          { ...settings, [key]: value },
                          null,
                          2,
                        ),
                      })
                    }
                  />
                ) : field.type === "array" ? (
                  <textarea
                    rows={3}
                    value={
                      Array.isArray(settings?.[key])
                        ? (settings[key] as string[]).join("\n")
                        : ""
                    }
                    onChange={(event) =>
                      change({
                        ...form,
                        settings: JSON.stringify(
                          {
                            ...settings,
                            [key]: event.target.value.split("\n"),
                          },
                          null,
                          2,
                        ),
                      })
                    }
                    onBlur={() =>
                      change({
                        ...form,
                        settings: JSON.stringify(
                          {
                            ...settings,
                            [key]: Array.isArray(settings?.[key])
                              ? (settings[key] as string[])
                                  .map((value) => value.trim())
                                  .filter(Boolean)
                              : [],
                          },
                          null,
                          2,
                        ),
                      })
                    }
                  />
                ) : (
                  <input
                    value={String(settings?.[key] ?? field.default ?? "")}
                    onChange={(event) =>
                      change({
                        ...form,
                        settings: JSON.stringify(
                          { ...settings, [key]: event.target.value },
                          null,
                          2,
                        ),
                      })
                    }
                  />
                )}
              </Field>
            ))}
        {item.enabled &&
          item.turn_settings?.map((field) => (
            <Field key={field.key} label={`${field.label}（扩展默认）`}>
              <select
                aria-label={`${item.name}：默认${field.label}`}
                disabled={!settings}
                value={String(settings?.[field.key] || "")}
                onChange={(event) => {
                  const next = { ...settings };
                  if (event.target.value) next[field.key] = event.target.value;
                  else delete next[field.key];
                  change({
                    ...form,
                    settings: JSON.stringify(next, null, 2),
                  });
                }}
              >
                <option value="">
                  扩展内置默认：
                  {field.options.find(
                    (option) => option.value === field.default_value,
                  )?.label || "由扩展决定"}
                </option>
                {field.options.map((option) => (
                  <option key={option.value} value={option.value}>
                    {option.label}
                  </option>
                ))}
              </select>
            </Field>
          ))}
        {Boolean(
          item.turn_settings?.length ||
            Object.keys(item.settings_schema?.properties || {}).length,
        ) && (
          <Button
            type="submit"
            form={`extension-config-${item.id}`}
            disabled={busy}
          >
            保存扩展默认设置
          </Button>
        )}
      </section>
      <details
        className="settings-section extension-advanced"
        open={item.id !== "cc.endview.affectweave"}
      >
        <summary>扩展运行与高级配置</summary>
        <p className="form-hint">
          程序、原始配置与故障处理。上方控件与原始 JSON 使用同一份设置。
        </p>
        <fieldset disabled={busy}>
          <label className="check-line">
            <input
              type="checkbox"
              checked={item.required}
              onChange={(event) =>
                void perform(async () => {
                  await api(prefix + "/update", {
                    required: event.target.checked,
                  });
                })
              }
            />
            扩展失败时阻止本轮
          </label>
          {item.source === "workspace" && (
            <Button
              variant="outline"
              onClick={() => {
                if (
                  window.confirm(
                    item.workspace_trusted
                      ? "取消信任当前工作区扩展？"
                      : "信任此工作区扩展？启用后会运行其中的程序。",
                  )
                )
                  void perform(async () => {
                    await api("extensions/trust", {
                      trusted: !item.workspace_trusted,
                    });
                  });
              }}
            >
              {item.workspace_trusted ? "取消信任工作区" : "信任工作区"}
            </Button>
          )}
          <form
            id={`extension-config-${item.id}`}
            onSubmit={(event) => {
              event.preventDefault();
              void perform(async () => {
                const latest = (
                  await api<{ extensions: Extension[] }>("extensions")
                ).extensions.find((entry) => entry.id === item.id);
                if (
                  !latest ||
                  JSON.stringify(latest.settings || {}, null, 2) !==
                    form.settingsBase ||
                  JSON.stringify(latest.env_from || {}, null, 2) !==
                    form.envBase
                )
                  throw new Error(
                    "扩展配置已在其他入口修改。请先读取最新配置，再合并此处草稿。",
                  );
                const saved = await api<Extension>(prefix + "/update", {
                  settings: objectJSON(form.settings, "设置"),
                  env_from: objectJSON(form.envFrom, "环境变量映射"),
                });
                const nextSettings = JSON.stringify(
                    saved.settings || {},
                    null,
                    2,
                  ),
                  nextEnv = JSON.stringify(saved.env_from || {}, null, 2);
                change({
                  settings: nextSettings,
                  envFrom: nextEnv,
                  settingsBase: nextSettings,
                  envBase: nextEnv,
                });
                clearFormDraft(draftID);
                setResult("扩展配置已保存。");
              });
            }}
          >
            <Field label="扩展设置（JSON）">
              <textarea
                rows={7}
                disabled={!item.available}
                value={form.settings}
                onChange={(event) =>
                  change({ ...form, settings: event.target.value })
                }
              />
            </Field>
            <Field
              label="环境变量映射（JSON）"
              hint="只引用已有变量名，不直接填写秘密。"
            >
              <textarea
                rows={4}
                disabled={!item.available}
                value={form.envFrom}
                onChange={(event) =>
                  change({ ...form, envFrom: event.target.value })
                }
              />
            </Field>
            <div className="provider-actions">
              <span className="form-hint">
                {dirty ? "有未保存的修改" : "与已保存配置一致"}
              </span>
              <Button type="submit" disabled={!item.available}>
                保存扩展配置
              </Button>
              {dirty && (
                <Button
                  type="button"
                  variant="ghost"
                  onClick={() => {
                    if (
                      window.confirm("放弃这份高级配置草稿，读取已保存的值？")
                    ) {
                      void perform(async () => {
                        const latest = await api<Extension>(prefix + "/view");
                        const savedSettings = JSON.stringify(
                            latest.settings || {},
                            null,
                            2,
                          ),
                          savedEnv = JSON.stringify(
                            latest.env_from || {},
                            null,
                            2,
                          );
                        change({
                          settings: savedSettings,
                          envFrom: savedEnv,
                          settingsBase: savedSettings,
                          envBase: savedEnv,
                        });
                        clearFormDraft(draftID);
                      });
                    }
                  }}
                >
                  读取已保存配置
                </Button>
              )}
              <Button
                type="button"
                variant="outline"
                onClick={() =>
                  void perform(async () => {
                    await api(prefix + "/restart", {});
                    setResult("扩展已重启。");
                  })
                }
              >
                重启
              </Button>
              <Button
                type="button"
                variant="ghost"
                disabled={remote}
                onClick={() =>
                  void perform(async () =>
                    setLogs(await apiText(prefix + "/logs")),
                  )
                }
              >
                {remote ? "日志请在本机查看" : "日志"}
              </Button>
            </div>
          </form>
          <div className="settings-section">
            <Button
              variant="ghost"
              disabled={item.source !== "user" || item.enabled || item.required}
              onClick={() => {
                if (
                  window.confirm(
                    "移除此已停用的用户扩展？扩展持久数据保留；工作区扩展请在原目录管理。",
                  )
                )
                  void perform(async () => {
                    await api(prefix + "/delete", {});
                    setResult("扩展已移除，持久数据保留。");
                  });
              }}
            >
              移除扩展
            </Button>
            <Button
              variant="ghost"
              onClick={() => {
                if (
                  window.confirm(
                    "清空此扩展的全部持久数据？此操作不可撤销，请先备份。",
                  )
                )
                  void perform(async () => {
                    await api(prefix + "/clear-data", {});
                    setResult("扩展数据已清空。");
                  });
              }}
            >
              清空扩展数据
            </Button>
          </div>
        </fieldset>
      </details>
      <Result error={error} text={result} />
      {logs && <pre className="settings-output">{logs}</pre>}
    </>
  );
}
