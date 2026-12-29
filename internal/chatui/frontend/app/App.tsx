import {
  lazy,
  Suspense,
  useCallback,
  useEffect,
  useRef,
  useState,
  type CSSProperties,
  type ReactNode,
} from "react";
import {
  Folder,
  ChevronRight,
  Search,
  Moon,
  Sun,
  Settings2,
  Menu,
  X,
  RefreshCw,
  Boxes,
  MessagesSquare,
  HardDrive,
  SquarePen,
  Plus,
} from "lucide-react";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogTitle,
  DialogDescription,
  DialogHeader,
} from "@/components/ui/dialog";
import { Divider } from "@/components/Divider";
import { api, login, publicSession, remote, setCSRF } from "@/lib/api/client";
import {
  loadEnvironment,
  loadMoreNavigation,
  loadNavigation,
  loadSnapshot,
  report,
  notify,
  searchNavigation,
  selectConversation,
  startRuntime,
  resetRuntime,
  update,
  useRuntime,
} from "@/lib/store/runtime";
import {
  applyTheme,
  loadView,
  saveView,
  viewCommand,
  type ViewPreferences,
} from "@/lib/platform";
import { allowProviderExit, clearDrafts, hasPendingWork, messageDraft } from "@/lib/drafts";
import ConversationPage from "@/features/conversations/ConversationPage";
import { Choice } from "@/components/Choice";
import { Navigation } from "@/features/conversations/Navigation";
import { LoginPage } from "@/features/auth/LoginPage";
import { Reauthenticate } from "@/features/auth/Reauthenticate";
import {
  ManagementProvider,
  ConversationMenu,
  SpaceMenu,
} from "@/features/conversations/Management";
import {
  settingsDestination,
  isSpaceSettings,
} from "@/lib/presentation/settings-route.mjs";
const SettingsPage = lazy(() => import("@/features/settings/SettingsPage"));
const CorePage = lazy(() => import("@/features/instances/CorePage"));
const DiscussionPage = lazy(
  () => import("@/features/instances/DiscussionPage"),
);

