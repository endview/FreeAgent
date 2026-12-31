import { useState } from "react";
import { ClipboardList } from "lucide-react";
import { api, remote, setCSRF } from "@/lib/api/client";
import { clearDrafts, clearFormDraft } from "@/lib/drafts";
import { loadEnvironment, report, resetRuntime } from "@/lib/store/runtime";
import { Button } from "@/components/ui/button";
import { Choice } from "@/components/Choice";
import {
  Field,
  DraftStatus,
  SettingsFold,
  Loading,
  Result,
  lines,
  useFormDraft,
  useResource,
} from "./shared";

interface Security {
  failure_lock: boolean;
  failure_limit: number;
  failure_window_minutes: number;
  lock_minutes: number;
  auto_blacklist: boolean;
  blacklist_after_locks: number;
  blacklist_minutes: number;
  global_guard: boolean;
  global_failure_limit: number;
  global_window_minutes: number;
  global_lock_minutes: number;
  allowlist_enabled: boolean;
  allowlist: string[] | null;
  denylist_enabled: boolean;
  denylist: string[] | null;
  cookie_check: boolean;
  session_binding: boolean;
}
interface Config extends Record<string, unknown> {
  enabled: boolean;
  origin: string;
  socket: string;
  socket_group: string;
  max_permission: string;
  max_sessions: number;
  idle_minutes: number;
  absolute_hours: number;
  security: Security;
}
interface PublicInfo {
  entrance: "local_password" | "network" | "owner";
  local_limit: string;
  local_origin: string;
  expected_revisions: Record<string, number>;
  config: Config;
  credential_ready: boolean;
  listener_active: boolean;
  restart_required: boolean;
}
const switches = [
  ["failure_lock", "多次密码错误后临时锁定"],
  ["auto_blacklist", "多次锁定后自动加入黑名单"],
  ["global_guard", "全局失败保护"],
  ["cookie_check", "登录 Cookie 回传检测"],
  ["session_binding", "会话绑定来源与浏览器"],
] as const;
const numbers = [
  ["failure_limit", "失败次数", 1, 50],
  ["failure_window_minutes", "失败计数窗口（分钟）", 1, 1440],
  ["lock_minutes", "临时锁定分钟", 1, 10080],
  ["blacklist_after_locks", "累计锁定次数", 1, 100],
  ["blacklist_minutes", "自动黑名单分钟", 1, 43200],
  ["global_failure_limit", "全局失败次数", 1, 10000],
  ["global_window_minutes", "全局窗口分钟", 1, 1440],
  ["global_lock_minutes", "全局锁定分钟", 1, 1440],
] as const;
export default function PublicSettings({
  onCoreRequests,
}: {
  onCoreRequests: () => void;
}) {
  const resource = useResource<PublicInfo>("public-settings");
  return resource.value ? (
    <Editor initial={resource.value} onCoreRequests={onCoreRequests} />
  ) : (
    <Loading error={resource.error} />
  );
}
function Editor({
  initial,
  onCoreRequests,
}: {
  initial: PublicInfo;
  onCoreRequests: () => void;
}) {
  const [form, change, dirty] = useFormDraft<Config>(
    "public-settings",
    {
      ...initial.config,
      expected_revisions: initial.expected_revisions,
    },
    true,
  );
  const [info, setInfo] = useState(initial),
    [busy, setBusy] = useState(false),
    [error, setError] = useState(""),
    [result, setResult] = useState("");
  const [passwords, changePasswords] = useState({
    current: "",
    next: "",
    repeat: "",
  });
  const [events, setEvents] = useState("");
  const [allowlist, setAllowlist] = useState(
      (form.security.allowlist || []).join("\n"),
    ),
    [denylist, setDenylist] = useState(
      (form.security.denylist || []).join("\n"),
    );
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
  function security(next: Partial<Security>) {
    change({ ...form, security: { ...form.security, ...next } });
  }
  return (
    <>
      <p className="settings-intro">
        当前入口：
        {info.entrance === "local_password"
          ? "本机密码"
          : info.entrance === "network"
            ? "网络 HTTPS"
            : "本机管理"}
        {" · "}本机权限上限：{info.local_limit}
      </p>
      <div className="form-grid">
        <Field label="服务器本机">
          <input readOnly value={info.local_origin} />
        </Field>
        <Field label="网络地址">
          <input
            readOnly
            value={info.config.enabled ? info.config.origin : "未启用"}
          />
        </Field>
      </div>
      <p className="form-hint">
        网络接口：{info.listener_active ? "已监听，外部可达性待核对" : "未启用"}{" "}
        · 密码：
        {info.credential_ready ? "已设置" : "尚未设置"}
        {info.restart_required ? " · 需要重启 Owner" : ""}
      </p>
      {remote && <AdminSessions onCoreRequests={onCoreRequests} />}
      <form
        onSubmit={(event) => {
          event.preventDefault();
          if (
            !window.confirm(
              (form.max_permission !== info.config.max_permission
                ? `公网最高权限：${info.config.max_permission} → ${form.max_permission}。影响所有空间的公网请求，不会改变空间权限或提升已有任务的权限。\n`
                : "") +
                "保存公网设置？降低权限立即生效，认证变化可能要求重新登录。",
            )
          )
            return;
          void perform(async () => {
            const next = await api<PublicInfo>(
              "public-settings",
              {
                ...form,
                security: {
                  ...form.security,
                  allowlist: lines(allowlist),
                  denylist: lines(denylist),
                },
              },
              "PUT",
            );
            setInfo(next);
            change({
              ...next.config,
              expected_revisions: next.expected_revisions,
            });
            clearFormDraft("public-settings");
            void loadEnvironment().catch(report);
            setResult(
              next.restart_required
                ? "设置已保存，请在服务器本机重启 Owner 以启用新监听。"
                : "公网设置已保存。",
            );
          });
        }}
      >
        <fieldset disabled={busy}>
          <label className="check-line">
            <input
              type="checkbox"
              checked={form.enabled}
              disabled={remote && !info.config.enabled}
              onChange={(event) =>
                change({ ...form, enabled: event.target.checked })
              }
            />
            开启公网 Web
          </label>
          <Field label="HTTPS 地址">
            <input
              type="url"
              disabled={remote}
              required={form.enabled}
              value={form.origin}
              onChange={(event) =>
                change({ ...form, origin: event.target.value })
              }
              placeholder="https://bot.example.com"
            />
          </Field>
          <details>
            <summary>本机反向代理连接</summary>
            <Field label="Unix socket">
              <input
                disabled={remote}
                required
                value={form.socket}
                onChange={(event) =>
                  change({ ...form, socket: event.target.value })
                }
              />
            </Field>
            <Field label="Socket 用户组">
              <input
                disabled={remote}
                required
                value={form.socket_group}
                onChange={(event) =>
                  change({ ...form, socket_group: event.target.value })
                }
              />
            </Field>
          </details>
          <Field
            label="公网最高权限"
            hint="公网请求取 Core 上限、空间权限与此上限中的最低值。"
          >
            <Choice
              label="公网最高权限"
              value={form.max_permission}
              options={[
                ["none", "仅聊天"],
                ["ask", "修改前确认"],
                ["workspace", "工作区可写"],
                ["full", "完全访问"],
              ]}
              onChange={(max_permission) => change({ ...form, max_permission })}
            />
          </Field>
          <SettingsFold
            title="登录会话限制"
            summary={`最多 ${form.max_sessions} 个 · 空闲 ${form.idle_minutes} 分钟 · 有效 ${form.absolute_hours} 小时`}
          >
            <div className="form-grid">
              {(
                [
                  ["max_sessions", "最多登录会话", 1, 8],
                  ["idle_minutes", "无交互到期（分钟）", 1, 120],
                  ["absolute_hours", "绝对有效期（小时）", 1, 24],
                ] as const
              ).map(([id, label, min, max]) => (
                <Field key={id} label={label}>
                  <input
                    type="number"
                    required
                    min={min}
                    max={max}
                    value={form[id]}
                    onChange={(event) =>
                      change({ ...form, [id]: Number(event.target.value) })
                    }
                  />
                </Field>
              ))}
            </div>
          </SettingsFold>
          <SettingsFold
            title="登录保护"
            summary={`已开启 ${switches.filter(([key]) => form.security[key]).length} / ${switches.length} 项`}
          >
            <p className="form-hint">Cookie 检测只检查登录回传。</p>
            <div className="form-grid">
              {switches.map(([id, label]) => (
                <label className="check-line" key={id}>
                  <input
                    type="checkbox"
                    checked={form.security[id]}
                    onChange={(event) =>
                      security({ [id]: event.target.checked })
                    }
                  />
                  {label}
                </label>
              ))}
            </div>
            <div className="form-grid">
              {numbers.map(([id, label, min, max]) => (
                <Field key={id} label={label}>
                  <input
                    type="number"
                    required
                    min={min}
                    max={max}
                    value={form.security[id]}
                    onChange={(event) =>
                      security({ [id]: Number(event.target.value) })
                    }
                  />
                </Field>
              ))}
            </div>
          </SettingsFold>
          <SettingsFold
            title="IP 访问名单"
            summary={`白名单 ${form.security.allowlist_enabled ? lines(allowlist).length + " 项" : "未启用"} · 黑名单 ${form.security.denylist_enabled ? lines(denylist).length + " 项" : "未启用"}`}
          >
            <p className="form-hint">黑名单优先于白名单。</p>
            <div className="form-grid">
              <div>
                <label className="check-line">
                  <input
                    type="checkbox"
                    checked={form.security.allowlist_enabled}
                    onChange={(e) =>
                      security({ allowlist_enabled: e.target.checked })
                    }
                  />
                  启用 IP 白名单
                </label>
                <Field label="IP 白名单（每行地址或 CIDR）">
                  <textarea
                    rows={4}
                    value={allowlist}
                    onChange={(event) => {
                      setAllowlist(event.target.value);
                      security({ allowlist: lines(event.target.value) });
                    }}
                  />
                </Field>
              </div>
              <div>
                <label className="check-line">
                  <input
                    type="checkbox"
                    checked={form.security.denylist_enabled}
                    onChange={(e) =>
                      security({ denylist_enabled: e.target.checked })
                    }
                  />
                  启用 IP 黑名单
                </label>
                <Field label="IP 黑名单（每行地址或 CIDR）">
                  <textarea
                    rows={4}
                    value={denylist}
                    onChange={(event) => {
                      setDenylist(event.target.value);
                      security({ denylist: lines(event.target.value) });
                    }}
                  />
                </Field>
              </div>
            </div>
          </SettingsFold>
          <div className="settings-savebar">
            <DraftStatus
              dirty={dirty}
              busy={busy}
              hint="保存后按具体设置立即生效或等待重启。"
            />
            <Button type="submit">保存公网设置</Button>
          </div>
        </fieldset>
      </form>
      <Result error={error} text={dirty ? undefined : result} />
      {error && (
        <Button
          variant="outline"
          disabled={busy}
          onClick={() => {
            if (!window.confirm("放弃公网设置草稿，读取服务器当前值？")) return;
            void perform(async () => {
              const next = await api<PublicInfo>("public-settings");
              setInfo(next);
              change({
                ...next.config,
                expected_revisions: next.expected_revisions,
              });
              setAllowlist((next.config.security.allowlist || []).join("\n"));
              setDenylist((next.config.security.denylist || []).join("\n"));
              clearFormDraft("public-settings");
              setResult("已读取最新公网设置，请重新核对后保存。");
            });
          }}
        >
          读取最新公网设置
        </Button>
      )}
      <SettingsFold
        title="管理员密码"
        summary={info.credential_ready ? "已设置" : "尚未设置"}
      >
        <form
          onSubmit={(event) => {
            event.preventDefault();
            if (passwords.next !== passwords.repeat) {
              setError("两次新密码不一致。");
              return;
            }
            if (!window.confirm("修改管理员密码并撤销全部远程会话？")) return;
            void perform(async () => {
              const value = { ...passwords };
              changePasswords({ current: "", next: "", repeat: "" });
              await api(
                remote ? "public/password" : "public-password",
                remote
                  ? { Current: value.current, Password: value.next }
                  : { password: value.next },
              );
              setResult("密码已修改，远程会话已撤销。");
              if (remote) {
                requireLogin();
              }
            });
          }}
        >
          <fieldset disabled={busy}>
            {remote && (
              <Field label="当前密码">
                <input
                  type="password"
                  required
                  autoComplete="current-password"
                  value={passwords.current}
                  onChange={(event) =>
                    changePasswords({
                      ...passwords,
                      current: event.target.value,
                    })
                  }
                />
              </Field>
            )}
            <Field label="新密码">
              <input
                type="password"
                autoComplete="new-password"
                minLength={12}
                maxLength={1024}
                required
                value={passwords.next}
                onChange={(event) =>
                  changePasswords({ ...passwords, next: event.target.value })
                }
              />
            </Field>
            <Field label="再次输入新密码">
              <input
                type="password"
                autoComplete="new-password"
                minLength={12}
                maxLength={1024}
                required
                value={passwords.repeat}
                onChange={(event) =>
                  changePasswords({ ...passwords, repeat: event.target.value })
                }
              />
            </Field>
            <Button variant="outline" type="submit">
              更换密码
            </Button>
          </fieldset>
        </form>
      </SettingsFold>
      <SettingsFold title="安全事件与恢复">
        <div className="provider-actions">
          <Button
            variant="outline"
            disabled={busy}
            onClick={() =>
              void perform(async () =>
                setEvents(
                  JSON.stringify(
                    await api(remote ? "public/security" : "public-recovery"),
                    null,
                    2,
                  ),
                ),
              )
            }
          >
            读取安全事件
          </Button>
          {!remote && (
            <Button
              variant="ghost"
              disabled={busy}
              onClick={() => {
                if (window.confirm("解除当前临时锁定？既有静态名单保留。"))
                  void perform(async () => {
                    await api("public-recovery", {});
                    setResult("临时锁定已解除。");
                  });
              }}
            >
              解除临时锁定
            </Button>
          )}
        </div>
        {events && <pre className="settings-output">{events}</pre>}
        <p className="form-hint">
          被名单或锁定阻止登录时，通过 SSH 本机执行 public clear-locks、public
          disable 或 public password。
        </p>
      </SettingsFold>
    </>
  );
}

