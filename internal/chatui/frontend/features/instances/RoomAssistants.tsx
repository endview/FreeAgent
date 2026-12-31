import { useState, useEffect, useRef } from "react";
import {
  ExternalLink,
  LogIn,
  LogOut,
  X,
  Copy,
  Plug,
  RefreshCw,
  Settings2,
  Check,
  Unplug,
} from "lucide-react";
import {
  Dialog,
  DialogContent,
  DialogTitle,
  DialogHeader,
  DialogDescription,
  DialogFooter,
} from "@/components/ui/dialog";
import { Button } from "@/components/ui/button";
import { api, remote } from "@/lib/api/client";
import { loadNavigation } from "@/lib/store/runtime";
import type { RoomGroup } from "./DiscussionPage";
import { MemberMark, professional } from "./Avatar";
import { RoomAccount } from "./RoomAccount";
import { RenewAssistant } from "./RenewAssistant";
import {
  MemberOptions,
  maxReminderSeconds,
  type Options,
  type ModelChoice,
} from "./MemberOptions";
import "./room-assistants.css";

export const providers = {
  codex: "Codex CLI",
  claude: "Claude Code",
  agy: "Antigravity",
};
type Kind = keyof typeof providers;
export type Assistant = {
  options?: Options;
  id: string;
  kind: Kind;
  name: string;
  avatar?: string;
  web?: boolean;
  materials?: boolean;
  paused?: boolean;
};
type Probe = {
  ready: boolean;
  version?: string;
  reason?: string;
  models?: ModelChoice[];
};
const names = { codex: "Codex", claude: "Claude", agy: "Antigravity" };
const icons = { codex: "code", claude: "writing", agy: "research" };
const requirements = {
  codex: "Codex 登录 · OpenAI",
  claude: "精简模式 · Anthropic API Key",
  agy: "Linux · bubblewrap",
};

type Login = { id: string; url: string };
export const assistantPath = remote
  ? "group-room/admin/assistants"
  : "group-room/assistants";
const googlePath = assistantPath + "/google";

