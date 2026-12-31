import { allowProviderExit, markProviderSecret } from "@/lib/drafts";
import { useEffect, useRef, useState } from "react";
import { Plus, RefreshCw, Trash2, Zap } from "lucide-react";
import { api, APIError } from "@/lib/api/client";
import type { Model, ReasoningCapabilities } from "@/lib/api/types";
import {
  ReasoningChoice,
  reasoningSelection,
  reasoningValue,
} from "@/components/ReasoningChoice";
import {
  current,
  loadEnvironment,
  notify,
  useRuntime,
} from "@/lib/store/runtime";
import { clearFormDraft } from "@/lib/drafts";
import { ControlPreview } from "@/components/ControlPreview";
import { Button } from "@/components/ui/button";
import { Choice, Toggle } from "@/components/Choice";
import { useResourceList } from "./ResourceList";
import {
  DraftStatus,
  Field,
  Loading,
  Result,
  useFormDraft,
  useResource,
} from "./shared";

interface Profile {
  id: string;
  name: string;
  base_url: string;
  protocol: string;
  source: string;
  note?: string;
  hint?: string;
  env_name?: string;
  needs_reentry?: boolean;
  last_check?: { result?: string };
}
interface Preset {
  id: string;
  name: string;
  base_url: string;
  protocol: string;
  model: string;
  models?: string[];
}
interface Keys {
  profiles: Profile[];
  presets: Preset[];
  revision: number;
}
interface KeyForm extends Record<string, unknown> {
  revision: number;
  id: string;
  name: string;
  base_url: string;
  protocol: string;
  source: string;
  note: string;
  enable: boolean;
}
interface Probe {
  category: string;
  models?: string[];
  detail?: string;
}
const probes = new Map<string, Probe>();
let lastSelected = "";

export default function Providers({ onUseModel }: { onUseModel: () => void }) {
  const resource = useResource<Keys>("keys");
  const env = useRuntime().environment;
  const models = Object.values(env?.models ?? {});
  const list = useResourceList(
    resource.value?.profiles ?? [],
    "Provider 或模型",
    (p) =>
      [
        p.name,
        p.protocol,
        ...models.filter((m) => m.key === p.id).map((m) => m.model),
      ].join(" "),
    [
      ["已启用", (p) => !!env?.providers?.[p.id]],
      ["需补凭据", (p) => !!p.needs_reentry],
    ],
  );
  const [selected, setSelected] = useState(lastSelected);
  function choose(id: string) {
    lastSelected = id;
    setSelected(id);
  }
  if (!resource.value) return <Loading error={resource.error} />;
  const profile = resource.value.profiles.find((item) => item.id === selected);
  return (
    <>
      {list.controls}
      <div
        className={`providers-layout ${!resource.value.profiles.length ? "resource-empty" : ""}`}
      >
        <nav className="provider-list" aria-label="Provider 配置">
          <strong className="resource-heading">
            Provider <span>{resource.value.profiles.length}</span>
          </strong>
          {list.rows.map((item) => (
            <button
              key={item.id}
              className={selected === item.id ? "selected" : ""}
              aria-current={selected === item.id ? "true" : undefined}
              onClick={() => {
                if (selected === item.id || allowProviderExit())
                  choose(item.id);
              }}
            >
              <strong>{item.name}</strong>
              <small
                className="provider-address"
                title={item.base_url}
                data-tone={item.needs_reentry ? "warning" : undefined}
              >
                {item.needs_reentry ? "需补凭据" : item.base_url}
              </small>
            </button>
          ))}
          <Button
            variant="outline"
            aria-pressed={!profile}
            onClick={() => {
              if (!profile || allowProviderExit()) choose("");
            }}
          >
            <Plus size={15} />
            新增 Provider
          </Button>
        </nav>
        <ProviderEditor
          key={profile?.id || "new"}
          profile={profile}
          presets={resource.value.presets}
          revision={resource.value.revision}
          onRead={resource.reload}
          onUseModel={onUseModel}
          onSaved={async (id) => {
            await resource.reload();
            list.reset();
            choose(id);
          }}
        />
      </div>
    </>
  );
}

