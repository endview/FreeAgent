import {
  ChannelLive,
  channelStateKind,
  type ChannelHealth,
  type ChannelStateKind,
  type LiveChannels,
} from "./ChannelLive";
import { useState, useEffect, useCallback, useRef } from "react";
import {
  ChevronRight,
  KeyRound,
  ListFilter,
  Plus,
  Search,
  X,
} from "lucide-react";
import { RoomAssistants } from "../instances/RoomAssistants";
import { WeixinLogin } from "./WeixinLogin";
import { api, APIError, remote } from "@/lib/api/client";
import { clearFormDraft } from "@/lib/drafts";
import { loadNavigation } from "@/lib/store/runtime";
import { Button } from "@/components/ui/button";
import { Choice } from "@/components/Choice";
import { TelegramGroupPolicy } from "./TelegramGroupPolicy";
import { TelegramAdminBinding } from "./TelegramAdminBinding";
import { ChatAdminBinding } from "./ChatAdminBinding";
import {
  Field,
  Loading,
  Result,
  lines,
  useFormDraft,
  useResource,
} from "./shared";

interface Connection {
  id: string;
  source: string;
  application_id: string;
  credential: string;
  enabled: boolean;
  listen?: string;
  plain_text?: boolean;
  disable_typing?: boolean;
  reply_stickers?: boolean;
  autonomous_reactions?: boolean;
}
interface Channels {
  expected_revisions: Record<string, number>;
  config: { connections: Connection[] };
  connections?: (ChannelHealth & { diagnostic?: Diagnostic })[];
}
interface Diagnostic {
  since: string;
  updated: string;
  can_read_all?: boolean;
  counts: Record<string, number>;
  groups: Record<string, Record<string, number>>;
  ingress?: {
    advanced_at?: string;
    pending_since?: string;
    waiting_ms?: number;
    retries?: number;
  };
}

const diagnosticLabels: Record<string, string> = {
  received: "收到平台更新",
  filtered: "适配器过滤",
  other_bot_command: "发给其他 Bot 的命令",
  backlog_ignored: "忽略过期更新",
  poll_failed: "平台轮询失败",
  admitted: "已准入",
  not_admitted: "未准入或身份无法核实",
  admission_failed: "准入核查暂时失败，未确认接收",
  inbound_rejected: "路由无效，已记录拒绝",
  background_ignored: "未唤起，未保存正文",
  triggered: "已唤起",
  run_finished: "执行轮次已结束",
  run_failed: "执行出错",
  delivery_sent: "确认已送达",
  delivery_failed: "投递明确失败",
  delivery_unknown: "投递结果未知",
  queue_full: "队列已满，输入未采用",
  background_saved: "临时背景已保存（24 小时）",
};

// Keep diagnostics inside the existing connection section: same type, spacing,
// surfaces and controls; counters are facts, never a success badge for a Run.
function ReceptionDiagnostic({
  value,
  reload,
  telegram,
}: {
  value?: Diagnostic;
  reload: () => void;
  telegram: boolean;
}) {
  const ingress = value?.ingress;
  const waiting = Boolean(ingress?.pending_since);
  const seconds = Math.max(0, Math.floor((ingress?.waiting_ms ?? 0) / 1000));
  const elapsed =
    seconds >= 60
      ? `${Math.floor(seconds / 60)} 分 ${seconds % 60} 秒`
      : `${seconds} 秒`;
  return (
    <details className="settings-section">
      <summary>接收与投递诊断</summary>
      <p className="form-hint">
        {value?.since
          ? `本次连接的观测起点：${new Date(value.since).toLocaleString()}`
          : "尚无观测。未收到更新不代表模型或群权限有错。"}
      </p>
      {telegram && (
        <div role="status" aria-atomic="true">
          <p className={waiting ? "inline-warning" : "form-hint"}>
            <strong>
              入站：
              {waiting ? "等待确认" : ingress ? "无待确认更新" : "尚无观测"}
            </strong>
            {waiting &&
              ` · 已等待 ${elapsed} · 连续重试 ${ingress?.retries ?? 0} 次`}
          </p>
          <p className="form-hint">
            最近一次入站推进：
            {ingress?.advanced_at ? (
              <time dateTime={ingress.advanced_at}>
                {new Date(ingress.advanced_at).toLocaleString()}
              </time>
            ) : (
              "本次连接尚未观测到"
            )}
          </p>
        </div>
      )}
      {telegram && (
        <p className="form-hint">
          全局隐私模式：
          {value?.can_read_all === undefined
            ? "未知，等待平台身份核实"
            : value.can_read_all
              ? "已关闭"
              : "已开启"}
          。Bot
          成为某个群的管理员后，可见范围会扩大；这不会授予工具权限或开启背景保存。
        </p>
      )}
      <Button type="button" variant="outline" onClick={reload}>
        刷新诊断
      </Button>
      <dl className="channel-diagnostics">
        {Object.entries(diagnosticLabels).map(([key, label]) => (
          <div key={key}>
            <dt>{label}</dt>
            <dd>{value?.counts?.[key] || 0}</dd>
          </div>
        ))}
      </dl>
      {Object.entries(value?.groups || {}).map(([chat, counts]) => (
        <details key={chat}>
          <summary>聊天 {chat}</summary>
          <p className="form-hint">
            仅列此聊天实际观测到的事实；其他聊天的流量不能证明这里已收到消息。
          </p>
          <dl className="channel-diagnostics">
            {Object.entries(counts)
              .filter(([key]) => diagnosticLabels[key])
              .map(([key, count]) => (
                <div key={key}>
                  <dt>{diagnosticLabels[key]}</dt>
                  <dd>{count}</dd>
                </div>
              ))}
          </dl>
        </details>
      ))}
    </details>
  );
}
interface Credential {
  id: string;
  name: string;
  protocol: string;
  base_url?: string;
  hint?: string;
}
interface Target {
  source: string;
  application_id: string;
  chat_id: string;
}
interface AccessRequest {
  id: string;
  code: string;
  target: Target;
  kind: string;
  person_id: string;
  display_name: string;
  expires_at: string;
}
interface Grant {
  target: Target;
  space_id: string;
  kind: string;
  enabled: boolean;
  whole_group: boolean;
  members: string[];
  revision: number;
  space_permission?: string;
  verified_people?: string[];
  people?: { id: string; mode: string }[];
  effective_permissions?: Record<string, string>;
}
const platforms: [string, string][] = [
  ["telegram", "Telegram"],
  ["lark", "飞书 / Lark"],
  ["qq", "QQ 官方机器人"],
  ["weixin", "微信 ClawBot"],
];
const origins: Record<string, string> = {
  telegram: "https://api.telegram.org",
  lark: "https://open.feishu.cn",
  qq: "https://api.sgroup.qq.com",
  weixin: "https://ilinkai.weixin.qq.com",
};
const larkRegions: [string, string][] = [
  [origins.lark, "飞书（国内版）"],
  ["https://open.larksuite.com", "Lark（国际版）"],
];
function LarkRegion({
  value,
  change,
}: {
  value: string;
  change: (value: string) => void;
}) {
  return (
    <Field label="应用站点">
      <Choice
        label="应用站点"
        options={larkRegions}
        value={value}
        onChange={change}
      />
    </Field>
  );
}
type CredentialList = { profiles: Credential[]; revision: number };
type ChannelFilter = "all" | "online" | "attention" | "pairing" | "disabled";

