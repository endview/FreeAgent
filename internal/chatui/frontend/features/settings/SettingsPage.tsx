import { useEffect, useRef, useState, type ReactNode } from "react";
import {
  ArrowLeft,
  ChevronDown,
  Moon,
  Search,
  Sun,
  X,
  ShieldCheck,
} from "lucide-react";
import Providers from "./Providers";
import SearchSettings from "./SearchSettings";
import RuntimeSettings from "./RuntimeSettings";
import {
  MCPSettings,
  SkillSettings,
  ExtensionSettings,
} from "./CapabilitySettings";
import CommandSessions from "./CommandSessions";
import PublicSettings from "./PublicSettings";
import ChannelSettings from "./ChannelSettings";
import SpacesSettings from "./SpacesSettings";
import MemorySettings from "./MemorySettings";
import AttachmentSettings from "./AttachmentSettings";
import DataSettings from "./DataSettings";
import GeneralSettings from "./GeneralSettings";
import AdvancedSettings from "./AdvancedSettings";
import DeliverySettings from "./DeliverySettings";
import ManagementPage from "@/features/conversations/Management";
import { settingsGroups as groups } from "./navigation";
import { MemberPanel } from "../conversations/MemberPanel";
import { remote } from "@/lib/api/client";
import { Boxes } from "lucide-react";
import type { ViewPreferences } from "@/lib/platform";
const scopeLabels: Record<string, string> = {
  general: "当前客户端",
  permissions: "Core 权限上限",
  context: "后续请求",
  tools: "全局工具",
  files: "全局范围",
  trash: "保留 7 天",
  sessions: "当前 Core",
};
const keywords: Record<string, string> = {
  general: "主题 深色 浅色 外观 宽度 布局 工作区",
  providers: "provider api key 密钥 连接 思考 token 模型",
  context: "压缩 摘要 token 长度 上限 预算 恢复",
  permissions: "full 授权 沙箱",
  commands: "command_run 沙箱 宿主机 超时 输出",
  files: "路径 白名单 工作区",
  tools: "网络 搜索 开关",
  extensions: "affectweave 人物 插件",
  public: "公网安全 登录 密码 cookie ip 黑名单 白名单 https 网络与访问",
  channels: "telegram tg lark qq bot 微信 weixin clawbot",
  search: "联网 搜索 search fetch tavily brave deepseek 网页 来源",
  data: "postgresql pg 备份 恢复",
  memory: "记忆 固定 上下文",
  delivery: "主动 跟进 发送",
  "space-content": "空间 会话 分类 移动 分组 文件夹 附件 空间设置 授权",
  trash: "回收站 删除 恢复 清空 7 天",
  retained: "保留 执行 证据 未决 结果未知 unknown 投递",
};
export default function SettingsPage({
  section,
  onSection,
  preferences,
  onPreferences,
  header,
  light,
  space,
  initialSelected,
  onOpenChat,
  onCoreRequests,
  onCluster,openMemberChat,
  onReturnChat,
}: {
  section: string;
  onSection: (section: string) => void;
  preferences: ViewPreferences;
  onPreferences: (value: ViewPreferences) => void;
  header: (group: string) => ReactNode;
  light: boolean;
  space: string;
  initialSelected: string;
  onOpenChat: (id: string) => void;
  onCoreRequests: () => void;
  onCluster:()=>void;
  openMemberChat:(id:string)=>Promise<void>;
  onReturnChat: () => void;
}) {
  // The old spaces URL remains a direct link to its existing settings form.
  const activeSection = section === "spaces" ? "space-content" : section;
  const activeGroup = groups.find((group) =>
    group.entries.some((entry) => entry.id === activeSection),
  );
  const [expanded, setExpanded] = useState(
    () => new Set(activeGroup ? [activeGroup.id] : []),
  );
  const [detail, setDetail] = useState(
    () =>
      new URLSearchParams(location.search).has("section") ||
      ["manage", "trash", "retained"].includes(
        new URLSearchParams(location.search).get("view") || "",
      ),
  );
  const [query, setQuery] = useState("");
  const content = useRef<HTMLElement>(null);
  const heading = useRef<HTMLHeadingElement>(null);
  const navigation = useRef<HTMLElement>(null);
  useEffect(() => {
    const pop = () => {
      const params = new URLSearchParams(location.search);
      setDetail(
        params.has("section") ||
          ["manage", "trash", "retained"].includes(params.get("view") || ""),
      );
    };
    window.addEventListener("popstate", pop);
    return () => window.removeEventListener("popstate", pop);
  }, []);
  useEffect(() => {
    content.current?.scrollTo({ top: 0 });
  }, [section]);
  useEffect(() => {
    if (activeGroup) setExpanded((old) => new Set([...old, activeGroup.id]));
  }, [activeGroup, section]);
  const scope = scopeLabels[activeSection];
  const visibleGroups = groups
    .map((group) => ({
      ...group,
      entries: group.entries.filter(({ id, name }) =>
        `${group.title} ${name} ${keywords[id] || ""}`
          .toLowerCase()
          .includes(query.trim().toLowerCase()),
      ),
    }))
    .filter((group) => group.entries.length);
  const currentEntry = groups
    .flatMap((item) => item.entries)
    .find((entry) => entry.id === activeSection);
  const title = currentEntry?.name || "设置";
  const Icon = currentEntry?.icon || ShieldCheck;
  return (
    <div className={`settings-layout ${detail ? "mobile-detail-active" : ""}`}>
      <nav className="settings-nav" aria-label="设置分类" ref={navigation}>
        <div className="settings-nav-heading">
          <div className="brand">
            <div className="brand-symbol" aria-hidden="true">
              <span />
              <span />
              <span />
            </div>
            <strong>FreeAgent</strong>
          </div>
          <button
            className="settings-nav-return"
            onClick={onReturnChat}
            title="返回对话"
            aria-label="返回对话"
          >
            <ArrowLeft size={16} aria-hidden="true" />
            <span>返回对话</span>
          </button>
        </div>
        <div className="settings-search">
          <Search size={15} aria-hidden="true" />
          <input
            aria-label="查找设置"
            placeholder="查找设置…"
            value={query}
            onChange={(event) => setQuery(event.target.value)}
          />
          {query && (
            <button
              type="button"
              aria-label="清除设置搜索"
              onClick={() => setQuery("")}
            >
              <X size={15} aria-hidden="true" />
            </button>
          )}
        </div>
        <div className="settings-nav-groups">
          {visibleGroups.map((group) => {
            const open = !!query.trim() || expanded.has(group.id);
            return (
              <section key={group.id} className="settings-nav-group">
                <h2>
                  <button
                    className="settings-group-toggle"
                    aria-expanded={open}
                    aria-controls={`settings-group-${group.id}`}
                    onClick={() =>
                      setExpanded((old) => {
                        const next = new Set(old);
                        if (next.has(group.id)) next.delete(group.id);
                        else next.add(group.id);
                        return next;
                      })
                    }
                  >
                    <span>{group.title}</span>
                    <ChevronDown
                      size={14}
                      aria-hidden="true"
                      className="settings-group-chevron"
                    />
                  </button>
                </h2>
                <div
                  id={`settings-group-${group.id}`}
                  className="settings-group-items"
                  hidden={!open}
                >
                  {group.entries.map(({ id, name, icon: Icon }) => (
                    <button
                      key={id}
                      className={`settings-nav-item ${activeSection === id ? "selected" : ""}`}
                      aria-current={activeSection === id ? "page" : undefined}
                      aria-controls="settings-detail"
                      onClick={() => {
                        onSection(id);
                        setDetail(true);
                        requestAnimationFrame(() =>
                          heading.current?.focus({ preventScroll: true }),
                        );
                      }}
                    >
                      <Icon size={17} aria-hidden="true" />
                      <span>{name}</span>
                    </button>
                  ))}
                </div>
              </section>
            );
          })}
          {!remote && "管理成员".includes(query.trim()) && <div className="settings-group-items"><MemberPanel chat="" openChat={openMemberChat} settings/></div>}
          {"集群 多 Core 协作邮箱 配对".toLowerCase().includes(query.trim().toLowerCase()) && <button type="button" className="settings-nav-item" onClick={onCluster}><Boxes size={17}/><span>集群</span></button>}
          {!visibleGroups.length && !"管理成员 集群 多 Core 协作邮箱 配对".toLowerCase().includes(query.trim().toLowerCase()) && (
            <p className="form-hint">没有匹配的设置。</p>
          )}
        </div>
        <div className="settings-nav-footer">
          <span>外观</span>
          <button
            aria-label="切换主题"
            title={light ? "切换至深色" : "切换至浅色"}
            onClick={() =>
              onPreferences({
                ...preferences,
                theme: light ? "dark" : "light",
              })
            }
          >
            {light ? <Moon size={16} /> : <Sun size={16} />}
          </button>
        </div>
      </nav>
      <div className="settings-main">
        {header(activeGroup?.title || "设置")}
        <section
          id="settings-detail"
          className="settings-detail"
          ref={content}
          aria-label={title}
        >
          <div className="settings-content" data-section={section}>
            <button
              className="settings-back"
              onClick={() => {
                setDetail(false);
                const url = new URL(location.href);
                url.searchParams.delete("section");
                history.pushState({}, "", url);
                requestAnimationFrame(() =>
                  navigation.current
                    ?.querySelector<HTMLButtonElement>("[aria-current]")
                    ?.focus(),
                );
              }}
            >
              <ArrowLeft size={14} aria-hidden="true" />
              返回设置列表
            </button>
            <div className="settings-heading">
              <Icon size={20} aria-hidden="true" />
              <h1 ref={heading} tabIndex={-1}>
                {title}
              </h1>
              {scope && <span className="scope-label">{scope}</span>}
            </div>
            {section === "retained" && (
              <p className="settings-intro">仅供核验，不能恢复为会话。</p>
            )}
            {section === "advanced" ? (
              <AdvancedSettings />
            ) : section === "general" ? (
              <GeneralSettings value={preferences} onChange={onPreferences} />
            ) : activeSection === "space-content" ? (
              <>
                <nav className="settings-space-tabs" aria-label="空间内容页面">
                  <button
                    aria-current={section !== "spaces" ? "page" : undefined}
                    onClick={() => onSection("space-content")}
                  >
                    会话列表
                  </button>
                  <button
                    aria-current={section === "spaces" ? "page" : undefined}
                    onClick={() => onSection("spaces")}
                  >
                    空间设置
                  </button>
                </nav>
                {section === "spaces" ? (
                  <SpacesSettings />
                ) : (
                  <ManagementPage
                    embedded
                    view="manage"
                    space={space}
                    initialSelected={initialSelected}
                    onOpenChat={onOpenChat}
                  />
                )}
              </>
            ) : section === "trash" || section === "retained" ? (
              <ManagementPage
                key={section}
                embedded
                view={section}
                space={space}
                onOpenChat={onOpenChat}
              />
            ) : section === "search" ? (
              <SearchSettings onManage={onSection} />
            ) : section === "channels" ? (
              <ChannelSettings onOpenChat={onOpenChat} />
            ) : section === "delivery" ? (
              <DeliverySettings />
            ) : section === "public" ? (
              <PublicSettings onCoreRequests={onCoreRequests} />
            ) : section === "memory" ? (
              <MemorySettings />
            ) : section === "attachments" ? (
              <AttachmentSettings />
            ) : section === "data" || section === "diagnosis" ? (
              <DataSettings key={section} diagnosis={section === "diagnosis"} />
            ) : section === "providers" ? (
              <Providers onUseModel={onReturnChat} />
            ) : section === "mcp" ? (
              <MCPSettings />
            ) : section === "skills" ? (
              <SkillSettings />
            ) : section === "extensions" ? (
              <ExtensionSettings />
            ) : section === "sessions" ? (
              <CommandSessions />
            ) : [
                "permissions",
                "files",
                "commands",
                "tools",
                "context",
              ].includes(section) ? (
              <RuntimeSettings key={section} section={section} />
            ) : (
              <p className="inline-error">未找到此设置页，请从左侧选择。</p>
            )}
          </div>
        </section>
      </div>
    </div>
  );
}