export default function App() {
  return (
    <ManagementProvider>
      <WorkspaceApp />
    </ManagementProvider>
  );
}
function WorkspaceApp() {
  const state = useRuntime();
  const [authenticated, setAuthenticated] = useState(!remote);
  const [sessionCheck, setSessionCheck] = useState<"checking" | "failed" | "ready">(remote ? "checking" : "ready");
  const [password, setPassword] = useState("");
  const [username, setUsername] = useState("admin");
  const [loginError, setLoginError] = useState("");
  const [loggingIn, setLoggingIn] = useState(false);
  const loginInFlight = useRef(false);
  const [view, setView] = useState(
    settingsDestination(
      new URLSearchParams(location.search).get("view") || "chat",
    ).view,
  );
  const [section, setSection] = useState(
    settingsDestination(
      new URLSearchParams(location.search).get("view") || "chat",
      new URLSearchParams(location.search).get("section") || "providers",
    ).section,
  );
  const [mobile, setMobile] = useState(false);
  const menuButton = useRef<HTMLButtonElement>(null);
  const [theme, setTheme] = useState<ViewPreferences["theme"]>(() => {
    try {
      const saved =
        (window as Window & { __freeagentInitialView?: { theme?: string } })
          .__freeagentInitialView?.theme ||
        localStorage.getItem("freeagent.theme");
      return saved === "light" || saved === "system" ? saved : "dark";
    } catch {
      return "system";
    }
  });
  const loadedView = useRef("");
  const [systemDark, setSystemDark] = useState(
    () => matchMedia("(prefers-color-scheme: dark)").matches,
  );
  useEffect(() => {
    const media = matchMedia("(prefers-color-scheme: dark)");
    const update = () => setSystemDark(media.matches);
    media.addEventListener("change", update);
    return () => media.removeEventListener("change", update);
  }, []);
  const light = theme === "light" || (theme === "system" && !systemDark);
  const [side, setSide] = useState(232);
  const [reading, setReading] = useState(846);
  const [composerMax, setComposerMax] = useState(190);
  const [query, setQuery] = useState("");
  const [managementSpace, setManagementSpace] = useState(
    new URLSearchParams(location.search).get("space") || "",
  );
  const [managementSelected, setManagementSelected] = useState("");
  useEffect(() => {
    const fn = (event: Event) => {
      const d = (
        event as CustomEvent<{ view: string; space: string; selected: string }>
      ).detail;
      setManagementSelected(d.selected);
      if (d.view === "chat") void openChat(d.selected);
      else
        route(
          d.view,
          d.view === "settings" ? d.space : section,
          state.selected,
          d.view === "settings" ? "" : d.space,
        );
    };
    window.addEventListener("freeagent-management-navigate", fn);
    return () =>
      window.removeEventListener("freeagent-management-navigate", fn);
  });
  function route(
    nextView: string,
    nextSection = section,
    chat = state.selected,
    space = managementSpace,
  ) {
    ({ view: nextView, section: nextSection } = settingsDestination(
      nextView,
      nextSection,
    ));
    if ((nextView !== view || nextSection !== section) && !allowProviderExit()) return;
    const params = new URLSearchParams(location.search);
    if (nextView === "chat") params.delete("view");
    else params.set("view", nextView);
    if (
      nextView === "settings" ||
      (nextView === "cores" &&
        ["requests", "mailboxes", "group"].includes(nextSection))
    )
      params.set("section", nextSection);
    else params.delete("section");
    if (nextView === "settings" && isSpaceSettings(nextSection) && space)
      params.set("space", space);
    else params.delete("space");
    if (chat) params.set("chat", chat);
    else params.delete("chat");
    history.pushState(
      {},
      "",
      location.pathname + (params.size ? "?" + params : "") + location.hash,
    );
    setView(nextView);
    setSection(nextSection);
    setManagementSpace(
      nextView === "settings" && isSpaceSettings(nextSection) ? space : "",
    );
    setMobile(false);
  }
  const openChat = useCallback(async (chat: string) => {
    if (!allowProviderExit()) return;
    const params = new URLSearchParams(location.search);
    params.delete("view");
    params.delete("section");
    params.delete("space");
    if (chat) params.set("chat", chat);
    else params.delete("chat");
    history.pushState(
      {},
      "",
      location.pathname + (params.size ? "?" + params : "") + location.hash,
    );
    setView("chat");
    setMobile(false);
    await selectConversation(chat);
  }, []);
  useEffect(() => {
    const pop = () => {
      if (!allowProviderExit()) {
        const params = new URLSearchParams(location.search);
        params.set("view","settings");
        params.set("section","providers");
        history.pushState({}, "", location.pathname+"?"+params+location.hash);
        return;
      }
      const params = new URLSearchParams(location.search);
      const destination = settingsDestination(
        params.get("view") || "chat",
        params.get("section") || "providers",
      );
      setView(destination.view);
      setManagementSpace(params.get("space") || "");
      setManagementSelected("");
      setSection(destination.section);
      void selectConversation(params.get("chat") || "").catch(report);
    };
    const auth = () => {
      resetRuntime();
      clearDrafts();
      setAuthenticated(false);
    };
    window.addEventListener("popstate", pop);
    window.addEventListener("freeagent-auth-required", auth);
    return () => {
      window.removeEventListener("popstate", pop);
      window.removeEventListener("freeagent-auth-required", auth);
    };
  }, []);
  useEffect(() => {
    if (sessionCheck !== "checking") return;
    let live = true;
    publicSession().then((info) => {
      if (!live) return;
      if (typeof info?.authenticated !== "boolean") throw new Error("会话响应无效");
      if (info.authenticated) {
        setCSRF(info.csrf || "");
        setAuthenticated(true);
      }
      setSessionCheck("ready");
    }).catch(() => { if(live) setSessionCheck("failed"); });
    return () => { live = false };
  }, [sessionCheck]);
  useEffect(() => {
    if (authenticated) startRuntime().catch(report);
  }, [authenticated]);
  useEffect(() => {
    const media = matchMedia("(prefers-color-scheme:dark)");
    const sync = () => applyTheme(theme);
    sync();
    media.addEventListener("change", sync);
    return () => media.removeEventListener("change", sync);
  }, [theme]);
  useEffect(() => {
    const id = state.environment?.environment;
    if (!id) return;
    let disposed = false;
    loadView(id).then((value) => {
      if (disposed) return;
      setTheme(value.theme);
      setSide(value.sidebar);
      setReading(value.reading);
      setComposerMax(value.composer);
      loadedView.current = id;
    });
    return () => {
      disposed = true;
    };
  }, [state.environment?.environment]);
  useEffect(() => {
    const id = state.environment?.environment;
    if (!id || loadedView.current !== id) return;
    const timer = setTimeout(
      () =>
        void saveView(id, {
          theme,
          sidebar: side,
          reading,
          composer: composerMax,
        }),
      180,
    );
    return () => clearTimeout(timer);
  }, [state.environment?.environment, theme, side, reading, composerMax]);
  useEffect(() => {
    const refresh = () => update({ refreshRequired: true });
    window.addEventListener("freeagent-refresh-required", refresh);
    return () =>
      window.removeEventListener("freeagent-refresh-required", refresh);
  }, []);
  const desktopBusy = Boolean(
    state.snapshot?.busy || state.snapshot?.active_chats?.length,
  );
  useEffect(() => {
    void window.faSetBusy?.(desktopBusy).catch(() => {});
  }, [desktopBusy]);
  const attentionKey =
    state.snapshot?.view.turns
      .filter((turn) => turn.state === "awaiting_approval")
      .map((turn) => turn.key)
      .join(",") || "";
  useEffect(() => {
    document.title = attentionKey
      ? "（等待确认）FreeAgent Chat"
      : "FreeAgent Chat";
    if (attentionKey) void window.faAttention?.().catch(() => {});
  }, [attentionKey]);
  function setPreferences(value: ViewPreferences) {
    setTheme(value.theme);
    setSide(value.sidebar);
    setReading(value.reading);
    setComposerMax(value.composer);
  }
  async function submitLogin(event: React.FormEvent) {
    event.preventDefault();
    if (loginInFlight.current) return;
    loginInFlight.current = true;
    setLoggingIn(true);
    setLoginError("");
    const value = password;
    setPassword("");
    try {
      const info = await login(username, value);
      if (!info.authenticated) throw new Error("登录未完成。");
      setAuthenticated(true);
    } catch (error) {
      setLoginError(error instanceof Error ? error.message : "登录失败。");
    } finally {
      loginInFlight.current = false;
      setLoggingIn(false);
    }
  }
  const searchTimer = useRef<number | undefined>(undefined);
  const selected =
    state.chats.find((item) => item.id === state.selected) ||
    state.snapshot?.view.conversation;
  const chats = state.chats;
  const [searching, setSearching] = useState(false);
  const nav = (
    <>
      <div
        className="brand"
        title={
          state.environment?.server_version || state.snapshot?.server_version
        }
      >
        <div className="brand-symbol" aria-hidden="true">
          <span />
          <span />
          <span />
        </div>
        <strong>FreeAgent</strong>
        <button
          className="search-toggle"
          title="搜索对话"
          aria-label="查找对话"
          aria-expanded={searching || !!query}
          onClick={(e) => {
            if (query || !searching) {
              const input = e.currentTarget
                .closest(".sidebar,.mobile-navigation")
                ?.querySelector<HTMLInputElement>(".nav-search input");
              setSearching(true);
              requestAnimationFrame(() => input?.focus());
            } else setSearching(false);
          }}
        >
          <Search size={16} />
        </button>
      </div>
      <Button
        variant="outline"
        className="new-chat"
        onClick={() => openChat("").catch(report)}
      >
        <SquarePen size={16} />
        新对话
        <Plus size={14} aria-hidden="true" />
      </Button>
      <label className="nav-search" hidden={!searching && !query}>
        <Search size={16} />
        <input
          onKeyDown={(e) => {
            if (e.key === "Escape" && !query) setSearching(false);
          }}
          aria-label="搜索对话"
          placeholder="搜索对话"
          value={query}
          onChange={(event) => {
            const value = event.target.value;
            setQuery(value);
            clearTimeout(searchTimer.current);
            searchTimer.current = window.setTimeout(
              () => searchNavigation(value).catch(report),
              220,
            );
          }}
        />
      </label>
      <div className="nav-work">
        {" "}
        <button
          className={`nav-settings ${view === "rooms" ? "active" : ""}`}
          aria-current={view === "rooms" ? "page" : undefined}
          onClick={() => route("rooms", "")}
        >
          <MessagesSquare size={17} />
          讨论室
          <ChevronRight className="nav-settings-chevron" size={15} />
        </button>
        <button
          className={`nav-settings ${view === "cores" ? "active" : ""}`}
          aria-current={view === "cores" ? "page" : undefined}
          onClick={() => route("cores", "instances")}
        >
          <Boxes size={17} />多 Core
          <ChevronRight className="nav-settings-chevron" size={15} />
        </button>
      </div>
      <div className="space-heading">
        <Folder size={15} />
        <Choice
          label="当前空间"
          value={state.navSpace || "__all"}
          options={[
            ["__all", "所有空间"],
            ...state.spaces.map(
              (space) => [space.id, space.title] as [string, string],
            ),
          ]}
          onChange={(id) =>
            searchNavigation(query, id === "__all" ? "" : id).catch(report)
          }
        />
        <SpaceMenu spaceID={state.navSpace || ""} />
      </div>
      <Navigation
        chats={chats}
        selected={view === "chat" ? state.selected : ""}
        onOpen={(id) => openChat(id).catch(report)}
      />
      {!chats.length && (
        <p className="navigation-empty">
          {query ? "没有匹配标题的会话" : "还没有对话"}
        </p>
      )}
      {query && <p className="nav-search-scope">搜索当前空间内的会话标题</p>}
      {state.navMore && (
        <button
          className="nav-load-more"
          disabled={state.navLoading}
          onClick={() => loadMoreNavigation().catch(report)}
        >
          {state.navLoading ? "正在读取…" : "更多会话"}
        </button>
      )}
      <div className="sidebar-footer">
        <button
          className={`nav-settings ${view === "settings" ? "active" : ""}`}
          onClick={() => {
            route("settings", view === "settings" ? section : "providers");
            const url = new URL(location.href);
            url.searchParams.delete("section");
            history.replaceState({}, "", url);
          }}
        >
          <Settings2 size={17} />
          设置
          <ChevronRight className="nav-settings-chevron" size={15} />
        </button>
        <div className="footer-bottom">
          <div className="core-identity">
            <span className="connection-label">
              <span
                className={state.connected ? "online-dot" : "offline-dot"}
              />
              {remote ? "远程 Core" : "本地 Core"}
              <span>{state.connected ? "已连接" : "重新连接中"}</span>
            </span>
            <span
              className="workspace-path"
              title={state.environment?.workspace}
            >
              <HardDrive size={13} aria-hidden="true" />
              <span>
                {state.environment?.workspace?.split(/[\\/]/).pop() || "工作区"}
              </span>
            </span>
          </div>
          <button
            aria-label="切换主题"
            title={light ? "切换至深色" : "切换至浅色"}
            onClick={() => setTheme(light ? "dark" : "light")}
          >
            {light ? <Moon size={16} /> : <Sun size={16} />}
          </button>
        </div>
      </div>
    </>
  );
  const workspaceHeader = (tools?: ReactNode, settingsGroup?: string) => (
    <header className="workspace-header">
      <div className="breadcrumb">
        <button
          ref={menuButton}
          className="mobile-menu"
          aria-label="打开导航"
          onClick={() => setMobile(true)}
        >
          <Menu size={20} />
        </button>
        {settingsGroup ? <Settings2 size={16}/> : <Folder size={16} />}
        <span>
          {settingsGroup ? "设置" : view === "rooms"
            ? "多 Core"
            : view === "cores"
              ? "主机管理"
              : state.spaces.find(
                  (space) =>
                    space.id ===
                    (selected?.space_id || state.navSpace || "local"),
                )?.title || "本地空间"}
        </span>
        <ChevronRight size={13} />
        <strong role={view==="cores"?"heading":undefined} aria-level={view==="cores"?1:undefined}>
          {view === "rooms"
            ? "讨论室"
            : view === "cores"
              ? "多 Core"
              : view === "settings"
                ? settingsGroup
                : selected?.title || "新对话"}
        </strong>
      </div>
      <div className="header-actions">
        {tools}
        {remote && (
          <button
            aria-label="退出登录"
            onClick={async () => {
              if (hasPendingWork() && !window.confirm("退出会清空未保存的草稿和密钥，确认退出？")) return;
              try {
                await api("public/logout", {});
                setCSRF("");
                clearDrafts();
                resetRuntime();
                setAuthenticated(false);
              } catch (error) {
                report(error);
              }
            }}
          >
            退出
          </button>
        )}
        {selected && view === "chat" && <ConversationMenu chat={selected} />}
        {view !== "rooms" && (
          <button
            aria-label="刷新记录"
            title="刷新记录"
            onClick={() =>
              Promise.all([loadNavigation(), loadSnapshot()]).catch(report)
            }
          >
            <RefreshCw size={16} />
          </button>
        )}
      </div>
    </header>
  );
  if (!authenticated && sessionCheck !== "ready")
    return <main className="grid min-h-dvh place-content-center gap-3" role="status">
      {sessionCheck==="checking" ? "正在检查登录状态…" :
        <><p>暂时无法确认登录状态。</p><button onClick={()=>setSessionCheck("checking")}>重新检查</button></>}
    </main>;
  if (!authenticated)
    return (
      <LoginPage
        light={light}
        onToggleTheme={() => setTheme(light ? "dark" : "light")}
        username={username}
        onUsernameChange={setUsername}
        password={password}
        onPasswordChange={setPassword}
        error={loginError}
        busy={loggingIn}
        onSubmit={submitLogin}
      />
    );
  return (
    <div
      className={`app ${view === "settings" ? "app-settings" : ""}`}
      style={
        {
          "--sidebar-width": side + "px",
          "--reading-width": reading + "px",
          "--composer-max": composerMax + "px",
        } as CSSProperties
      }
    >
      <a className="skip-link" href="#workspace-content" data-internal>
        跳到主内容
      </a>
      {remote && <Reauthenticate />}
      <aside className="sidebar">{nav}</aside>
      <div className="sidebar-divider">
        <Divider
          axis="x"
          label="调整侧栏宽度"
          value={side}
          min={208}
          max={380}
          reset={232}
          onChange={setSide}
        />
      </div>
      <Dialog open={mobile} onOpenChange={setMobile}>
        <DialogContent
          className="mobile-navigation"
          onCloseAutoFocus={(event) => {
            event.preventDefault();
            menuButton.current?.focus();
          }}
        >
          <DialogHeader className="sr-only">
            <DialogTitle>会话导航</DialogTitle>
            <DialogDescription>切换对话和设置</DialogDescription>
          </DialogHeader>
          {nav}
        </DialogContent>
      </Dialog>
      <main className="workspace" id="workspace-content" tabIndex={-1}>
        {view !== "settings" &&
          (view !== "chat" || state.retired) &&
          workspaceHeader()}
        {state.refreshRequired && (
          <div className="update-notice">
            服务端已更新，请保存草稿后刷新页面。
            <button
              onClick={() => {
                if (
                  window.confirm(
                    "Provider 秘密草稿刷新后会丢失。确认已保存或放弃这些草稿后刷新？",
                  )
                )
                  location.reload();
              }}
            >
              刷新页面
            </button>
          </div>
        )}
        {state.error && (
          <div className="app-error" role="alert">
            <span>{state.error}</span>
            <button
              aria-label="关闭错误提示"
              onClick={() => update({ error: "" })}
            >
              <X size={16} />
            </button>
          </div>
        )}
        {view === "rooms" ? (
          <Suspense fallback={<p className="loading-label">正在打开讨论室…</p>}>
            <DiscussionPage onManage={(next) => route("cores", next)} openChat={openChat}/>
          </Suspense>
        ) : view === "cores" ? (
          <Suspense
            fallback={<p className="loading-label">正在打开多 Core…</p>}
          >
            <CorePage
              onRoom={() => route("rooms", "")}
              section={section}
              onSection={(next) => route("cores", next)}
              onChat={() =>
                void loadEnvironment()
                  .then(() => openChat(state.selected))
                  .catch(report)
              }
            />
          </Suspense>
        ) : view === "settings" ? (
          <Suspense fallback={<p className="loading-label">正在读取设置…</p>}>
            <SettingsPage
              section={section}
              onSection={(next) => {
                if (!["spaces", "space-content"].includes(next))
                  setManagementSelected("");
                route(
                  "settings",
                  next,
                  state.selected,
                  ["spaces", "space-content"].includes(next)
                    ? managementSpace
                    : "",
                );
              }}
              header={(group)=>workspaceHeader(undefined,group)}
              light={light}
              space={managementSpace}
              initialSelected={managementSelected}
              onOpenChat={(id) => void openChat(id).catch(report)}
              onCoreRequests={() => route("cores", "requests")}
              onReturnChat={() => void openChat(state.selected).catch(report)}
              preferences={{
                theme,
                sidebar: side,
                reading,
                composer: composerMax,
              }}
              onPreferences={setPreferences}
            />
          </Suspense>
        ) : state.retired ? (
          <section className="management-page">
            <h1>该会话已移到回收站或永久删除</h1>
            <p>
              已停止向它发送消息。可以从回收站查看或恢复，必要执行记录仍可核验。
            </p>
            {messageDraft(state.selected) && (
              <label>
                本窗口未发送的文字（可复制）
                <textarea readOnly value={messageDraft(state.selected)} />
              </label>
            )}
            <Button
              onClick={() => {
                setManagementSpace("");
                route("trash", section, state.selected, "");
              }}
            >
              打开回收站
            </Button>
            <Button variant="outline" onClick={() => void openChat("")}>
              新对话
            </Button>
          </section>
        ) : (
          <ConversationPage
            header={workspaceHeader}
            reading={reading}
            onReading={setReading}
            composerMax={composerMax}
            onComposerMax={setComposerMax}
            onOpenChat={openChat}
            onOpenModelSettings={() => route("settings", "providers")}
            onOpenSettings={(section) => route("settings", section)}
            onViewCommand={(text) => {
              const next = viewCommand(text, {
                theme,
                sidebar: side,
                reading,
                composer: composerMax,
              });
              if (!next) return false;
              setPreferences(next);
              notify("当前窗口外观已保存，其他客户端不变。");
              return true;
            }}
          />
        )}
        {state.notice && (
          <div className="toast" role="status">
            {state.notice}
          </div>
        )}
      </main>
    </div>
  );
}