const channelFilterLabels: [ChannelFilter, string][] = [
  ["all", "全部"],
  ["online", "在线"],
  ["attention", "异常"],
  ["pairing", "待配对"],
  ["disabled", "已停用"],
];

const channelSortPriority: Record<ChannelStateKind, number> = {
  attention: 0,
  connecting: 1,
  online: 2,
  disabled: 3,
};

export default function ChannelSettings({
  onOpenChat,
}: {
  onOpenChat: (id: string) => void;
}) {
  const resource = useResource<Channels>("channels");
  const [busy, setBusy] = useState(false),
    [error, setError] = useState(""),
    [result, setResult] = useState("");
  const [form, change] = useFormDraft("channel-connection", {
    id: "telegram-main",
    source: "telegram",
    application_id: "",
    credential: "",
    enabled: true,
    listen: "",
  });
  const [keys, setKeys] = useState<Credential[]>([]);
  const [larkOrigin, setLarkOrigin] = useState(origins.lark);
  const [appSecret, setAppSecret] = useState("");
  const newLark = form.source === "lark" && !form.credential;
  const [prefill, setPrefill] = useState("");
  const [live, setLive] = useState<LiveChannels>();
  const [offline, setOffline] = useState(false);
  const [channelFilter, setChannelFilter] = useState<ChannelFilter>("all");
  const [channelQuery, setChannelQuery] = useState("");
  const [filterOpen, setFilterOpen] = useState(false);
  const [expandedChannel, setExpandedChannel] = useState("");
  const [panel, setPanel] = useState<"add" | "credentials" | null>();
  const seq = useRef(0);
  const refresh = useCallback(async () => {
    const no = ++seq.current;
    try {
      const next = await api<LiveChannels>("channels?status=1");
      if (seq.current === no) {
        setLive(next);
        setOffline(false);
      }
    } catch {
      if (seq.current === no) setOffline(true);
    }
  }, []);
  const hasChannels = !!resource.value?.config.connections?.length;
  useEffect(() => {
    if (!hasChannels) return;
    void refresh();
    const tick = () => {
      if (!document.hidden) void refresh();
    };
    const timer = setInterval(tick, 4000);
    document.addEventListener("visibilitychange", tick);
    return () => {
      seq.current++;
      clearInterval(timer);
      document.removeEventListener("visibilitychange", tick);
    };
  }, [hasChannels, refresh]);
  useEffect(() => {
    let active = true;
    void api<Credential[]>("channels/credentials")
      .then((v) => {
        if (active) setKeys(v);
      })
      .catch(() => {});
    return () => {
      active = false;
    };
  }, []);
  function suggest(source: string) {
    const used = new Set(resource.value?.config.connections?.map((c) => c.id));
    let id = source + "-main";
    for (let i = 2; used.has(id); i++) id = source + "-" + i;
    return id;
  }

  const bindingsReady = !!live && !offline;
  const channelRows = (resource.value?.config.connections || []).map((item) => {
    const status =
      live?.connections?.find((entry) => entry.id === item.id) ||
      resource.value?.connections?.find((entry) => entry.id === item.id);
    const bindings = live?.bindings?.[item.id] ?? [];
    const state = channelStateKind(item.enabled, status, offline);
    const pairing = bindingsReady && item.enabled && !bindings.length;
    return { item, status, bindings, state, pairing };
  });
  const normalizedQuery = channelQuery.trim().toLocaleLowerCase();
  const filteredChannels = new Set(
    channelRows.filter(({ item, bindings, state, pairing }) => {
      const matchesFilter =
        channelFilter === "all" ||
        (channelFilter === "online" && state === "online") ||
        (channelFilter === "attention" && state === "attention") ||
        (channelFilter === "disabled" && state === "disabled") ||
        (channelFilter === "pairing" && pairing);
      if (!matchesFilter) return false;
      if (!normalizedQuery) return true;
      const platform =
        platforms.find(([key]) => key === item.source)?.[1] || item.source;
      return [
        platform,
        item.source,
        item.id,
        item.application_id,
        ...bindings.map((b) => b.title),
      ]
        .join(" ")
        .toLocaleLowerCase()
        .includes(normalizedQuery);
    }),
  );
  channelRows.sort(
    (a, b) => channelSortPriority[a.state] - channelSortPriority[b.state],
  );
  const channelCounts = {
    all: channelRows.length,
    online: channelRows.filter((row) => row.state === "online").length,
    attention: channelRows.filter((row) => row.state === "attention").length,
    pairing: channelRows.filter((row) => row.pairing).length,
    disabled: channelRows.filter((row) => row.state === "disabled").length,
  } satisfies Record<ChannelFilter, number>;
  const addOpen = panel === "add" || (panel === undefined && !hasChannels);
  function showPanel(next: "add" | "credentials" | null) {
    if (next !== "add") setAppSecret("");
    if (next !== "credentials") setPrefill("");
    setPanel(next);
  }
  const management = (
    <div className="channel-actions">
      <RoomAssistants />
      {hasChannels && (channelRows.length > 4 || filterOpen) && (
        <Button
          type="button"
          variant="ghost"
          aria-expanded={filterOpen}
          aria-label="搜索和筛选渠道"
          title="搜索和筛选渠道"
          onClick={() => {
            if (filterOpen) {
              setChannelQuery("");
              setChannelFilter("all");
            }
            setFilterOpen(!filterOpen);
          }}
        >
          <ListFilter />
        </Button>
      )}
      <Button
        type="button"
        variant="ghost"
        className="channel-key-button"
        title="渠道凭据"
        aria-label="渠道凭据"
        aria-expanded={panel === "credentials"}
        aria-controls="credential-editor"
        onClick={() =>
          showPanel(panel === "credentials" ? null : "credentials")
        }
      >
        <KeyRound />
        <span>渠道凭据</span>
      </Button>
      <Button
        type="button"
        variant="outline"
        aria-expanded={addOpen}
        aria-controls="channel-add"
        disabled={!resource.value}
        onClick={() => showPanel(addOpen ? null : "add")}
      >
        <Plus />
        添加渠道
      </Button>
    </div>
  );

  async function perform(action: () => Promise<void>) {
    setBusy(true);
    setError("");
    setResult("");
    try {
      await action();
      await resource.reload();
    } catch (error) {
      setError((error as Error).message);
      await resource.reload().catch(() => {});
    } finally {
      setBusy(false);
    }
  }
  async function save(connection: Connection, remove = false) {
    if (!resource.value) return;
    const connections = (resource.value.config.connections || []).filter(
      (item) => item.id !== connection.id,
    );
    if (!remove) connections.push(connection);
    await api(
      "channels",
      { connections, expected_revisions: resource.value.expected_revisions },
      "PATCH",
    );
    await refresh();
    setResult(
      remove
        ? "连接已删除。"
        : connection.enabled
          ? "已保存。正在连接平台。"
          : "连接已保存，当前已停用。",
    );
  }
  const connectionID = (
    <Field label="连接 ID">
      <input
        value={form.id}
        onChange={(event) => change({ ...form, id: event.target.value })}
        placeholder={suggest(form.source)}
      />
    </Field>
  );
  async function createLarkKey(app: string) {
    const before = await api<CredentialList>("channels/credentials?revision=1");
    if (
      before.profiles.some((c) => c.name.toLowerCase() === app.toLowerCase())
    ) {
      setKeys(before.profiles);
      throw new Error(
        "已存在同名凭据，请选用已保存的应用，或在渠道凭据中替换密钥。",
      );
    }
    await api("channels/credentials", {
      name: app,
      protocol: "lark",
      base_url: larkOrigin,
      source: "saved",
      secret: appSecret,
      expected_revision: before.revision,
    });
    const list = await api<Credential[]>("channels/credentials");
    setKeys(list);
    const created = list.find(
      (k) =>
        k.protocol === "lark" && k.name === app && k.base_url === larkOrigin,
    );
    if (!created) throw new Error("飞书凭据已保存，请刷新凭据列表后重试。");
    change({ ...form, application_id: app, credential: created.id });
    return created.id;
  }
  return (
    <>
      {resource.value ? (
        <>
          {management}
          {panel === "credentials" && (
            <ChannelCredentials
              close={() => showPanel(prefill ? "add" : null)}
              prefill={prefill}
              onChanged={async () => {
                const next = await api<Credential[]>("channels/credentials");
                setKeys(next);
                await refresh();
                const created = next.find(
                  (k) => !keys.some((old) => old.id === k.id),
                );
                if (
                  created &&
                  !form.credential &&
                  (form.source === created.protocol || !form.application_id)
                ) {
                  change({
                    ...form,
                    id:
                      form.source === created.protocol && form.id
                        ? form.id
                        : suggest(created.protocol),
                    source: created.protocol,
                    application_id:
                      created.protocol === "lark"
                        ? created.name
                        : form.application_id,
                    credential: created.id,
                    enabled: true,
                  });
                  if (prefill === created.protocol) showPanel("add");
                }
              }}
            />
          )}
          {addOpen && (
            <form
              className="channel-management-body"
              id="channel-add"
              onSubmit={(event) => {
                event.preventDefault();
                void perform(async () => {
                  const app = form.application_id.trim();
                  const existing = resource.value?.config.connections?.find(
                    (c) => c.id === form.id,
                  );
                  if (
                    existing &&
                    (existing.source !== form.source ||
                      existing.application_id !== app)
                  )
                    throw new Error("连接 ID 已被其他账号使用。请更换 ID。");
                  const credential = newLark
                    ? await createLarkKey(app).finally(() => setAppSecret(""))
                    : form.credential;
                  const id = form.id || suggest(form.source);
                  await save({
                    ...existing,
                    ...form,
                    application_id: app,
                    credential,
                    id,
                  });
                  showPanel(null);
                  setChannelFilter("all");
                  setChannelQuery("");
                  setExpandedChannel(id);
                  change({
                    ...form,
                    id: "",
                    listen: "",
                    application_id: "",
                    credential: "",
                    enabled: true,
                  });
                  clearFormDraft("channel-connection");
                });
              }}
            >
              <div className="section-title">
                <h2>添加渠道账号</h2>
                <Button
                  type="button"
                  variant="ghost"
                  aria-label="关闭添加渠道"
                  onClick={() => showPanel(null)}
                >
                  <X />
                </Button>
              </div>
              <fieldset disabled={busy}>
                <div className="form-grid">
                  <Field label="平台">
                    <Choice
                      label="渠道平台"
                      value={form.source}
                      options={platforms}
                      onChange={(source) => {
                        setAppSecret("");
                        setLarkOrigin(origins.lark);
                        change({
                          ...form,
                          source,
                          id: suggest(source),
                          application_id: "",
                          credential:
                            source === "lark"
                              ? ""
                              : keys.find((k) => k.protocol === source)?.id ||
                                "",
                          listen: "",
                          enabled: true,
                        });
                      }}
                    />
                  </Field>
                  {form.source !== "lark" && connectionID}
                  {newLark && (
                    <LarkRegion
                      value={larkOrigin}
                      change={(v) => {
                        setAppSecret("");
                        setLarkOrigin(v);
                      }}
                    />
                  )}
                  {form.source === "weixin" && (
                    <WeixinLogin
                      connected={(application_id, credential, name) => {
                        setKeys((prev) => [
                          ...prev.filter((v) => v.id !== credential),
                          { id: credential, name, protocol: "weixin" },
                        ]);
                        const existing =
                          resource.value?.config.connections?.find(
                            (c) =>
                              c.source === "weixin" &&
                              c.application_id === application_id,
                          );
                        change({
                          ...form,
                          id: existing?.id || form.id || suggest("weixin"),
                          application_id,
                          credential,
                          enabled: existing?.enabled ?? true,
                        });
                        setResult("微信已确认，凭据已保存。");
                      }}
                    />
                  )}
                  {form.source === "lark" &&
                    keys.some((k) => k.protocol === "lark") && (
                      <Field label="渠道凭据">
                        <Choice
                          label="飞书凭据"
                          value={form.credential || "__new"}
                          options={[
                            ["__new", "新建凭据"],
                            ...keys
                              .filter((k) => k.protocol === "lark")
                              .map((k) => [k.id, k.name] as [string, string]),
                          ]}
                          onChange={(id) => {
                            setAppSecret("");
                            const found = keys.find((k) => k.id === id);
                            const saved =
                              resource.value?.config.connections?.find(
                                (c) =>
                                  c.credential === id && c.source === "lark",
                              );
                            change({
                              ...form,
                              credential: found?.id || "",
                              application_id:
                                saved?.application_id ||
                                (found?.name.startsWith("cli_")
                                  ? found.name
                                  : ""),
                              id: saved?.id || suggest("lark"),
                            });
                          }}
                        />
                      </Field>
                    )}
                  {form.source === "lark" &&
                    keys.some((k) => k.protocol === "lark") &&
                    connectionID}
                  <Field
                    label={
                      form.source === "lark"
                        ? "App ID"
                        : form.source === "qq"
                          ? "AppID"
                          : form.source === "weixin"
                            ? "微信 Bot ID"
                            : "Bot 数字 ID / 应用 ID"
                    }
                  >
                    <input
                      required
                      maxLength={newLark ? 64 : undefined}
                      pattern={newLark ? "[a-zA-Z0-9_\\-]+" : undefined}
                      placeholder={form.source === "lark" ? "cli_…" : undefined}
                      value={form.application_id}
                      onChange={(event) =>
                        change({ ...form, application_id: event.target.value })
                      }
                    />
                  </Field>
                  {newLark && (
                    <Field label="App Secret">
                      <input
                        type="password"
                        autoComplete="new-password"
                        required
                        value={appSecret}
                        onChange={(event) => setAppSecret(event.target.value)}
                      />
                    </Field>
                  )}
                  {form.source !== "lark" && (
                    <Field label="渠道凭据">
                      <Choice
                        label="渠道凭据"
                        value={form.credential || "__none"}
                        options={[
                          ["__none", "选择已保存的渠道凭据"],
                          ...keys
                            .filter((item) => item.protocol === form.source)
                            .map(
                              (item) =>
                                [item.id, item.name] as [string, string],
                            ),
                        ]}
                        onChange={(credential) =>
                          change({
                            ...form,
                            credential:
                              credential === "__none" ? "" : credential,
                          })
                        }
                      />
                    </Field>
                  )}
                </div>
                {newLark && !keys.some((k) => k.protocol === "lark") && (
                  <details>
                    <summary>连接 ID · {form.id || suggest("lark")}</summary>
                    {connectionID}
                  </details>
                )}
                {form.source !== "lark" && (
                  <Button
                    variant="ghost"
                    type="button"
                    onClick={() =>
                      void perform(async () =>
                        setKeys(
                          await api<Credential[]>("channels/credentials"),
                        ),
                      )
                    }
                  >
                    刷新凭据列表
                  </Button>
                )}
                {!form.credential &&
                  form.source !== "weixin" &&
                  form.source !== "lark" && (
                    <Button
                      type="button"
                      variant="outline"
                      onClick={() => {
                        setPrefill(form.source);
                        showPanel("credentials");
                      }}
                    >
                      添加渠道凭据
                    </Button>
                  )}
                {form.source === "qq" && (
                  <Field label="QQ 回调地址（留空使用长连接）">
                    <input
                      value={form.listen}
                      onChange={(event) =>
                        change({ ...form, listen: event.target.value })
                      }
                      placeholder="127.0.0.1:8098"
                    />
                  </Field>
                )}
                <label className="check-line">
                  <input
                    type="checkbox"
                    checked={form.enabled}
                    onChange={(event) =>
                      change({ ...form, enabled: event.target.checked })
                    }
                  />
                  保存后启用并连接平台
                </label>
                <Button
                  type="submit"
                  disabled={
                    newLark
                      ? !appSecret || !form.application_id.trim()
                      : !form.credential
                  }
                >
                  保存连接
                </Button>
              </fieldset>
            </form>
          )}
          <Result error={error} text={result} />
          {error && (
            <p className="form-hint">
              当前连接列表已重新读取；新增连接草稿保留。请核对后重新操作。
            </p>
          )}

          {hasChannels && (
            <section className="channel-overview" aria-label="渠道账号">
              {filterOpen && (
                <div className="channel-overview-tools">
                  <div
                    className="channel-filters"
                    role="group"
                    aria-label="渠道状态筛选"
                  >
                    {channelFilterLabels.map(([value, label]) => (
                      <button
                        key={value}
                        type="button"
                        aria-pressed={channelFilter === value}
                        onClick={() => setChannelFilter(value)}
                      >
                        {label}
                        <span>{channelCounts[value]}</span>
                      </button>
                    ))}
                  </div>
                  <label className="channel-search">
                    <Search size={15} aria-hidden="true" />
                    <input
                      value={channelQuery}
                      onChange={(event) => setChannelQuery(event.target.value)}
                      placeholder="搜索渠道、账号或连接 ID"
                      aria-label="搜索渠道、账号或连接 ID"
                    />
                  </label>
                </div>
              )}
              {offline && (
                <p role="status" className="inline-warning">
                  暂时无法读取渠道状态，正在重试。
                </p>
              )}
              <div className="channel-account-list">
                {channelRows.map((row) => {
                  const { item, status, bindings } = row;
                  const expanded = expandedChannel === item.id;
                  return (
                    <article
                      hidden={!filteredChannels.has(row)}
                      className={`settings-section ch-account ${expanded ? "is-expanded" : "is-collapsed"}`}
                      key={item.id}
                    >
                      <ChannelLive
                        key={item.source + ":" + item.application_id}
                        id={item.id}
                        platform={
                          platforms.find(([k]) => k === item.source)?.[1] ||
                          item.source
                        }
                        enabled={item.enabled}
                        source={item.source}
                        bindings={bindings}
                        offline={offline}
                        refresh={refresh}
                        openChat={onOpenChat}
                        status={status}
                        bindingsReady={bindingsReady}
                        expanded={expanded}
                        onToggle={() =>
                          setExpandedChannel(expanded ? "" : item.id)
                        }
                      />
                      {expanded && (
                        <div className="ch-account-details">
                          <p className="form-hint channel-identity-line">
                            连接 ID <code>{item.id}</code> · 应用 ID{" "}
                            <code>{item.application_id}</code>
                          </p>
                          <ReceptionDiagnostic
                            telegram={item.source === "telegram"}
                            value={status?.diagnostic as Diagnostic | undefined}
                            reload={() => void refresh()}
                          />
                          {item.enabled && (
                            <ChatAdminBinding key={item.source + ":" + item.application_id} connection={item.id} />
                          )}
                          {item.source === "telegram" && (
                            <fieldset
                              className="channel-options"
                              disabled={busy}
                            >
                              <legend>消息与互动</legend>
                              <p className="form-hint">即时保存</p>
                              <div className="channel-options-grid">
                                <label className="check-line">
                                  <input
                                    type="checkbox"
                                    checked={!item.plain_text}
                                    onChange={(event) =>
                                      void perform(() =>
                                        save({
                                          ...item,
                                          plain_text: !event.target.checked,
                                        }),
                                      )
                                    }
                                  />
                                  使用 Telegram 富文本
                                </label>
                                <label className="check-line">
                                  <input
                                    type="checkbox"
                                    checked={!item.disable_typing}
                                    onChange={(event) =>
                                      void perform(() =>
                                        save({
                                          ...item,
                                          disable_typing: !event.target.checked,
                                        }),
                                      )
                                    }
                                  />
                                  私聊处理中显示“正在输入”
                                </label>
                                <label className="check-line">
                                  <input
                                    type="checkbox"
                                    checked={Boolean(item.reply_stickers)}
                                    onChange={(event) =>
                                      void perform(() =>
                                        save({
                                          ...item,
                                          reply_stickers: event.target.checked,
                                        }),
                                      )
                                    }
                                  />
                                  允许本轮模型从已知贴纸中选择回复（每轮最多 1
                                  张）
                                </label>
                                <label className="check-line">
                                  <input
                                    type="checkbox"
                                    checked={Boolean(item.autonomous_reactions)}
                                    onChange={(event) =>
                                      void perform(() =>
                                        save({
                                          ...item,
                                          autonomous_reactions:
                                            event.target.checked,
                                        }),
                                      )
                                    }
                                  />
                                  允许模型自主回应当前消息表情
                                </label>
                              </div>
                            </fieldset>
                          )}
                          <div className="provider-actions">
                            <Button
                              variant="outline"
                              disabled={busy}
                              onClick={() =>
                                void perform(() =>
                                  save({ ...item, enabled: !item.enabled }),
                                )
                              }
                            >
                              {item.enabled ? "停用连接" : "启用连接"}
                            </Button>
                            <Button
                              variant="ghost"
                              disabled={busy}
                              onClick={() => {
                                if (
                                  window.confirm(
                                    "删除此连接？空间和已有对话保留。",
                                  )
                                )
                                  void perform(() => save(item, true));
                              }}
                            >
                              删除连接
                            </Button>
                          </div>
                        </div>
                      )}
                    </article>
                  );
                })}
              </div>
              {!filteredChannels.size && (
                <p className="channel-empty">没有符合当前筛选条件的渠道。</p>
              )}
            </section>
          )}
          {(resource.value.config.connections || []).some(
            (item) => item.source === "telegram" && item.enabled,
          ) && <TelegramManagement />}
        </>
      ) : (
        <Loading error={resource.error} />
      )}
    </>
  );
}
function ChannelCredentials({
  close,
  onChanged,
  prefill,
}: {
  close: () => void;
  onChanged: () => Promise<void>;
  prefill: string;
}) {
  const resource = useResource<CredentialList>(
    "channels/credentials?revision=1",
  );
  const [form, change, dirty] = useFormDraft("channel-credential", {
    id: "",
    name: "",
    protocol: "telegram",
    base_url: origins.telegram,
    revision: undefined as number | undefined,
  });
  const [secret, setSecret] = useState("");
  useEffect(() => {
    if (!prefill) return;
    if (!form.id && !secret && !dirty)
      change({ ...form, protocol: prefill, base_url: origins[prefill] });
  }, [prefill]);
  const [tested, setTested] = useState("");
  const [saved, setSaved] = useState("");
  const baseRevision = form.revision ?? (dirty && form.id ? 0 : undefined);
  const stale =
    baseRevision !== undefined && baseRevision !== resource.value?.revision;
  function edit(next: Partial<typeof form>) {
    change({
      ...form,
      revision: baseRevision ?? resource.value?.revision,
      ...next,
    });
  }
  const [busy, setBusy] = useState(false),
    [error, setError] = useState("");
  async function perform(action: () => Promise<void>) {
    setBusy(true);
    setError("");
    try {
      await action();
      await resource.reload();
      await onChanged();
    } catch (error) {
      if (
        error instanceof APIError &&
        ["reauthentication_required", "control_stale"].includes(error.code)
      )
        setSecret("");
      if (error instanceof APIError && error.code === "control_stale")
        await resource.reload().catch(() => {});
      setError((error as Error).message);
    } finally {
      setBusy(false);
    }
  }
  return (
    <section className="settings-section" id="credential-editor">
      <div className="section-title">
        <h2>渠道凭据</h2>
        <Button variant="ghost" aria-label="关闭渠道凭据" onClick={close}>
          <X />
        </Button>
      </div>
      <p className="form-hint">
        独立于模型 Provider，Bot Token 不进入模型上下文。
      </p>
      {resource.value?.profiles.map((item) => (
        <div className="setting-line" key={item.id}>
          <span>
            {item.name} · {item.protocol}
          </span>
          {(item.protocol === "telegram" ||
            item.protocol === "qq" ||
            (item.protocol === "lark" && !!item.base_url)) && (
            <Button
              variant="outline"
              disabled={busy}
              onClick={() => {
                setSecret("");
                setTested("");
                setSaved("");
                change({
                  id: item.id,
                  name: item.name,
                  protocol: item.protocol,
                  base_url:
                    item.protocol === "lark"
                      ? item.base_url!
                      : origins[item.protocol],
                  revision: resource.value?.revision,
                });
              }}
            >
              {item.protocol === "lark"
                ? "替换 App Secret"
                : item.protocol === "qq"
                  ? "替换 AppSecret"
                  : "替换 Token"}
            </Button>
          )}
          {(!remote ||
            ["telegram", "qq", "weixin"].includes(item.protocol) ||
            (item.protocol === "lark" && item.base_url)) && (
            <Button
              variant="ghost"
              disabled={busy}
              onClick={() => {
                if (window.confirm("删除此渠道凭据？被连接引用时会拒绝。"))
                  void perform(async () => {
                    await api("channels/credentials", {
                      id: item.id,
                      remove: true,
                      expected_revision: resource.value?.revision,
                    });
                  });
              }}
            >
              删除
            </Button>
          )}
        </div>
      ))}
      <form
        onSubmit={(event) => {
          event.preventDefault();
          void perform(async () => {
            setSaved("");
            await api("channels/credentials", {
              id: form.id,
              name: form.name,
              protocol: form.protocol,
              base_url: form.base_url,
              secret,
              source: "saved",
              expected_revision: baseRevision ?? resource.value?.revision,
            });
            setSecret("");
            setTested("");
            setSaved(form.id ? "凭据已替换。" : "凭据已保存。");
            change({
              id: "",
              name: "",
              protocol: form.protocol,
              base_url: form.base_url,
              revision: undefined,
            });
            clearFormDraft("channel-credential");
          });
        }}
      >
        <fieldset disabled={busy}>
          {!form.id && (
            <Field label="凭据平台">
              <Choice
                label="凭据平台"
                value={form.protocol}
                options={
                  remote
                    ? platforms.filter(
                        ([key]) =>
                          key === "telegram" || key === "qq" || key === "lark",
                      )
                    : platforms
                }
                onChange={(protocol) => {
                  setSecret("");
                  setTested("");
                  setSaved("");
                  edit({
                    protocol,
                    base_url: origins[protocol],
                    name:
                      protocol === "lark" || form.protocol === "lark"
                        ? ""
                        : form.name,
                  });
                }}
              />
            </Field>
          )}
          {form.protocol === "lark" && !form.id && (
            <LarkRegion
              value={form.base_url}
              change={(v) => {
                setSecret("");
                edit({ base_url: v });
              }}
            />
          )}
          <Field
            label={form.protocol === "lark" && !form.id ? "App ID" : "凭据名称"}
          >
            <input
              required
              maxLength={64}
              readOnly={!!form.id && form.protocol === "lark"}
              pattern={
                !form.id && form.protocol === "lark"
                  ? "[a-zA-Z0-9_\\-]+"
                  : undefined
              }
              value={form.name}
              onChange={(event) => edit({ name: event.target.value })}
            />
          </Field>
          {(form.protocol !== "lark" || form.id) && (
            <Field label="平台 API 地址">
              <input
                required
                type="url"
                value={form.base_url}
                readOnly={remote || Boolean(form.id)}
                onChange={(event) => edit({ base_url: event.target.value })}
              />
            </Field>
          )}
          <Field
            label={
              form.protocol === "lark"
                ? "App Secret"
                : "Bot Token / 应用 Secret"
            }
          >
            <input
              required
              type="password"
              autoComplete="new-password"
              value={secret}
              onChange={(event) => {
                if (baseRevision === undefined) edit({});
                setTested("");
                setSaved("");
                setSecret(event.target.value);
              }}
            />
          </Field>
          <div className="provider-actions">
            {form.protocol === "telegram" && (
              <Button
                variant="outline"
                type="button"
                disabled={!secret}
                onClick={() =>
                  void perform(async () => {
                    const bot = await api<{
                      application_id: string;
                      username: string;
                    }>("channels/credentials/test", { token: secret });
                    setTested(
                      (bot.username ? "@" + bot.username + " · " : "") +
                        "Bot ID " +
                        bot.application_id +
                        " · 未保存",
                    );
                  })
                }
              >
                核对 Bot
              </Button>
            )}
            <Button type="submit" disabled={!resource.value || stale}>
              {form.id
                ? form.protocol === "lark"
                  ? "保存新 App Secret"
                  : "保存新 Token"
                : "保存渠道凭据"}
            </Button>
            {form.id && (
              <Button
                type="button"
                variant="ghost"
                onClick={() => {
                  setSecret("");
                  setTested("");
                  change({
                    id: "",
                    name: "",
                    protocol: "telegram",
                    base_url: origins.telegram,
                    revision: undefined,
                  });
                  clearFormDraft("channel-credential");
                }}
              >
                取消替换
              </Button>
            )}
          </div>
        </fieldset>
      </form>
      <Result error={error || resource.error} text={saved || tested} />
      {stale && resource.value && (
        <Button
          type="button"
          variant="outline"
          disabled={busy}
          onClick={() => {
            edit({ revision: resource.value?.revision });
            setSecret("");
          }}
        >
          使用最新版本重新编辑
        </Button>
      )}
    </section>
  );
}