function ProviderEditor({
  profile,
  presets,
  revision,
  onRead,
  onSaved,
  onUseModel,
}: {
  profile?: Profile;
  presets: Preset[];
  revision: number;
  onRead: () => Promise<Keys>;
  onSaved: (id: string) => Promise<void>;
  onUseModel: () => void;
}) {
  const env = useRuntime().environment;
  const draftID = `provider:${profile?.id || "new"}`;
  const [form, change, dirty] = useFormDraft<KeyForm>(
    draftID,
    {
      revision,
      id: profile?.id || "",
      name: profile?.name || "",
      base_url: profile?.base_url || "",
      protocol: profile?.protocol || "openai-compatible",
      source: profile?.source || "saved",
      note: profile?.note || "",
      enable: false,
    },
    true,
  );
  const [secret, setSecret] = useState("");
  useEffect(() => {
    if (!secret) return;
    markProviderSecret(true);
    const warn = (e: BeforeUnloadEvent) => {
      e.preventDefault();
      e.returnValue = true;
    };
    window.addEventListener("beforeunload", warn);
    return () => {
      markProviderSecret(false);
      window.removeEventListener("beforeunload", warn);
    };
  }, [Boolean(secret)]);
  const [busy, setBusy] = useState(false),
    [error, setError] = useState(""),
    [result, setResult] = useState("");
  const [probe, setProbe] = useState<Probe | undefined>(
    profile ? probes.get(profile.id) : undefined,
  );
  const [manual, setManual] = useState(""),
    [query, setQuery] = useState("");
  const [starter, setStarter] = useState<{ name: string; fromProbe: boolean }>({
    name: "",
    fromProbe: false,
  });
  const [presetID, setPresetID] = useState("");
  const firstModelSetup =
    !profile &&
    env &&
    !Object.keys(env.models || {}).length &&
    form.protocol !== "search";
  const officialDeepSeek =
    form.protocol === "openai-compatible" &&
    /^https:\/\/api\.deepseek\.com(?:\/v1)?\/?$/i.test(form.base_url.trim());
  const starterModel = starter.name.trim() || (officialDeepSeek && presetID === "deepseek" ? "deepseek-flash" : "");
  const useModel = Boolean(firstModelSetup && starterModel);
  const models = Object.entries(env?.models || {}).filter(
    ([, model]) => model.key === profile?.id,
  );
  function updateForm(next: KeyForm) {
    if (
      form.base_url.trim() !== next.base_url.trim() ||
      form.protocol !== next.protocol
    ) {
      if (profile) probes.delete(profile.id);
      setProbe(undefined);
      setQuery("");
      setStarter((current) =>
        current.fromProbe ? { name: "", fromProbe: false } : current,
      );
      setResult("");
    }
    change(next);
  }
  function field<K extends keyof KeyForm>(name: K, value: KeyForm[K]) {
    updateForm({ ...form, [name]: value });
  }
  async function perform(action: () => Promise<void>) {
    setBusy(true);
    setError("");
    setResult("");
    try {
      await action();
    } catch (error) {
      if (
        error instanceof APIError &&
        ["reauthentication_required", "control_stale"].includes(error.code)
      )
        setSecret("");
      if (error instanceof APIError && error.code === "control_stale")
        await onRead().catch(() => {});
      setError(error instanceof Error ? error.message : "操作失败。");
    } finally {
      setBusy(false);
    }
  }
  function request() {
    const { enable, revision, ...request } = form;
    return { ...request, key: secret, expected_revision: revision };
  }
  async function save(modelName = "") {
    await perform(async () => {
      const saved = await api<Profile>(
        profile ? `keys/${encodeURIComponent(profile.id)}/update` : "keys",
        request(),
      );
      clearFormDraft(draftID);
      setSecret("");
      change({ ...form, enable: false });
      clearFormDraft(draftID);
      let incomplete = "";
      if (modelName) {
        try {
          await api("models/enable", { key: saved.id, model: modelName });
        } catch (error) {
          incomplete = `连接已保存，模型未添加：${(error as Error).message}`;
        }
      }
      if (
        !profile &&
        !incomplete &&
        (form.enable || modelName) &&
        form.protocol !== "search"
      ) {
        try {
          await api("providers", { id: saved.id, enabled: true }, "PUT");
        } catch (error) {
          incomplete = `连接已保存，Provider 未启用：${error instanceof Error ? error.message : "请重新开启"}`;
        }
      }
      if (probe) probes.set(saved.id, probe);
      await loadEnvironment();
      await onSaved(saved.id);
      if (incomplete) notify(incomplete);
      else if (modelName) {
        notify(`模型 ${modelName} 已就绪。`);
        onUseModel();
      } else setResult("配置已保存。");
    });
  }
  async function test() {
    await perform(async () => {
      const unchanged =
        profile &&
        !secret &&
        form.name === profile.name &&
        form.protocol === profile.protocol &&
        form.base_url === profile.base_url &&
        form.source === profile.source &&
        form.note === (profile.note || "");
      const value = await api<Probe>(
        "keys/test",
        unchanged ? { id: profile.id } : request(),
      );
      if (unchanged) probes.set(profile.id, value);
      setProbe(value);
      if (
        firstModelSetup &&
        value.category === "ok" &&
        value.models?.length === 1
      )
        setStarter((current) =>
          current.name && !current.fromProbe
            ? current
            : { name: value.models![0], fromProbe: true },
        );
      else
        setStarter((current) =>
          current.fromProbe ? { name: "", fromProbe: false } : current,
        );
      setResult(
        value.category === "ok"
          ? `连接成功，返回 ${value.models?.length || 0} 个模型。`
          : `连接测试：${value.category}${value.detail ? "，" + value.detail : ""}`,
      );
    });
  }
  async function add(model: string) {
    if (!profile || !model.trim()) return;
    await perform(async () => {
      await api("models/enable", {
        key: profile.id,
        model: model.trim(),
        default: !Object.keys(env?.models || {}).length,
      });
      await loadEnvironment();
      setManual("");
      setResult("模型已添加。");
    });
  }
  async function removeModel(id: string) {
    const remaining = Object.keys(env?.models || {}).filter(
      (key) => key !== id,
    );
    let next = "";
    if (env?.default_model === id && remaining.length) {
      next =
        window.prompt(
          `删除默认模型，请选择新的默认模型 ID：\n${remaining.join("\n")}`,
          remaining[0],
        ) || "";
      if (!next) return;
    } else if (
      !window.confirm(
        `删除模型 ${env?.models[id]?.model || id}？历史记录保留。`,
      )
    )
      return;
    await perform(async () => {
      await api(`models/${encodeURIComponent(id)}/disable`, {
        new_default: next,
      });
      await loadEnvironment();
    });
  }
  async function removeProvider() {
    if (
      !profile ||
      !window.confirm(
        `删除 Provider“${profile.name}”和引用它的 ${models.length} 个模型？历史记录保留。`,
      )
    )
      return;
    let next = "";
    if (models.some(([id]) => id === env?.default_model)) {
      const remaining = Object.keys(env?.models || {}).filter(
        (id) => !models.some(([other]) => id === other),
      );
      if (remaining.length) {
        next =
          window.prompt(
            "请输入替代默认模型 ID：\n" + remaining.join("\n"),
            remaining[0],
          ) || "";
        if (!next) return;
      }
    }
    await perform(async () => {
      await api(`keys/${encodeURIComponent(profile.id)}/delete`, {
        disable_models: Boolean(models.length),
        new_default: next,
      });
      clearFormDraft(draftID);
      probes.delete(profile.id);
      await loadEnvironment();
      await onSaved("");
    });
  }
  const available = [...new Set(probe?.models || [])].filter(
    (name) => !models.some(([, model]) => model.model === name),
  );
  const recommended = presets.find(
    (item) =>
      item.base_url === profile?.base_url &&
      item.protocol === profile?.protocol,
  );
  const recommendations = (
    recommended?.models || (recommended ? [recommended.model] : [])
  ).filter((name) => !models.some(([, model]) => model.model === name));
  return (
    <div className="provider-editor">
      <form
        onSubmit={(event) => {
          event.preventDefault();
          void save(useModel ? starterModel : "");
        }}
      >
        <fieldset disabled={busy}>
          <div className="section-title">
            <h2>{profile?.name || "新增 Provider"}</h2>
            {profile && (
              <button
                type="button"
                title="删除 Provider"
                aria-label="删除 Provider"
                onClick={removeProvider}
              >
                <Trash2 size={16} />
              </button>
            )}
          </div>
          {!profile && (
            <Field label="预设">
              <Choice
                label="Provider 预设"
                value={presetID || "custom"}
                options={[
                  ["custom", "自定义"],
                  ...presets.map(
                    (item) => [item.id, item.name] as [string, string],
                  ),
                ]}
                onChange={(id) => {
                  setPresetID(id);
                  const preset = presets.find((item) => item.id === id);
                  if (id === "deepseek" && !profile) {
                    setStarter({name: "deepseek-flash", fromProbe: true});
                  }
                  if (preset)
                    updateForm({
                      ...form,
                      name: preset.name,
                      base_url: preset.base_url,
                      protocol: preset.protocol,
                    });
                }}
              />
            </Field>
          )}
          {profile && (
            <div className="setting-line">
              <span>
                启用此 Provider
                <small className="form-hint">即时生效</small>
              </span>
              <Toggle
                label="启用此 Provider"
                checked={Boolean(env?.providers?.[profile.id])}
                onChange={(enabled) =>
                  void perform(async () => {
                    await api("providers", { id: profile.id, enabled }, "PUT");
                    await loadEnvironment();
                  })
                }
              />
            </div>
          )}
          <div className="form-grid">
            <Field label="名称">
              <input
                name="provider_name"
                autoComplete="off"
                required
                maxLength={64}
                value={form.name}
                onChange={(event) => field("name", event.target.value)}
              />
            </Field>
            <Field label="协议">
              <Choice
                label="Provider 协议"
                disabled={Boolean(profile && models.length)}
                value={form.protocol}
                options={[
                  ["openai-compatible", "OpenAI 兼容"],
                  ["anthropic", "Anthropic Messages"],
                  ["search", "搜索 API（不提供模型）"],
                ]}
                onChange={(value) => field("protocol", value)}
              />
            </Field>
            <Field label="服务地址">
              <input
                required
                type="url"
                name="provider_base_url"
                autoComplete="off"
                spellCheck={false}
                value={form.base_url}
                onChange={(event) => field("base_url", event.target.value)}
                placeholder="https://api.example.com/v1"
              />
            </Field>
            {profile?.source === "env" ? (
              <Field label="Key 来源">
                <span>环境变量：{profile.env_name}</span>
              </Field>
            ) : (
              <Field
                label="API Key"
                hint={
                  profile?.hint
                    ? `已保存 ****${profile.hint}，留空保持不变`
                    : "仅在当前页面暂存"
                }
              >
                <input
                  type="password"
                  name="provider_api_key"
                  spellCheck={false}
                  autoComplete="new-password"
                  value={secret}
                  onChange={(event) => setSecret(event.target.value)}
                />
              </Field>
            )}
          </div>
          {profile?.source !== "env" && (
            <label className="check-line">
              <input
                type="checkbox"
                checked={form.source === "none"}
                onChange={(event) =>
                  field("source", event.target.checked ? "none" : "saved")
                }
              />
              无需 Key（仅回环服务）
            </label>
          )}
          <details className="provider-notes" open={Boolean(form.note)}>
            <summary>备注</summary>
            <Field label="备注">
              <textarea
                rows={2}
                maxLength={200}
                value={form.note}
                onChange={(event) => field("note", event.target.value)}
              />
            </Field>
          </details>
          {officialDeepSeek && (
            <div className="form-hint">
              <span>DeepSeek · 按实际调用计费</span>
              {models.map(([id,m])=>m.deepseek_status && (
                <div key={id} className="flex flex-wrap gap-x-4 gap-y-1">
                  <strong>{m.model}</strong>
                  {Object.entries({vision:"视觉",files:"文件",ocr:"OCR",web:"联网",voice:"语音",desktop:"桌面"}).map(([key,name])=>(
                    <span key={key}>{name} · {m.deepseek_status?.[key]}</span>
                  ))}
                </div>
              ))}
            </div>
          )}
          {firstModelSetup && (
            <div className="form-grid">
              <Field label="首个模型">
                <input
                  name="initial_model"
                  value={starter.name || (officialDeepSeek && presetID === "deepseek" ? starterModel : "")}
                  onChange={(event) =>
                    setStarter({ name: event.target.value, fromProbe: false })
                  }
                  maxLength={256}
                  autoComplete="off"
                  spellCheck={false}
                  placeholder={
                    presets.find((item) => item.id === presetID)?.model ||
                    "模型 ID"
                  }
                />
              </Field>
              {(probe?.models?.length ?? 0) > 1 && (
                <Field label="连接返回的模型">
                  <Choice
                    label="连接返回的模型"
                    value={
                      probe?.models?.includes(starterModel) ? starterModel : ""
                    }
                    options={(probe?.models ?? []).map((name) => [name, name])}
                    onChange={(name) => setStarter({ name, fromProbe: true })}
                  />
                </Field>
              )}
            </div>
          )}
          {!profile && form.protocol !== "search" && !useModel && (
            <label className="check-line">
              <input
                type="checkbox"
                checked={form.enable}
                onChange={(event) => field("enable", event.target.checked)}
              />
              保存后启用 Provider
            </label>
          )}
          <div className="settings-savebar">
            <DraftStatus
              dirty={dirty}
              busy={busy}
              cleanLabel={profile ? undefined : "尚未创建配置"}
              hint={dirty ? "刷新前请保存修改。" : undefined}
            />
            <div className="provider-actions">
              <Button
                variant="outline"
                type="button"
                onClick={test}
                disabled={form.protocol === "search"}
              >
                <Zap size={15} />
                测试连接
              </Button>
              <Button type="submit" disabled={form.revision !== revision}>
                {busy ? "处理中…" : useModel ? "保存并使用模型" : "保存配置"}
              </Button>
              <Button
                type="button"
                variant="ghost"
                title="读取已保存的配置"
                disabled={busy}
                onClick={() =>
                  void perform(async () => {
                    if (
                      dirty &&
                      !window.confirm("放弃草稿并读取已保存的 Provider 配置？")
                    )
                      return;
                    const current = await onRead();
                    const entry = current.profiles.find(
                      (item) => item.id === profile?.id,
                    );
                    if (profile && !entry) {
                      setError("此 Provider 已删除，请重新选择。");
                      return;
                    }
                    setSecret("");
                    updateForm({
                      revision: current.revision,
                      id: entry?.id || "",
                      name: entry?.name || "",
                      base_url: entry?.base_url || "",
                      protocol: entry?.protocol || "openai-compatible",
                      source: entry?.source || "saved",
                      note: entry?.note || "",
                      enable: false,
                    });
                    clearFormDraft(draftID);
                  })
                }
              >
                <RefreshCw size={16} aria-hidden="true" />
                <span className="sr-only">读取已保存的配置</span>
              </Button>
            </div>
          </div>
        </fieldset>
      </form>
      <Result
        error={error}
        text={dirty && result === "配置已保存。" ? undefined : result}
      />
      {form.protocol !== "search" ? (
        <section className="settings-section">
          <div className="section-title">
            <h2>模型</h2>
            {profile && (
              <button
                title="重新获取模型"
                aria-label="重新获取模型"
                disabled={busy}
                onClick={() =>
                  void perform(async () => {
                    const value = await api<Probe>(
                      `keys/${encodeURIComponent(profile.id)}/models`,
                      {},
                    );
                    probes.set(profile.id, value);
                    setProbe(value);
                    setResult(`获取到 ${value.models?.length || 0} 个模型。`);
                  })
                }
              >
                <RefreshCw size={15} />
              </button>
            )}
          </div>
          {probe && (
            <Field label={`返回的模型（${probe.models?.length || 0}）`}>
              <input
                type="search"
                value={query}
                onChange={(event) => setQuery(event.target.value)}
                placeholder="筛选具体型号"
              />
            </Field>
          )}
          <ul className="settings-model-list">
            {models.map(([id, model]) => (
              <li key={id}>
                <div>
                  <strong>{model.model || id}</strong>
                  <small>
                    {id}
                    {env?.default_model === id ? " · 默认模型" : ""}
                  </small>
                </div>
                <Button
                  variant="ghost"
                  disabled={busy || env?.default_model === id}
                  onClick={() =>
                    void perform(async () => {
                      await api("models/default", { id });
                      await loadEnvironment();
                    })
                  }
                >
                  设为默认
                </Button>
                <ModelOptions
                  id={id}
                  model={model}
                  onChange={loadEnvironment}
                />
                <button
                  aria-label={`删除模型 ${model.model || id}`}
                  disabled={busy}
                  onClick={() => removeModel(id)}
                >
                  <Trash2 size={15} />
                </button>
              </li>
            ))}
            {(probe?.models || [])
              .filter(
                (name) =>
                  !models.some(([, model]) => model.model === name) &&
                  (!query || name.toLowerCase().includes(query.toLowerCase())),
              )
              .map((name) => (
                <li key={name}>
                  <strong>{name}</strong>
                  <Button
                    variant="ghost"
                    disabled={!profile || busy}
                    onClick={() => add(name)}
                  >
                    添加
                  </Button>
                </li>
              ))}
          </ul>
          {!profile && (
            <p className="form-hint">保存 Provider 后可添加模型。</p>
          )}
          {recommendations.length > 0 && (
            <div className="inline-form">
              {recommendations.map((name) => (
                <Button
                  key={name}
                  variant="outline"
                  disabled={!profile || busy}
                  onClick={() => add(name)}
                >
                  添加预设 · {name}
                </Button>
              ))}
            </div>
          )}
          <div className="inline-form">
            <Field label="手动填写模型">
              <input
                value={manual}
                onChange={(event) => setManual(event.target.value)}
                maxLength={256}
                placeholder={
                  presets.find((item) => item.id === presetID)?.model ||
                  "服务商模型名称"
                }
              />
            </Field>
            <Button
              variant="outline"
              disabled={!profile || busy || !manual.trim()}
              onClick={() => add(manual)}
            >
              添加
            </Button>
          </div>
          {available.length > 0 && (
            <Button
              variant="outline"
              disabled={!profile || busy}
              onClick={() =>
                void perform(async () => {
                  await api("models/enable-batch", {
                    key: profile!.id,
                    models: available,
                  });
                  await loadEnvironment();
                  setResult("可用模型已添加。");
                })
              }
            >
              自动填充 {available.length} 个模型
            </Button>
          )}
        </section>
      ) : (
        <p className="settings-scope-hint">
          此 Key 用于搜索，不会请求模型列表。请到“连接与数据 →
          联网搜索”绑定、保存并测试搜索连接。
        </p>
      )}
    </div>
  );
}