export function RoomAssistants({
  group,
  refresh,
  focus,
}: {
  focus?: Assistant;
  group?: RoomGroup;
  refresh?: () => Promise<void>;
}) {
  const [base, setBase] = useState<RoomGroup>();
  const [draft, setDraft] = useState<Assistant[]>([]);
  const [checks, setChecks] = useState<Partial<Record<Kind, Probe>>>({});
  const [problem, setProblem] = useState("");
  const [busy, setBusy] = useState("");
  const [google, setGoogle] = useState(true);
  const [accounts, setAccounts] = useState({ codex: true, claude: true });
  const [authorizing, setAuthorizing] = useState("");
  const [connected, setConnected] = useState(false);
  const [login, setLogin] = useState<Login>();
  const submitted = useRef("");
  const [code, setCode] = useState("");
  const [copied, setCopied] = useState(false);
  const [disconnect, setDisconnect] = useState(false);
  useEffect(() => {
    if (!login) return;
    const timer = setTimeout(() => {
      setLogin(undefined);
      setCode("");
      setProblem("授权已超时，请重新登录。");
    }, 300000);
    return () => {
      clearTimeout(timer);
      if (submitted.current !== login.id)
        void api(googlePath, { action: "cancel", id: login.id }).catch(
          () => {},
        );
    };
  }, [login]);
  const close = () => {
    setAuthorizing("");
    setBase(undefined);
    setProblem("");
    setCode("");
    setLogin(undefined);
    setDisconnect(false);
  };
  if (
    group?.state === "unavailable" ||
    (group?.owner && group.owner !== group.self)
  )
    return null;
  const open = async () => {
    setProblem("");
    setBusy("open");
    try {
      const g = group ?? (await api<RoomGroup>("group-room"));
      if (g.state === "unavailable" || (g.owner && g.owner !== g.self))
        throw Error("请在建房 Core 管理外部助手。");
      setGoogle(
        g.assistants?.some((a) => a.kind === "agy") ? !!g.agy_google : true,
      );
      const useAccount = (kind: "codex" | "claude") =>
        g.assistants?.some((a) => a.kind === kind)
          ? !!g.cli_accounts?.[kind]
          : true;
      setAccounts({ codex: useAccount("codex"), claude: useAccount("claude") });
      const profile = await api<{ connected?: boolean }>(googlePath, {
        action: "status",
      }).catch(() => ({ connected: false }));
      setConnected(!!profile.connected);
      setDraft(g.assistants ?? []);
      setChecks({});
      setBase(g);
    } catch (e) {
      setProblem((e as Error).message);
    } finally {
      setBusy("");
    }
  };
  const save = async () => {
    if (!base) return;
    setBusy("save");
    setProblem("");
    try {
      await api(
        assistantPath,
        {
          group_id: base.group_id ?? "",
          revision: base.revision ?? 0,
          names_revision: base.names_revision ?? 0,
          avatar_revision: base.avatar_revision ?? 0,
          assistants: draft,
          google,
          cli_accounts: accounts,
          confirmed: true,
          web: remote,
          start_replies: base.state !== "ready",
        },
        "PUT",
      );
      close();
      await Promise.all([refresh?.(), loadNavigation()]);
    } catch (e) {
      setProblem((e as Error).message);
    } finally {
      setBusy("");
    }
  };
  const probe = async (
    kind: Kind,
    model = draft.find((a) => a.kind === kind)?.options?.model,
  ) => {
    setBusy(kind);
    setProblem("");
    try {
      const result = await api<Probe>(assistantPath, {
        kind,
        discover: true,
        model,
        account: kind !== "agy" && accounts[kind],
        google: kind === "agy" && google,
      });
      setChecks((old) => ({ ...old, [kind]: result }));
    } catch (e) {
      setProblem((e as Error).message);
    } finally {
      setBusy("");
    }
  };
  const authorize = async (action: "start" | "finish" | "disconnect") => {
    setBusy("google");
    setProblem("");
    if (action === "finish" && login) submitted.current = login.id;
    setCopied(false);
    setChecks((old) => ({ ...old, agy: undefined }));
    try {
      const request =
        action === "finish" ? { action, id: login?.id, code } : { action };
      setCode("");
      const result = await api<Login & { connected?: boolean }>(
        googlePath,
        request,
      );
      if (action === "start") {
        if (
          !result.id ||
          new URL(result.url).origin !== "https://accounts.google.com"
        )
          throw Error("Google 授权链接无效。");
        setLogin(result);
      } else {
        setConnected(!!result.connected);
        setDisconnect(false);
        if (result.connected) await probe("agy");
      }
    } catch (e) {
      setProblem((e as Error).message);
    } finally {
      if (action === "finish") setLogin(undefined);
      setBusy("");
    }
  };
  return (
    <>
      <Button
        type="button"
        title={focus ? "设置 " + focus.name : "管理外部助手"}
        className={focus ? "seat-settings" : undefined}
        aria-label={focus ? "设置 " + focus.name : "外部助手"}
        variant={group?.state === "ready" ? "outline" : "default"}
        disabled={!!busy}
        onClick={() => void open()}
      >
        {focus ? (
          <Settings2 />
        ) : (
          <>
            <Plug />
            <span>
              {group?.state === "ready" ? "接入助手" : "接入外部助手"}
            </span>
          </>
        )}
      </Button>
      {!base && problem && <small role="alert">{problem}</small>}
      {base && (
        <Dialog
          open
          onOpenChange={(v) => {
            if (!v && !busy) {
              close();
            }
          }}
        >
          <DialogContent className="assistant-picker">
            <DialogHeader>
              <DialogTitle>外部助手</DialogTitle>
              <DialogDescription>
                {remote && base.state !== "ready"
                  ? "首次建房将开启本 Core 的新点名回复，并允许已登录的 Web 管理员访问。"
                  : "运行位置：当前 Core 所在主机。检测不发送消息。"}
              </DialogDescription>
            </DialogHeader>
            <div className="assistant-rows">
              {(Object.keys(providers) as Kind[])
                .filter((k) => !focus || k === focus.kind)
                .map((kind) => {
                  const a = draft.find((v) => v.kind === kind),
                    status = checks[kind];
                  const edit = (patch: Partial<Assistant>) =>
                    setDraft(
                      draft.map((v) =>
                        v.kind === kind ? { ...v, ...patch } : v,
                      ),
                    );
                  const mark = a?.id || kind;
                  const personal = kind !== "agy" && accounts[kind];
                  return (
                    <section key={kind}>
                      <div className="assistant-main">
                        <MemberMark
                          name={providers[kind]}
                          id={mark}
                          host={{
                            core_id: mark,
                            avatar_id: a?.avatar || icons[kind],
                          }}
                        />
                        <div>
                          <strong>{providers[kind]}</strong>
                          <small role="status">
                            {busy === kind
                              ? "正在检测…"
                              : status
                                ? [
                                    status.version,
                                    status.ready
                                      ? "环境检查通过"
                                      : status.reason,
                                  ]
                                    .filter(Boolean)
                                    .join(" · ")
                                : a
                                  ? a.paused
                                    ? "已暂停"
                                    : a.id
                                      ? "已加入"
                                      : "待加入"
                                  : personal
                                    ? "个人账号"
                                    : requirements[kind]}
                          </small>
                        </div>
                        {!(kind === "agy" && google && !connected) && (
                          <Button
                            type="button"
                            variant="ghost"
                            disabled={!!busy || !!authorizing}
                            aria-label={"检测 " + providers[kind]}
                            title={
                              a
                                ? "重新检测并刷新模型列表"
                                : "检测 Core 所在主机"
                            }
                            onClick={() => void probe(kind)}
                          >
                            <RefreshCw />
                            {a &&
                              kind !== "claude" &&
                              !status?.models?.length &&
                              "刷新模型"}
                            {!status && !a && "检测"}
                          </Button>
                        )}
                        {a ? (
                          <Button
                            type="button"
                            title="移出房间，保留历史"
                            variant="ghost"
                            disabled={!!busy}
                            onClick={() =>
                              setDraft(draft.filter((v) => v.kind !== kind))
                            }
                          >
                            <Unplug />
                            移出
                          </Button>
                        ) : (
                          status?.ready && (
                            <Button
                              type="button"
                              disabled={!!busy}
                              onClick={() =>
                                setDraft([
                                  ...draft,
                                  {
                                    kind,
                                    name: names[kind],
                                    id: "",
                                    avatar: icons[kind],
                                    web: remote,
                                    options: {},
                                  },
                                ])
                              }
                            >
                              加入
                            </Button>
                          )
                        )}
                      </div>

                      {kind !== "agy" && (
                        <RoomAccount
                          kind={kind}
                          account={personal}
                          joined={!!a}
                          locked={!!busy || !!authorizing || !!login}
                          onMode={(mode) => {
                            setAccounts((prev) => ({ ...prev, [kind]: mode }));
                            setChecks((prev) => ({
                              ...prev,
                              [kind]: undefined,
                            }));
                            setProblem("");
                          }}
                          onBusy={(v) => setAuthorizing(v ? kind : "")}
                          onReady={() => void probe(kind)}
                        />
                      )}
                      {kind === "agy" && (
                        <div className="agy-auth">
                          <div className="agy-line">
                            {a ? (
                              <span>
                                {google ? "Google 个人账号" : "Gemini API Key"}
                              </span>
                            ) : (
                              <div
                                role="group"
                                aria-label="Antigravity 登录方式"
                                className="agy-method"
                              >
                                {[true, false].map((v) => (
                                  <button
                                    key={String(v)}
                                    type="button"
                                    aria-pressed={google === v}
                                    disabled={!!busy || !!login}
                                    onClick={() => {
                                      setGoogle(v);
                                      setChecks((old) => ({
                                        ...old,
                                        agy: undefined,
                                      }));
                                      setDisconnect(false);
                                      setProblem("");
                                    }}
                                  >
                                    {v ? "Google 个人账号" : "API Key"}
                                  </button>
                                ))}
                              </div>
                            )}
                            {google &&
                              !login &&
                              (!connected ? (
                                <Button
                                  type="button"
                                  variant="outline"
                                  disabled={!!busy || !!a?.id}
                                  onClick={() => void authorize("start")}
                                >
                                  <LogIn />
                                  登录 Google
                                </Button>
                              ) : !a ? (
                                <Button
                                  type="button"
                                  variant="ghost"
                                  disabled={!!busy}
                                  onClick={() => setDisconnect(true)}
                                >
                                  <LogOut />
                                  退出登录
                                </Button>
                              ) : (
                                <span>已登录</span>
                              ))}
                          </div>
                          {disconnect && (
                            <div className="agy-line">
                              清除此 Core 的 Google 登录？
                              <Button
                                type="button"
                                variant="ghost"
                                disabled={!!busy}
                                onClick={() => setDisconnect(false)}
                              >
                                返回
                              </Button>
                              <Button
                                type="button"
                                disabled={!!busy}
                                onClick={() => void authorize("disconnect")}
                              >
                                确认退出
                              </Button>
                            </div>
                          )}
                          {login && (
                            <>
                              <div className="agy-line">
                                <a
                                  href={login.url}
                                  target="_blank"
                                  rel="noreferrer noopener"
                                >
                                  打开 Google 授权页 <ExternalLink size={14} />
                                </a>
                                <Button
                                  type="button"
                                  variant="ghost"
                                  onClick={() =>
                                    void navigator.clipboard
                                      .writeText(login.url)
                                      .then(() => setCopied(true))
                                      .catch(() =>
                                        setProblem("请右键复制授权链接。"),
                                      )
                                  }
                                >
                                  <Copy />
                                  {copied ? "已复制" : "复制链接"}
                                </Button>
                              </div>
                              <div className="agy-line">
                                <input
                                  type="password"
                                  aria-label="Google 授权码"
                                  autoComplete="off"
                                  maxLength={4096}
                                  placeholder="粘贴授权码或回调网址"
                                  disabled={!!busy}
                                  value={code}
                                  onChange={(e) => setCode(e.target.value)}
                                  onKeyDown={(e) => {
                                    if (
                                      e.key === "Enter" &&
                                      !busy &&
                                      code.trim()
                                    ) {
                                      e.preventDefault();
                                      void authorize("finish");
                                    }
                                  }}
                                />
                                <Button
                                  type="button"
                                  disabled={!!busy || !code.trim()}
                                  onClick={() => void authorize("finish")}
                                >
                                  {busy ? "验证中…" : "完成登录"}
                                </Button>
                                <Button
                                  type="button"
                                  variant="ghost"
                                  title="取消登录"
                                  aria-label="取消登录"
                                  disabled={!!busy}
                                  onClick={() => {
                                    setCode("");
                                    setLogin(undefined);
                                  }}
                                >
                                  <X />
                                </Button>
                              </div>
                            </>
                          )}
                        </div>
                      )}
                      {a && (
                        <MemberOptions
                          a={a}
                          models={status?.models}
                          onChange={(options) => edit({ options })}
                          discover={(model) => void probe(kind, model)}
                        />
                      )}
                      {a && (
                        <div className="assistant-options">
                          {a.id && (
                            <RenewAssistant
                              group={base}
                              seat={a.id}
                              onRenewed={refresh}
                              disabled={!!busy || !!authorizing || !!login}
                            />
                          )}
                          <input
                            aria-label={providers[kind] + " 昵称"}
                            value={a.name}
                            maxLength={32}
                            onChange={(e) => edit({ name: e.target.value })}
                          />
                          <div className="assistant-icons">
                            {professional.map(({ id, icon: Icon, name }) => (
                              <button
                                type="button"
                                key={id}
                                aria-pressed={a.avatar === id}
                                title={name}
                                aria-label={name}
                                onClick={() => edit({ avatar: id })}
                              >
                                <Icon size={16} />
                              </button>
                            ))}
                          </div>
                          <div>
                            {(
                              [
                                ["materials", "可接收资料"],
                                ["web", "允许公网点名"],
                                ["paused", "暂停"],
                              ] as const
                            )
                              .filter(
                                ([id]) =>
                                  id !== "web" ||
                                  !personal ||
                                  (remote && (!a.id || a.web)),
                              )
                              .map(([id, title]) => (
                                <label key={id}>
                                  <input
                                    type="checkbox"
                                    checked={!!a[id]}
                                    onChange={(e) =>
                                      edit({ [id]: e.target.checked })
                                    }
                                  />
                                  {title}
                                </label>
                              ))}
                          </div>
                        </div>
                      )}
                    </section>
                  );
                })}
            </div>
            {problem && <p role="alert">{problem}</p>}
            <DialogFooter>
              <Button variant="outline" disabled={!!busy} onClick={close}>
                取消
              </Button>
              <Button
                disabled={
                  !!busy ||
                  !!login ||
                  !!authorizing ||
                  JSON.stringify(draft) ===
                    JSON.stringify(base.assistants ?? []) ||
                  draft.some(
                    (a) =>
                      !a.name.trim() ||
                      (a.options?.timeout !== undefined &&
                        (!Number.isInteger(a.options.timeout) ||
                          a.options.timeout < 30 ||
                          a.options.timeout > maxReminderSeconds)) ||
                      (a.options?.history ?? 0) > 50 ||
                      (a.options?.history ?? 0) < 0,
                  )
                }
                onClick={() => void save()}
              >
                <Check />
                {busy === "save"
                  ? "正在保存…"
                  : base.state === "ready"
                    ? "确认修改"
                    : "创建讨论室并加入"}
              </Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>
      )}
    </>
  );
}

export const reviewState: Record<string, string> = {
  image_missing: "未收到图片，请检查助手版本、模型和账号的生图权限",
  image_invalid: "图片无效或超过限制（PNG、JPEG、WebP，最大 6 MiB）",
  reply_too_large: "回复超出传输限制，未发布",
  idle_timeout: "长时间无响应，已停止",
  repeated_output: "检测到连续重复输出，已停止",
  oversized_link: "检测到超长链接，已停止",
  interrupted: "搜索中断，未生成最终回答",
  native_search_failed: "原生搜索失败，未生成最终回答",
  acp_error: "助手响应格式异常，未取得最终回答",
  checkpoint_failed: "保存搜索进度失败",
  blocked: "已阻止未授权的工具调用",
  login_required: "登录已失效，请在外部助手设置中重新登录",
  search_failed: "检索失败，请检查搜索连接或取消检索重试",
  queued: "排队中",
  running: "正在回答",
  unknown: "结果未知",
  posting: "正在回帖",
  sent: "已回复",
  expired: "排队超时",
  timeout: "已因超时结束",
  authorization_changed: "助手程序或登录身份已变化，请重新授权",
  unavailable: "助手连接不可用",
  revoked: "授权已变更或回帖被拒",
  stopped: "已停止",
};