interface ConfirmersState {
  revision: number;
  members: string[];
}
function confirmerLines(state: ConfirmersState) {
  return state.members
    .map((id) => id.replace(/^telegram:user:/, ""))
    .join("\n");
}
interface ConfirmersPage {
  bots: { application_id: string; name: string; state: ConfirmersState }[];
}

function TelegramConfirmers() {
  const resource = useResource<ConfirmersPage>("channels/telegram/confirmers");
  return (
    <section className="settings-section">
      <h2>设置确认人员</h2>
      <p className="form-hint">
        每个 Bot
        一份名单，默认空。仅允许确认支持的会话设置，不改变聊天准入和工具权限，不能替别人审批命令。群内只支持当前会话已选扩展的一个已有选项，确认人与发起人可不同。
      </p>
      {resource.value ? (
        resource.value.bots.map((bot) => (
          <ConfirmersForm
            key={bot.application_id}
            bot={bot}
            reload={resource.reload}
          />
        ))
      ) : (
        <Loading error={resource.error} />
      )}
    </section>
  );
}

function ConfirmersForm({
  bot,
  reload,
}: {
  bot: ConfirmersPage["bots"][number];
  reload: () => Promise<unknown>;
}) {
  const draftID = "telegram-confirmers:" + bot.application_id;
  const [form, change] = useFormDraft(draftID, {
    members: confirmerLines(bot.state),
    revision: bot.state.revision,
  });
  const [busy, setBusy] = useState(false),
    [error, setError] = useState(""),
    [result, setResult] = useState("");
  function accept(state: ConfirmersState) {
    change({ members: confirmerLines(state), revision: state.revision });
    clearFormDraft(draftID);
  }
  async function save() {
    setBusy(true);
    setError("");
    setResult("");
    try {
      const members = lines(form.members);
      const bytes = await crypto.subtle.digest(
        "SHA-256",
        new TextEncoder().encode(
          JSON.stringify([bot.application_id, form.revision, members]),
        ),
      );
      const operation_id = Array.from(new Uint8Array(bytes), (n) =>
        n.toString(16).padStart(2, "0"),
      ).join("");
      const saved = await api<{ state: ConfirmersState }>(
        "channels/telegram/confirmers",
        {
          bot: bot.application_id,
          members,
          expected_revision: form.revision,
          operation_id,
        },
      );
      accept(saved.state);
      await reload();
      setResult("确认名单已保存；聊天准入、工具权限及其他 Bot 保持原值。");
    } catch (e) {
      setError((e as Error).message);
      await reload().catch(() => {});
    } finally {
      setBusy(false);
    }
  }
  async function readSaved() {
    setBusy(true);
    setError("");
    try {
      const page = await api<ConfirmersPage>("channels/telegram/confirmers");
      const latest = page.bots.find(
        (item) => item.application_id === bot.application_id,
      );
      if (latest) accept(latest.state);
      await reload();
      setResult("已读取保存的名单。");
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }
  return (
    <form
      className="settings-section"
      onSubmit={(e) => {
        e.preventDefault();
        void save();
      }}
    >
      <h3>{bot.name}</h3>
      <p className="form-hint">
        Bot {bot.application_id} · 名单修订 {form.revision}
        。移除人员后，旧确认卡不会因重新加入而恢复。
      </p>
      <Field label="设置确认人员（每行一个 TG 数字用户 ID）">
        <textarea
          value={form.members}
          rows={4}
          onChange={(e) => change({ ...form, members: e.target.value })}
          spellCheck={false}
        />
      </Field>
      <div className="provider-actions">
        <Button type="submit" disabled={busy}>
          保存确认名单
        </Button>
        <Button
          type="button"
          variant="outline"
          disabled={busy}
          onClick={() => void readSaved()}
        >
          放弃草稿并读取当前名单
        </Button>
      </div>
      <Result error={error} text={result} />
    </form>
  );
}

function TelegramManagement() {
  const resource = useResource<{ requests: AccessRequest[]; access: Grant[] }>(
    "channels/telegram/access",
  );
  const [busy, setBusy] = useState(false),
    [error, setError] = useState(""),
    [result, setResult] = useState("");
  async function update(change: Record<string, unknown>) {
    setBusy(true);
    setError("");
    setResult("");
    try {
      await api("channels/telegram/access", change);
      await resource.reload();
      await loadNavigation();
      setResult("准入设置已保存，工具权限独立控制。");
    } catch (error) {
      setError((error as Error).message);
    } finally {
      setBusy(false);
    }
  }
  return (
    <details className="channel-management">
      <summary>
        <ChevronRight size={16} />
        <span>Telegram 管理</span>
        {!!resource.value?.requests.length && (
          <span className="ch-summary-warning">
            {resource.value.requests.length} 项待批准
          </span>
        )}
      </summary>
      <section className="settings-section">
        <h2>Telegram 接入管理</h2>
        <p className="form-hint">
          用户发送 /start 后核对申请码和数字身份。允许聊天不会自动授予工具权限。
        </p>
        <Button
          variant="outline"
          disabled={busy}
          onClick={() =>
            resource.reload().catch((error) => setError(error.message))
          }
        >
          刷新申请
        </Button>
        {resource.value ? (
          <>
            {resource.value.requests.map((request) => (
              <AccessApplication
                key={request.id}
                request={request}
                busy={busy}
                onApprove={update}
              />
            ))}
            {!resource.value.requests.length && (
              <p className="form-hint">暂无有效申请。</p>
            )}
            <h3>接入名单</h3>
            {resource.value.access.map((grant) => (
              <AccessGrant
                key={grant.space_id}
                grant={grant}
                busy={busy}
                onChange={update}
              />
            ))}
          </>
        ) : (
          <Loading error={resource.error} />
        )}
        <Result error={error} text={result} />
      </section>
      <TelegramConfirmers />
      <TelegramAdminBinding />
    </details>
  );
}
function AccessApplication({
  request,
  busy,
  onApprove,
}: {
  request: AccessRequest;
  busy: boolean;
  onApprove: (value: Record<string, unknown>) => Promise<void>;
}) {
  const [whole, setWhole] = useState(false);
  return (
    <article className="settings-section">
      <h3>
        {request.code} · {request.display_name}
      </h3>
      <p className="form-hint">
        Bot {request.target.application_id} · {request.kind}{" "}
        {request.target.chat_id} · {request.person_id}
      </p>
      <p className="form-hint">
        到期 {new Date(request.expires_at).toLocaleString()}
      </p>
      {request.kind === "group" && (
        <label className="check-line">
          <input
            type="checkbox"
            checked={whole}
            onChange={(event) => setWhole(event.target.checked)}
          />
          允许群内所有成员聊天（会消耗实例模型额度）
        </label>
      )}
      <Button
        disabled={busy}
        onClick={() => {
          if (
            window.confirm(
              `允许 ${request.display_name}（${request.person_id}）通过 Bot ${request.target.application_id} 聊天？${whole ? "本次允许全群聊天。" : "仅批准此身份。"}`,
            )
          )
            void onApprove({
              request_id: request.id,
              target: request.target,
              kind: request.kind,
              enabled: true,
              whole_group: whole,
              members: [request.person_id],
            });
        }}
      >
        批准此身份聊天
      </Button>
    </article>
  );
}
function AccessGrant({
  grant,
  busy,
  onChange,
}: {
  grant: Grant;
  busy: boolean;
  onChange: (value: Record<string, unknown>) => Promise<void>;
}) {
  const [form, change] = useFormDraft("telegram:" + grant.space_id, {
    members: (grant.members?.length
      ? grant.members
      : grant.verified_people || []
    ).join("\n"),
    whole_group: grant.whole_group,
  });
  const [mode, setMode] = useState(grant.space_permission || "none"),
    [person, setPerson] = useState(""),
    [personMode, setPersonMode] = useState("none"),
    [error, setError] = useState("");
  return (
    <article className="settings-section">
      <h3>
        {grant.kind} {grant.target.chat_id} ·{" "}
        {grant.enabled ? "已允许" : "已停用"}
      </h3>
      <p className="form-hint">空间权限：{grant.space_permission || "none"}</p>
      {grant.kind === "group" && <TelegramGroupPolicy target={grant.target} />}
      <Field label="允许的人员 ID（每行 telegram:user:数字）">
        <textarea
          rows={3}
          value={form.members}
          onChange={(event) => change({ ...form, members: event.target.value })}
        />
      </Field>
      {grant.kind === "group" && (
        <label className="check-line">
          <input
            type="checkbox"
            checked={form.whole_group}
            onChange={(event) =>
              change({ ...form, whole_group: event.target.checked })
            }
          />
          全群可聊天（不授予工具）
        </label>
      )}
      <div className="provider-actions">
        <Button
          variant="outline"
          disabled={busy}
          onClick={() => {
            if (window.confirm("按下方名单允许聊天？工具权限不变。"))
              void onChange({
                target: grant.target,
                kind: grant.kind,
                enabled: true,
                whole_group: form.whole_group,
                members: lines(form.members),
              });
          }}
        >
          允许 / 保存名单
        </Button>
        <Button
          variant="ghost"
          disabled={busy || !grant.enabled}
          onClick={() => {
            if (window.confirm("停用这个聊天的接入？空间和历史保留。"))
              void onChange({
                target: grant.target,
                kind: grant.kind,
                enabled: false,
                whole_group: form.whole_group,
                members: lines(form.members),
              });
          }}
        >
          停用访问
        </Button>
      </div>
      <details>
        <summary>空间与人员工具权限</summary>
        <Field label="该空间权限">
          <Choice
            label="该空间权限"
            value={mode}
            options={[
              ["inherit", "继承 Core"],
              ["none", "仅聊天"],
              ["ask", "修改前确认"],
              ["workspace", "工作区可写"],
              ["full", "完全访问"],
            ]}
            onChange={setMode}
          />
        </Field>
        <Button
          variant="outline"
          onClick={async () => {
            if (
              !window.confirm(
                mode === "inherit"
                  ? "此 Telegram 空间将跟随 Core 上限变化，包括完全访问。人员权限仍单独生效。确认继承？"
                  : `设置此 Telegram 空间权限为 ${mode}？`,
              )
            )
              return;
            try {
              await api("spaces", {
                kind: "space.set_permission",
                arguments: { space_id: grant.space_id, mode },
                confirmed: true,
              });
              await loadNavigation();
            } catch (error) {
              setError((error as Error).message);
            }
          }}
        >
          保存空间权限
        </Button>
        <Field label="人员 ID">
          <input
            value={person}
            onChange={(event) => setPerson(event.target.value)}
            placeholder="telegram:user:123456"
          />
        </Field>
        <Field label="人员全局权限">
          <Choice
            label="人员全局权限"
            value={personMode}
            options={[
              ["none", "仅聊天"],
              ["ask", "每次询问"],
              ["workspace", "工作区"],
              ["full", "Full access"],
            ]}
            onChange={setPersonMode}
          />
        </Field>
        <Button
          variant="outline"
          disabled={!person.trim()}
          onClick={async () => {
            if (
              !window.confirm(
                `修改 ${person} 的全局权限为 ${personMode}？会影响其在其他空间的能力，空间上限仍生效。`,
              )
            )
              return;
            try {
              await api("spaces", {
                kind: "person.set_permission",
                arguments: { person_id: person, mode: personMode },
                confirmed: true,
              });
            } catch (error) {
              setError((error as Error).message);
            }
          }}
        >
          保存人员权限
        </Button>
        <Result error={error} />
      </details>
    </article>
  );
}