function requireLogin() {
  setCSRF("");
  clearDrafts();
  resetRuntime();
  window.dispatchEvent(new Event("freeagent-auth-required"));
}

type AdminSession = { id: string; active: string; current: boolean };
function AdminSessions({ onCoreRequests }: { onCoreRequests: () => void }) {
  const resource = useResource<{
    account: { username: string };
    sessions: AdminSession[];
  }>("public/account");
  const [draft, setDraft] = useState<string>();
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  if (!resource.value) return <Loading error={resource.error} />;
  const { account, sessions } = resource.value;
  async function perform(action: () => Promise<void>) {
    setBusy(true);
    setError("");
    try {
      await action();
    } catch (error) {
      setError((error as Error).message);
    } finally {
      setBusy(false);
    }
  }
  return (
    <section className="settings-section">
      <h2>管理账号</h2>
      <Button variant="outline" onClick={onCoreRequests}>
        <ClipboardList />
        Core 管理请求
      </Button>
      <form
        onSubmit={(event) => {
          event.preventDefault();
          if (
            !draft ||
            draft === account.username ||
            !window.confirm("保存用户名并撤销全部远程会话？")
          )
            return;
          void perform(async () => {
            await api("public/account", { username: draft }, "PUT");
            requireLogin();
          });
        }}
      >
        <Field label="用户名">
          <input
            value={draft ?? account.username}
            autoComplete="username"
            maxLength={64}
            spellCheck={false}
            pattern="[A-Za-z0-9][A-Za-z0-9._\-]{0,63}"
            required
            disabled={busy}
            onChange={(event) => setDraft(event.target.value)}
          />
        </Field>
        <Button
          type="submit"
          variant="outline"
          disabled={busy || !draft || draft === account.username}
        >
          保存用户名
        </Button>
      </form>
      <details>
        <summary>活动登录会话（{sessions.length}）</summary>
        <Button
          variant="ghost"
          disabled={busy}
          onClick={() =>
            void perform(async () => {
              await resource.reload();
            })
          }
        >
          刷新
        </Button>
        {sessions.map((session) => (
          <div className="setting-line" key={session.id}>
            <span>
              {session.current ? "当前会话" : "其他会话"} ·{" "}
              {new Date(session.active).toLocaleString()}
            </span>
            <Button
              variant="outline"
              disabled={busy}
              onClick={() => {
                if (!window.confirm("撤销这个登录会话？已开始的任务仍会保留。"))
                  return;
                void perform(async () => {
                  await api("public/revoke-session", { id: session.id });
                  if (session.current) requireLogin();
                  else await resource.reload();
                });
              }}
            >
              撤销
            </Button>
          </div>
        ))}
      </details>
      <Result error={error} />
    </section>
  );
}