function modelCapabilityDraft(id: string, model: Model) {
  const initial = model.capabilities || {};
  const vision = (initial.vision || {}) as Record<string, unknown>;
  return {
    ...initial,
    _dirty: false,
    _expected_revisions: model.expected_revisions || {
      ["config.model:" + id]: 1,
    },
    vision: {
      enabled: false,
      png: true,
      jpeg: true,
      max_image_encoded_bytes: 8 * 1024 ** 2,
      max_side: 4096,
      max_images: 8,
      max_request_bytes: 32 * 1024 ** 2,
      ...(vision.enabled ? vision : {}),
    },
  };
}

function ModelOptions({
  id,
  model,
  onChange,
}: {
  id: string;
  model: Model;
  onChange: () => Promise<void>;
}) {
  const [open, setOpen] = useState(false),
    [error] = useState("");
  const initial = model.capabilities || {};
  const fresh = modelCapabilityDraft(id, model);
  const baseline = useRef(JSON.stringify([initial, model.expected_revisions]));
  const dirty = useRef(false);
  const [caps, replaceCaps] = useFormDraft<
    Record<string, unknown> & {
      vision: {
        enabled: boolean;
        png: boolean;
        jpeg: boolean;
        max_image_encoded_bytes: number;
        max_side: number;
        max_images: number;
        max_request_bytes: number;
      };
    }
  >("model-caps:" + id, fresh);
  function change(next: typeof caps) {
    dirty.current = true;
    replaceCaps({ ...next, _dirty: true });
  }
  useEffect(() => {
    const next = JSON.stringify([initial, model.expected_revisions]);
    if (next !== baseline.current && !dirty.current && !caps._dirty) {
      replaceCaps(fresh);
    }
    baseline.current = next;
  }, [model]);
  const { _expected_revisions, _dirty, ...capabilities } = caps;
  void _dirty;
  const conflict =
    JSON.stringify(_expected_revisions) !==
    JSON.stringify(model.expected_revisions || { ["config.model:" + id]: 1 });
  const vision = caps.vision;
  const reasoning = (caps.reasoning || {}) as ReasoningCapabilities;
  const argumentsForSave = {
    id,
    capabilities: { ...capabilities, vision: vision.enabled ? vision : {} },
  };
  return (
    <details
      open={open}
      onToggle={(event) => setOpen(event.currentTarget.open)}
      className="model-options"
    >
      <summary>能力</summary>
      <Field label="上下文窗口（token，0 为自动）">
        <input
          type="number"
          min={0}
          step={1}
          value={Number(caps.context_window_tokens) || 0}
          onChange={(event) =>
            change({
              ...caps,
              context_window_tokens: Number(event.target.value),
            })
          }
        />
      </Field>
      {conflict && (
        <p className="inline-warning">
          模型配置已在其他位置更新。草稿仍保留，请核对后重新载入当前配置。
          <Button
            variant="outline"
            onClick={() => {
              if (!window.confirm("放弃此表单草稿并读取已保存的模型配置？"))
                return;
              replaceCaps(fresh);
              dirty.current = false;
            }}
          >
            重新载入
          </Button>
        </p>
      )}
      <p className="form-hint">能力声明未经服务商验证。</p>
      <div className="form-grid">
        {(
          [
            ["protocol", "请求协议", ["chat", "responses"]],
            ["streaming", "流式输出", ["none", "supported"]],
            ["tools", "工具调用", ["none", "supported"]],
            ["web_search", "搜索工具", ["none", "supported"]],
            ["parallel_tools", "并行工具声明", ["none", "supported"]],
            ["embeddings", "向量接口声明（无自动检索）", ["none", "supported"]],
            ["usage", "用量返回", ["optional", "required"]],
            ["finish_reason", "结束原因", ["standard"]],
            ["error_policy", "错误契约", ["manual"]],
            [
              "token_limit",
              "输出 token 字段",
              ["max_tokens", "max_completion_tokens"],
            ],
            ["strength", "路由强度", ["light", "standard", "strong"]],
          ] as const
        ).map(([field, label, values]) => (
          <Field key={field} label={label}>
            <Choice
              label={label}
              value={String(caps[field] || "__default")}
              options={[
                ["__default", "使用默认声明"],
                ...values.map((value) => [value, value] as [string, string]),
              ]}
              onChange={(value) =>
                change({ ...caps, [field]: value === "__default" ? "" : value })
              }
            />
          </Field>
        ))}
        {(
          [
            ["context_bytes", "模型上下文字节上限"],
            ["output_tokens", "模型输出 token 上限"],
          ] as const
        ).map(([field, label]) => (
          <Field key={field} label={label}>
            <input
              type="number"
              min={0}
              value={Number(caps[field]) || 0}
              onChange={(event) =>
                change({ ...caps, [field]: Number(event.target.value) })
              }
            />
          </Field>
        ))}
      </div>
      <label className="check-line">
        <input
          type="checkbox"
          checked={Boolean(vision.enabled)}
          onChange={(event) =>
            change({
              ...caps,
              vision: { ...vision, enabled: event.target.checked },
            })
          }
        />
        启用图片输入声明
      </label>
      <fieldset className="form-grid">
        <legend>思考控制（按具体模型声明）</legend>
        <Field label="思考协议">
          <Choice
            label="思考协议"
            value={reasoning.control || "none"}
            options={[
              ["none", "未声明 / 不发送参数"],
              ["deepseek", "DeepSeek 思考协议"],
              ["openai", "OpenAI 思考等级"],
              ["anthropic", "Anthropic 自适应思考"],
            ]}
            onChange={(control) =>
              change({
                ...caps,
                reasoning: control === "none" ? {} : { control },
              })
            }
          />
        </Field>
        {reasoning.control && reasoning.control !== "none" && (
          <>
            <Field label="声明的等级（逗号分隔；新值可自行声明）">
              <input
                value={reasoning.efforts || ""}
                placeholder={
                  reasoning.control === "deepseek"
                    ? "low,high,max"
                    : "none,low,medium,high"
                }
                onChange={(event) =>
                  change({
                    ...caps,
                    reasoning: { ...reasoning, efforts: event.target.value },
                  })
                }
              />
            </Field>
            <ReasoningChoice
              caps={reasoning}
              info={model.reasoning_info}
              protocol={String(caps.protocol || "chat")}
              value={reasoningValue(reasoning.default)}
              inherit={false}
              label="主回答默认思考"
              onChange={(value) =>
                change({
                  ...caps,
                  reasoning: {
                    ...reasoning,
                    default: reasoningSelection(value),
                  },
                })
              }
            />
            <ReasoningChoice
              caps={reasoning}
              info={model.reasoning_info}
              protocol={String(caps.protocol || "chat")}
              value={reasoningValue(reasoning.auxiliary)}
              inherit={false}
              label="压缩 / 扩展分析思考"
              onChange={(value) =>
                change({
                  ...caps,
                  reasoning: {
                    ...reasoning,
                    auxiliary: reasoningSelection(value),
                  },
                })
              }
            />
            <p className="form-hint">
              辅助思考用于压缩和扩展分析。“服务商默认”不指定思考参数，并非关闭。
            </p>
            <p className="form-hint">
              {model.reasoning_info ? (
                <>
                  官方能力核对于 {model.reasoning_info.checked_at}；
                  <a
                    href={model.reasoning_info.source}
                    target="_blank"
                    rel="noreferrer"
                  >
                    查看来源
                  </a>
                  。未覆盖的声明标为“未经官方核对”，不会据此自动探测或扩大输出额度。
                </>
              ) : (
                "此型号未在官方核对清单中；声明的等级均未经官方核对。"
              )}
            </p>
          </>
        )}
      </fieldset>
      {vision.enabled && (
        <>
          {(
            [
              ["png", "PNG"],
              ["jpeg", "JPEG"],
            ] as const
          ).map(([field, label]) => (
            <label className="check-line" key={field}>
              <input
                type="checkbox"
                checked={Boolean(vision[field])}
                onChange={(event) =>
                  change({
                    ...caps,
                    vision: { ...vision, [field]: event.target.checked },
                  })
                }
              />
              {label}
            </label>
          ))}
          <div className="form-grid">
            {(
              [
                ["max_image_encoded_bytes", "单图 Base64 最多字节"],
                ["max_side", "最长边像素"],
                ["max_images", "单请求最多图片"],
                ["max_request_bytes", "整个请求最多字节"],
              ] as const
            ).map(([field, label]) => (
              <Field key={field} label={label}>
                <input
                  type="number"
                  min={1}
                  step={1}
                  value={Number(vision[field]) || 1}
                  onChange={(event) =>
                    change({
                      ...caps,
                      vision: {
                        ...vision,
                        [field]: Number(event.target.value),
                      },
                    })
                  }
                />
              </Field>
            ))}
          </div>
        </>
      )}
      <ControlPreview
        kind="model.set_profile"
        disabled={conflict}
        expectedRevisions={_expected_revisions as Record<string, number>}
        arguments={argumentsForSave}
        onSaved={async () => {
          await onChange();
          const saved = current().environment?.models[id];
          if (saved) replaceCaps(modelCapabilityDraft(id, saved));
          dirty.current = false;
          clearFormDraft("model-caps:" + id);
          notify("模型配置已保存");
        }}
        label="预览并保存模型配置"
      />
      <Result error={error} />
    </details>
  );
}
