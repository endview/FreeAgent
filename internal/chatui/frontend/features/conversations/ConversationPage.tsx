import {
  memo,
  useCallback,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from "react";
import {
  ArrowDown,
  ArrowUp,
  ChevronRight,
  Clock3,
  FileText,
  History,
  Download,
  Workflow,
  LoaderCircle,
  Paperclip,
  PanelRight,
  Square,
  Globe,
  FolderOpen,
  ShieldCheck,
  Activity,
  Cpu,
  Wrench,
  ArrowUpRight,
  CircleCheck,
  X,
} from "lucide-react";
import { api, APIError, upload, remote } from "@/lib/api/client";
import type {
  Attachment,
  CapabilitySelection,
  ChatSnapshot,
  Confirmation,
  Conversation,
  Permission,
  SpacePermission,
  Stream,
  Turn,
  ReasoningCapabilities,
} from "@/lib/api/types";
import {
  current,
  loadEnvironment,
  loadNavigation,
  loadSnapshot,
  notify,
  report,
  useRuntime,
} from "@/lib/store/runtime";
import {
  attachmentDraft,
  saveAttachmentDraft,
  messageDraft,
  saveMessageDraft,
  pendingSend,
  savePendingSend,
  consumeSentDraft,
  branchRequestKey,
  clearBranchRequest,
  type PendingSend,
} from "@/lib/drafts";
import { useActionDialog } from "@/components/ActionDialog";
import { Button } from "@/components/ui/button";
import { Choice } from "@/components/Choice";
import {
  ReasoningChoice,
  reasoningSelection,
} from "@/components/ReasoningChoice";
import { Divider } from "@/components/Divider";
import {
  Dialog,
  DialogContent,
  DialogTitle,
  DialogDescription,
  DialogHeader,
} from "@/components/ui/dialog";
import { ContextPanel } from "./ContextPanel";
import { contextStopReason } from "../../lib/presentation/context.mjs";
import { DeliveryPanel } from "./DeliveryPanel";
import { UnresolvedPanel } from "./UnresolvedPanel";
import { SourceAnalysis } from "./SourceAnalysis";
import { MailboxPanel } from "./MailboxPanel";
import { RoomEditor } from "../instances/LocalDiscussions";
import { MemberPanel } from "./MemberPanel";
import { useMentions,MentionProgress,suggestMentions } from "./Mentions";
import { mentionQuote, saveMentionQuote, mentionTags,type MentionTag } from "@/lib/drafts";
import { StickerPanel } from "./StickerPanel";
import { Capabilities } from "./Capabilities";
import { SlashCommands, type SlashEntry } from "./SlashCommands";
import {
  commandQuery,
  commandNeedsInput,
  commandInputDefaults,
} from "../../lib/presentation/commands.mjs";
import { ApprovalView } from "@/components/ApprovalView";
import { ChatMessage } from "@/features/messages/ChatMessage";
import { Message } from "@/features/messages/Message";
import { ArtifactView, type Artifact, type OpenArtifact } from "./ArtifactView";
import { downloadAttachment } from "@/lib/api/download";
import { ExecutionChain } from "./ExecutionChain";
import { TurnOverview, permissionLabels } from "./TurnOverview";
import { FullAccessDialog, reviewAccess, type AccessReview } from "./FullAccessDialog";
import {
  activityState,
  activityLabels,
  activityTitle,
  turnMetrics,
} from "@/lib/presentation/activity.mjs";

interface PendingInput {
  ticket?: {enqueued: string; deadline:string;priority:number;sequence:number};
  capabilities?: CapabilitySelection;
  attachments?: Attachment[];
  reasoning?: ReasoningCapabilities["default"];
  model_id?: string;
  key: string;
  action: string;
  status: string;
  prompt?: string;
  target_run?: string;
}
interface Inputs {
  entries: PendingInput[];
  paused: boolean;
}
function QueueTime({ticket}:{ticket:NonNullable<PendingInput["ticket"]>}){
  const [now,setNow]=useState(()=>Date.now());
  useEffect(()=>{
    const timer=window.setInterval(()=>setNow(Date.now()),15000);
    return ()=>window.clearInterval(timer);
  },[]);
  const minutes=Math.max(0,Math.floor((now-Date.parse(ticket.enqueued))/60000));
  const priority=Math.max(0,ticket.priority-Math.floor(minutes/5));
  return <small>{["交互","普通","后台"][priority]} · 已等待 {minutes} 分钟 · {new Date(ticket.deadline).toLocaleTimeString([], {hour:"2-digit",minute:"2-digit"})} 到期</small>;
}
const emptyStreams: Stream[] = [];
const scrollPositions = new Map<string, number>();
const statusLabels: Record<string, string> = {
  generating: "运行中",
  awaiting_approval: "等待确认",
  completed: "已完成",
  unknown: "结果未知",
  stopped: "已停止",
  failed: "失败",
  limited: "本轮已结算",
  needs_attention: "需要处理",
};

function ApprovalCard({
  turn,
  chat,
  onDone,
}: {
  turn: Turn;
  chat: string;
  onDone: () => void;
}) {
  const [preview, setPreview] = useState<Confirmation | null>(
    turn.confirmation || null,
  );
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [code, setCode] = useState("");
  const [previewRetry, setPreviewRetry] = useState(0);
  const [previewLoading, setPreviewLoading] = useState(true);
  useEffect(() => {
    let disposed = false;
    setPreview(turn.confirmation || null);
    setError("");
    setCode("");
    setPreviewLoading(true);
    api<Confirmation>(
      `chats/${chat}/preview?run_id=${encodeURIComponent(turn.key)}`,
      {},
    )
      .then(async (value) => {
        if (disposed) return;
        if (value.run_id !== turn.key)
          throw new Error("审批目标已变化，请刷新当前任务。");
        setPreview(value);
        if (value.control_operation_id) {
          const confirmation = await api<{
            code: string;
            operation_id: string;
          }>(
            `control/confirmation?operation_id=${encodeURIComponent(value.control_operation_id)}&conversation_id=${encodeURIComponent(chat)}`,
          );
          if (
            !disposed &&
            confirmation.operation_id === value.control_operation_id
          )
            setCode(confirmation.code);
        }
      })
      .catch((error) => {
        if (!disposed) {
          setPreview(null);
          setCode("");
          setError(error.message);
        }
      })
      .finally(() => {
        if (!disposed) setPreviewLoading(false);
      });
    return () => {
      disposed = true;
    };
  }, [chat, turn.key, turn.confirmation?.digest, previewRetry]);
  async function decide(approved: boolean) {
    if (!preview) return;
    setBusy(true);
    setError("");
    try {
      await api(
        `chats/${chat}/confirm?run_id=${encodeURIComponent(turn.key)}`,
        {
          confirmation: preview,
          approved,
          ...(code ? { code } : {}),
        },
      );
      onDone();
    } catch (error) {
      setError(
        error instanceof Error ? error.message : "确认未完成，请刷新预览。",
      );
    } finally {
      setBusy(false);
    }
  }
  async function endTask() {
    if (!window.confirm("结束当前任务并保留已有作用和 UNKNOWN 记录？")) return;
    setBusy(true);
    try {
      await api(`chats/${chat}/end?run_id=${encodeURIComponent(turn.key)}`, {
        acknowledge: true,
      });
      onDone();
    } catch (error) {
      setError((error as Error).message);
    } finally {
      setBusy(false);
    }
  }
  return (
    <ApprovalView
      preview={preview}
      busy={busy || previewLoading}
      error={error}
      ready={!error && (!preview?.control_operation_id || Boolean(code))}
      onDecide={(approved) => void decide(approved)}
      onRetry={() => setPreviewRetry((value) => value + 1)}
      onEnd={turn.can_end ? () => void endTask() : undefined}
    />
  );
}

const TurnView = memo(function TurnView({
  turn,
  chat,
  onRefresh,
  streams,
  onRestart,
  onMember,
  onContext,
  onInspect,
  onChain,
  onArtifact,
}: {
  turn: Turn;
  chat: string;
  onRefresh: () => void;
  streams: Stream[];
  onRestart: (message: string, mode: string) => void;
  onMember:(message:Turn["messages"][number],repeat:boolean)=>void;
  onContext: () => void;
  onInspect: () => void;
  onChain: () => void;
  onArtifact: OpenArtifact;
}) {
  const [busy, setBusy] = useState(false);
  const state = statusLabels[turn.state] || "需要处理";
  const metrics = useMemo(() => turnMetrics(turn), [turn]);
  const last = turn.activity.at(-1);
  const unresolved = turn.activity.filter(
    (a) => a.status === "unknown" && !a.replacement && !a.resolution,
  );
  const modelOnly = unresolved.length > 0 && unresolved.every((a) => a.kind === "model");
  const focus =
    turn.state === "generating" || turn.state === "awaiting_approval"
      ? last
      : metrics.lastTool;
  async function action(name: string, body: unknown = {}) {
    setBusy(true);
    try {
      await api(
        `chats/${chat}/${name}?run_id=${encodeURIComponent(turn.key)}`,
        body,
      );
      onRefresh();
    } catch (error) {
      report(error);
    } finally {
      setBusy(false);
    }
  }
  return (
    <section className={`turn state-${turn.state}`} data-run={turn.key}>
      {turn.trigger && (
        <p className="form-hint">
          主动对话评估 · {turn.trigger.extension_id} · {turn.reason || state}
        </p>
      )}
      {turn.messages.map((message) => (
        <ChatMessage
          key={message.key}
          message={message}
          chat={chat}
          model={
            message.model_name ||
            message.model_id ||
            (turn.model_name || turn.model_id
              ? `${turn.model_name || turn.model_id}（本轮配置）`
              : "型号未记录")
          }
          onInspect={onInspect}
          onArtifact={onArtifact}
          run={turn.key}
          onRestart={onRestart}
          onMember={onMember}
        />
      ))}
      {turn.mention && <MentionProgress chat={chat} turn={turn} refresh={onRefresh}/>}
      {turn.activity.length > 0 && (
        <div className="tool-group">
          <button
            className="tool-summary"
            onClick={onChain}
            title="查看完整执行链条"
          >
            <span className="run-ledger-state">
              {turn.state === "completed" && !metrics.waiting ? (
                <CircleCheck size={15} />
              ) : (
                <Activity size={15} />
              )}
              {metrics.waiting ? `待处理 ${metrics.waiting}` : state}
            </span>
            <span className="sr-only">本轮执行记录</span>
            {focus && (
              <span className="run-focus">
                {activityTitle(focus)} ·{" "}
                {activityLabels[activityState(focus, turn.state)]}
              </span>
            )}
            <span className="run-ledger-metrics">
              {metrics.partial && <span>已加载</span>}
              <span>
                <Cpu size={13} />
                模型 {metrics.models}
              </span>
              <span>
                <Wrench size={13} />
                工具 {metrics.tools}
              </span>
              {metrics.total !== undefined && (
                <span>{metrics.total.toLocaleString()} tokens</span>
              )}
              <time>{(turn.elapsed_ms / 1000).toFixed(1)} 秒</time>
              <ChevronRight size={14} />
            </span>
          </button>
        </div>
      )}
      {Array.isArray(turn.sources) && turn.sources.length > 0 && (
        <details className="run-evidence">
          <summary>来源与上下文（{turn.sources.length}）</summary>
          <ul>
            {turn.sources.map((source, index) => (
              <li key={index}>
                {source.title || source.scope?.owner || "显式上下文"} ·{" "}
                {source.scope?.kind} · {source.state || ""}
                {source.revision ? ` · 版本 ${source.revision}` : ""}
              </li>
            ))}
          </ul>
        </details>
      )}
      {turn.state !== "generating" && turn.state !== "awaiting_approval" && (
        <SourceAnalysis chat={chat} turn={turn} />
      )}
      {streams.map((stream) => (
        <article className="assistant-message" key={stream.attempt}>
          <div className="assistant-label">
            <div className="small-mark" aria-hidden="true">
              <i />
              <i />
              <i />
            </div>
            <strong>FreeAgent</strong>
            <button className="turn-model" onClick={onInspect}>
              {turn.activity.find((item) => item.key === stream.attempt)
                ?.model_name ||
                turn.activity.find((item) => item.key === stream.attempt)
                  ?.name ||
                turn.model_name ||
                turn.model_id ||
                "型号未记录"}
              <ChevronRight size={12} />
            </button>
            <span>生成中</span>
          </div>
          <Message text={stream.raw} streaming={!stream.interrupted} />
          {stream.interrupted && (
            <p className="inline-warning">
              输出已中断，保留已有片段；最终状态以运行记录为准。
            </p>
          )}
        </article>
      ))}
      {turn.attachments?.map((ref: Attachment) => (
        <span key={ref.id} className="file-actions">
          <button
            className="attachment-chip"
            onClick={() => onArtifact({ chat, run: turn.key, file: ref })}
          >
            <FileText size={14} />
            {ref.name}
          </button>
          <button
            aria-label={"下载 " + ref.name}
            title="下载附件"
            onClick={() => downloadAttachment(chat, ref).catch(report)}
          >
            <Download size={14} />
          </button>
        </span>
      ))}
      {turn.messages_has_earlier && (
        <p className="form-hint">
          本轮较早消息保留在原始记录，可通过 CLI /history 按页查看。
        </p>
      )}
      {turn.activity_has_earlier && (
        <p className="form-hint">更早记录保留在完整执行链条中，可按页读取。</p>
      )}
      {turn.evidence && Object.keys(turn.evidence).length > 0 && (
        <details className="run-evidence">
          <summary>查看执行证据</summary>
          <pre>{JSON.stringify(turn.evidence, null, 2)}</pre>
        </details>
      )}
      {turn.state === "awaiting_approval" && (
        <ApprovalCard turn={turn} chat={chat} onDone={onRefresh} />
      )}
      {!["completed", "generating", "awaiting_approval"].includes(
        turn.state,
      ) && (
        <div
          className={`state-notice ${turn.state === "unknown" ? "unknown" : turn.state === "failed" ? "failure" : ""}`}
        >
          <div>
            <strong>{state}</strong>
            {turn.reason && (
              <p>{contextStopReason(turn.reason_code, turn.reason)}</p>
            )}
            {turn.state === "unknown" && (
              <p>
                {modelOnly
                  ? "本地已停止等待。模型服务尚未确认结果，可能已计费。"
                  : `请核对${unresolved.map((a) => a.name || a.kind).join("、") || "原操作"}的实际结果。不会自动重试。`}
                {turn.ended ? "本轮已结束，未决记录已保留。" : ""}
              </p>
            )}
            <div className="run-actions">
              {turn.state === "limited" && (
                <Button variant="outline" onClick={onContext}>
                  调整上下文与压缩
                </Button>
              )}
              {turn.can_continue && (
                <Button
                  variant="outline"
                  disabled={busy}
                  onClick={() => action("continue")}
                >
                  继续
                </Button>
              )}
              {turn.can_end && (
                <Button
                  variant="ghost"
                  disabled={busy}
                  onClick={() => {
                    if (
                      window.confirm(
                        "结束本轮并解除本地占用？未确认的结果会保留，已执行的操作不会撤销，也不会自动重发。",
                      )
                    )
                      void action("end", { acknowledge: true });
                  }}
                >
                  结束任务
                </Button>
              )}
              <Button variant="ghost" onClick={onRefresh}>
                刷新记录
              </Button>
            </div>
          </div>
        </div>
      )}
    </section>
  );
});

export default function ConversationPage({
  header,
  reading,
  onReading,
  composerMax,
  onComposerMax,
  onOpenChat,
  onOpenModelSettings,
  onOpenSettings,
  onViewCommand,
}: {
  header: (tools: ReactNode) => ReactNode;
  reading: number;
  onReading: (width: number) => void;
  composerMax: number;
  onComposerMax: (height: number) => void;
  onOpenChat: (id: string) => Promise<void>;
  onOpenModelSettings?: () => void;
  onOpenSettings: (section: string) => void;
  onViewCommand?: (text: string) => boolean;
}) {
  const state = useRuntime();
  const [overviewVisible, setOverviewVisible] = useState(true);
  const [wideOverview, setWideOverview] = useState(
    () => matchMedia("(min-width:1180px)").matches,
  );
  useEffect(() => {
    const media = matchMedia("(min-width:1180px)");
    const update = () => {
      setWideOverview(media.matches);
      if (media.matches) setOverviewMobile(false);
    };
    media.addEventListener("change", update);
    return () => media.removeEventListener("change", update);
  }, []);
  const [overviewMobile, setOverviewMobile] = useState(false);
  const [inspectedRun, setInspectedRun] = useState("");
  const [chainRun, setChainRun] = useState("");
  const [graph, setGraph] = useState(false);
  const [opened, setOpened] = useState<Artifact | null>(null);
  const artifact = opened?.chat === state.selected ? opened : null;
  const origin = useRef<HTMLElement | null>(null);
  const showArtifact = useCallback<OpenArtifact>((item) => {
    origin.current = document.activeElement as HTMLElement;
    setOpened(item);
  }, []);
  function closeArtifact() {
    setOpened(null);
    requestAnimationFrame(() => origin.current?.focus({ preventScroll: true }));
  }
  const [chainFocus, setChainFocus] = useState("");
  const [draft, setDraft] = useState(messageDraft(state.selected));
  const earlyDraft = useRef<{ chat: string; text: string } | null>(null);
  const [model, setModel] = useState("");
  const [modelDirty, setModelDirty] = useState(false);
  const [reasoning, setReasoning] = useState("inherit");
  const [turnSettings, setTurnSettings] =
    useState<CapabilitySelection["extension_settings"]>();
  useEffect(() => setReasoning("inherit"), [model, state.selected]);
  const draftSpace = state.navSpace || "local";
  const spacePermission =
    state.spaces.find(({ id }) => id === draftSpace)?.permission || "none";
  const selectedPermission =
    state.snapshot?.view.permission.mode ??
    (state.selected ? "none" : spacePermission);
  const permissionOrder: Permission[] = ["none", "ask", "workspace", "full"];
  const remoteLimit = state.environment?.remote_max_permission;
  const limitName =
    state.environment?.web_entrance === "local_password" ? "本机上限" : "公网上限";
  const coreLimit = state.environment?.core_max_permission || "ask";
  const effectiveMode = (mode: SpacePermission) =>
    permissionOrder[Math.min(
      permissionOrder.indexOf(mode === "inherit" ? coreLimit : mode),
      permissionOrder.indexOf(coreLimit),
      permissionOrder.indexOf(remoteLimit || "full"),
    )] ?? "none";
  const permission = effectiveMode(selectedPermission);
  const [review, setReview] = useState<{ data: AccessReview; title: string } | null>(null);
  const [mutating, setMutating] = useState(false);
  const [attachments, setAttachments] = useState<Attachment[]>(() =>
    attachmentDraft(state.selected),
  );
  const [inputs, setInputs] = useState<Inputs>({ entries: [], paused: false });
  const [earlier, setEarlier] = useState<Turn[]>([]);
  const [following, setFollowing] = useState(true);
  const reader = useRef<HTMLDivElement>(null);
  const textarea = useRef<HTMLTextAreaElement>(null);
  const mentions=useMentions(state.selected,draft,textarea,changeDraft);
  const [temporary,setTemporary]=useState(false);
  const [,refreshTags]=useState(0);
  const [quote,setQuote]=useState(mentionQuote(state.selected))
  const memberAction=useCallback(async(message:Turn["messages"][number],repeat:boolean)=>{
    const source=message.member_reply
    if(!source)return
    const chat=state.selected
    if(messageDraft(chat).trim()){notify("请先发送或清空当前草稿");return}
    if(!repeat){
      const selected={key:message.key,name:source.name,raw:message.raw.slice(0,180)}
      saveMentionQuote(chat,selected)
      setQuote(selected)
      changeDraft("@")
      mentions.trigger(0,1)
      requestAnimationFrame(()=>textarea.current?.focus())
      return
    }
    try{
      const data=await api<{revision:number;members:{name:string;model:string;id:string;reason?:string}[]}>("chats/"+chat+"/mentions",{action:"directory"})
      if(current().selected!==chat || messageDraft(chat).trim())return
      const member=data.members.find(m=>m.id===source.id)
      if(!member||member.reason)throw new Error(member?.reason||"原成员已不可用")
      changeDraft("@"+member.name+" "+source.task,[{...member,start:0,revision:data.revision,redo:message.key}])
      textarea.current?.focus()
    }catch(e){report(e)}
  },[state.selected,mentions.trigger])
  const fileInput = useRef<HTMLInputElement>(null);
  const [delegateChat, setDelegateChat] = useState("");
  const canDelegate = !remote && state.environment?.mailbox_paired &&
    state.selected && state.selected === state.snapshot?.view.conversation.id &&
    !state.snapshot.view.conversation.restricted &&
    state.spaces.some(s=>s.id===state.snapshot?.view.conversation.space_id && s.source==="local");
  useEffect(()=>setDelegateChat(""),[state.selected]);
  const restoredScroll = useRef("");
  const [contextOpen, setContextOpen] = useState(false);
  const [capabilities, setCapabilities] = useState<CapabilitySelection>({});
  const [capabilitySaving, setCapabilitySaving] = useState(false);
  const capabilityRequest = useRef(false);
  useEffect(() => {
    const catalog = state.environment?.capabilities;
    if (!catalog) return;
    const enabled = new Set(
      catalog.extensions.filter((item) => item.enabled).map((item) => item.id),
    );
    setCapabilities((previous) => {
      const extensions = previous.extensions?.filter((id) => enabled.has(id));
      if (extensions?.length === previous.extensions?.length) return previous;
      return {
        ...previous,
        extensions,
        extension_variants: Object.fromEntries(
          Object.entries(previous.extension_variants || {}).filter(([id]) =>
            enabled.has(id),
          ),
        ),
        extension_settings: Object.fromEntries(
          Object.entries(previous.extension_settings || {}).filter(([id]) =>
            enabled.has(id),
          ),
        ),
      };
    });
    setTurnSettings((previous) =>
      previous === undefined
        ? undefined
        : Object.fromEntries(
            Object.entries(previous).filter(([id]) => enabled.has(id)),
          ),
    );
  }, [state.environment?.capabilities]);
  const [earlierCursor, setEarlierCursor] = useState("");
  const [hasEarlier, setHasEarlier] = useState<boolean | null>(null);
  const [loadingEarlier, setLoadingEarlier] = useState(false);
  const latest = state.snapshot?.view.turns.at(-1);
  const pendingCount = inputs.entries.filter(
    (item) => item.status === "pending" && item.action === "queue",
  ).length;
  const needsResolution = latest && !latest.ended &&
    (latest.state === "unknown" || latest.state === "awaiting_approval" || latest.can_end);
  const runBusy = Boolean(
    state.snapshot?.busy || latest?.state === "generating",
  );
  useEffect(() => {
    setInspectedRun("");
    setChainRun("");
    setOpened(null);
    setOverviewMobile(false);
    setEarlier([]);
    setEarlierCursor("");
    setHasEarlier(null);
    setInputs({ entries: [], paused: false });
    setContextOpen(false);
    setCapabilities({});
    setTurnSettings(undefined);
    setQuote(mentionQuote(state.selected));
    setTemporary(false);
    setModel(state.snapshot?.view.model_id || "");
    setModelDirty(false);
  }, [state.selected]);
  useEffect(() => {
    // On reload the URL already selects a chat before its scoped drafts have
    // loaded. Restore once storage is ready, while preserving startup typing.
    if (state.environment && earlyDraft.current) {
      saveMessageDraft(earlyDraft.current.chat, earlyDraft.current.text);
      earlyDraft.current = null;
    }
    setDraft(messageDraft(state.selected));
    setQuote(mentionQuote(state.selected));
    setAttachments(attachmentDraft(state.selected));
  }, [state.selected, state.environment?.environment]);
  useEffect(() => {
    if (state.snapshot && !modelDirty) setModel(state.snapshot.view.model_id);
  }, [state.snapshot?.view.model_id, modelDirty]);
  useEffect(() => {
    if (state.snapshot && !capabilityRequest.current)
      setCapabilities(state.snapshot.view.capabilities || {});
  }, [state.snapshot?.view.capabilities]);
  useEffect(() => {
    if (!state.selected) return;
    let disposed = false;
    api<Inputs>(
      `attach/inputs?conversation_id=${encodeURIComponent(state.selected)}`,
    )
      .then((value) => {
        if (!disposed) setInputs(value);
      })
      .catch(() => {});
    return () => {
      disposed = true;
    };
  }, [state.selected, state.inputRevision]);
  useLayoutEffect(() => {
    if (textarea.current) {
      textarea.current.style.height = "auto";
      textarea.current.style.height =
        Math.min(textarea.current.scrollHeight, composerMax) + "px";
    }
  }, [draft, composerMax]);
  useLayoutEffect(() => {
    const element = reader.current;
    if (!element || !state.snapshot) return;
    if (restoredScroll.current !== state.selected) {
      restoredScroll.current = state.selected;
      const saved = scrollPositions.get(state.selected);
      element.scrollTop = saved ?? element.scrollHeight;
      setFollowing(
        saved === undefined ||
          element.scrollHeight - element.scrollTop - element.clientHeight < 90,
      );
    } else if (following) element.scrollTop = element.scrollHeight;
  }, [state.selected, state.snapshot, following]);
  useEffect(() => {
    const content = reader.current?.querySelector(".reading-column");
    if (!content || !following) return;
    const observer = new ResizeObserver(() => {
      if (reader.current)
        reader.current.scrollTop = reader.current.scrollHeight;
    });
    observer.observe(content);
    return () => observer.disconnect();
  }, [following, state.selected]);
  function changeDraft(value: string,tags:MentionTag[]=[]) {
    if (!state.environment)
      earlyDraft.current = { chat: state.selected, text: value };
    setDraft(value);
    saveMessageDraft(state.selected, value,tags);
  }
  async function ensureChat(prompt: string): Promise<string> {
    if (!state.ready || (state.selected && !state.snapshot))
      throw new Error("正在读取目标会话和权限，请稍后发送；输入已保留。");
    if (state.selected) return state.selected;
    const chat = await api<Conversation>("chats", {
      title:
        Array.from(prompt.trim().split("\n")[0]).slice(0, 80).join("") ||
        "附件对话",
      space_id: draftSpace,
    });
    saveMessageDraft(chat.id, messageDraft(""),mentionTags(""));
    await loadNavigation();
    await onOpenChat(chat.id);
    return chat.id;
  }
  async function choosePermission(value: string, approved?: AccessReview) {
    const mode = value as SpacePermission;
    const scope = state.snapshot?.view.conversation.space_id || draftSpace;
    const title =
      state.spaces.find((item) => item.id === scope)?.title || scope;
    if (mutating || !state.environment || (mode === selectedPermission && mode !== "full")) return;
    if (mode === "full") {
      if (!approved) {
        setReview({ data: reviewAccess(scope, selectedPermission, state.environment), title });
        return;
      }
      setReview(null);
      if (approved.space_id !== scope) return;
    } else {
      const label = mode === "inherit" ? "继承 Core" : permissionLabels[mode];
      if (!window.confirm(
        `将「${title}」空间的所有对话设为“${label}”？下一轮：${permissionLabels[effectiveMode(mode)]}。` +
          (mode === "inherit" ? "\n今后提高 Core 上限也会提高此空间权限，包括完全访问。" : ""),
      )) return;
    }
    setMutating(true);
    try {
      if (state.selected && !approved) {
        await api(
          `conversations/${state.selected}/permission`,
          { mode, confirmed: true },
          "PATCH",
        );
      } else {
        await api("spaces", {
          kind: "space.set_permission",
          arguments: { space_id: scope, mode },
          confirmed: true,
          full_access: approved,
        });
      }
      await Promise.all([loadSnapshot(), loadNavigation(), loadEnvironment()]);
      notify(`空间权限已保存：${mode === "inherit" ? "继承 Core" : permissionLabels[mode]}`);
    } catch (error) {
      if (approved) await Promise.allSettled([loadSnapshot(), loadNavigation(), loadEnvironment()]);
      report(error);
    } finally {
      setMutating(false);
    }
  }
  const refresh = useCallback(async () => {
    await Promise.all([loadSnapshot(), loadNavigation()]);
  }, []);
  const onRefresh = useCallback(() => {
    void refresh().catch(report);
  }, [refresh]);
  const byRun = useMemo(() => {
    const grouped = new Map<string, Stream[]>();
    for (const stream of state.snapshot?.streams || []) {
      const items = grouped.get(stream.run) || [];
      items.push(stream);
      grouped.set(stream.run, items);
    }
    return grouped;
  }, [state.snapshot?.streams]);
  async function saveCapabilities(next: CapabilitySelection) {
    if (capabilityRequest.current) return false;
    const chat = state.selected;
    if (chat && current().snapshot?.view.conversation.id !== chat) {
      notify("对话能力仍在加载，请稍后再修改。");
      return false;
    }
    if (!chat) {
      setCapabilities(next);
      return true;
    }
    capabilityRequest.current = true;
    setCapabilitySaving(true);
    setTurnSettings(undefined);
    try {
      const selected = await api<CapabilitySelection>(
        `chats/${chat}/capabilities`,
        next,
      );
      if (current().selected === chat) setCapabilities(selected);
      await loadSnapshot(chat);
      return true;
    } catch (error) {
      report(error);
      return false;
    } finally {
      capabilityRequest.current = false;
      setCapabilitySaving(false);
    }
  }
  async function chooseCommand(entry: SlashEntry) {
    if (entry.kind === "builtin") {
      setContextOpen(true);
      changeDraft("");
      return;
    }
    if (entry.kind === "skill") {
      const next = {
        ...capabilities,
        skills: [...new Set([...(capabilities.skills || []), entry.name])],
      };
      if (!(await saveCapabilities(next))) return;
      changeDraft(`使用 Skill ${entry.name}：`);
      textarea.current?.focus();
      return;
    }
    if (runBusy) {
      report(new Error("当前任务运行中，请先结束后显式启动工作流。"));
      return;
    }
    let input: unknown = {};
    if (commandNeedsInput(entry)) {
      const raw = window.prompt(
        `填写 /${entry.name} 的输入 JSON，字段：${entry.inputSummary || "见扩展说明"}`,
        commandInputDefaults(entry),
      );
      if (raw === null) return;
      try {
        input = JSON.parse(raw);
      } catch {
        report(new Error("工作流输入必须是有效 JSON。"));
        return;
      }
    }
    setMutating(true);
    try {
      const chat = await ensureChat(`/${entry.name}`);
      await api(`chats/${chat}/workflow`, {
        extension: entry.extension,
        workflow: entry.name,
        input,
        request_key: crypto.randomUUID(),
      });
      changeDraft("");
      await refresh();
    } catch (error) {
      report(error);
    } finally {
      setMutating(false);
    }
  }
  async function send() {
    const prompt = draft.trim() || attachmentPrompt;
    if (mismatchedMedia) {
      report(new Error("附件与当前模型不匹配，请切回原 DeepSeek 模型或移除附件。"));
      return;
    }
    if (
      !prompt ||
      (!runBusy && modelOptions.length === 0) ||
      mutating ||
      !state.ready ||
      (state.selected && !state.snapshot)
    )
      return;
    try {
      if (onViewCommand?.(prompt)) {
        changeDraft("");
        return;
      }
    } catch (error) {
      report(error);
      return;
    }
    if (prompt === "/compact" || prompt === "/context") {
      setContextOpen(true);
      changeDraft("");
      return;
    }
    if (prompt === "/stop") {
      await api(`chats/${state.selected}/stop`, {}).then(refresh).catch(report);
      return;
    }
    if (prompt === "/continue") {
      await api(`chats/${state.selected}/continue`, {})
        .then(refresh)
        .catch(report);
      return;
    }
    setMutating(true);
    const previousChat = state.selected;
    let chat = previousChat;
    try {
      chat = await ensureChat(prompt);
      const existing = pendingSend(chat);
      if (existing) {
        let found = false;
        if (existing.kind !== "queue")
          found = (
            await api<{ found: boolean }>(
              `conversations/${encodeURIComponent(chat)}/requests/${encodeURIComponent(existing.request_key)}/status`,
            )
          ).found;
        else
          found = (
            await api<Inputs>(
              `attach/inputs?conversation_id=${encodeURIComponent(chat)}`,
            )
          ).entries.some((item) => item.key === existing.request_key);
        if (found) {
          consumeSentDraft(chat, existing);
          if (current().selected === chat) {
            setDraft(messageDraft(chat));
            setAttachments(attachmentDraft(chat));
          }
          await refresh();
          notify("已核对上一条消息，原请求已经接收");
          return;
        }
        if (existing.prompt !== prompt)
          throw new Error(
            "上一条发送结果尚未核对，请恢复原文后用同一个请求键重试。",
          );
      }
      let tagged=mentions.tags.length>0;
      const room=state.snapshot?.view.conversation.discussion
      let plan=mentions.plan
      if(room && !tagged && !existing){
        if(runBusy)throw new Error("请等待当前发言结束")
        if(!room.default){
          if(attachments.length)throw new Error("带附件时请点名接收成员")
          await api("chats/"+chat+"/mentions",{action:"room.note",request_key:crypto.randomUUID(),prompt})
          changeDraft("");await refresh();return
        }
        const directory=await api<{revision:number;members:{id:string;name:string;reason?:string}[]}>("chats/"+chat+"/mentions",{action:"directory"})
        const member=directory.members.find(m=>m.id===room.default)
        if(!member||member.reason)throw new Error(member?.reason||"默认成员不可用")
        plan={parts:[{id:member.id,text:"@"+member.name},{text:" "+prompt}],background:"",revision:directory.revision,preview:[{id:member.id,text:prompt}]}
        tagged=true
      }
      if(!existing && !tagged && !attachments.length && !runBusy && /^请?让/.test(prompt)){
        const suggestion=await suggestMentions(chat,prompt)
        if(suggestion && current().selected===chat && messageDraft(chat).trim()===prompt){
          changeDraft(suggestion.text,suggestion.tags);
          notify("已拟好分工，确认后发送");
          return
        }
      }
      if(tagged && runBusy)throw new Error("当前对话仍在执行，点名草稿已保留。");
      const recipients=room?.default&&!mentions.tags.length&&attachments.length?[room.default]:attachments.length?mentions.tags.filter(t=>!t.id.startsWith("cli_") && !t.excludeFiles).map(t=>t.id):[]
      if(tagged && attachments.length && !recipients.length)throw new Error("请选择接收附件的内置成员，或移除附件。");
      if(tagged && mentions.tags.length>6)throw new Error("每轮最多分配 6 位成员。");
      if(tagged && mentions.plan.preview.some(p=>!p.text))throw new Error("请补充每位成员的任务。");
      if(tagged && mentions.tags.some(t=>t.revision!==mentions.plan.revision))throw new Error("成员列表已变化，请重新选择。");
      if(quote && !tagged)throw new Error("请先选择接力成员，或取消引用。")
      if(quote && mentions.tags.some(t=>t.id.startsWith("cli_")))throw new Error("此引用仅限内置成员。")
      const external=mentions.tags.filter(t=>t.id.startsWith("cli_"))
      if(!existing && external.length && !window.confirm("发送以下内容给外部助手，不发送文件或其他分工。\n"+external.map(t=>t.name+(t.image?"（生图）":t.nativeSearch?"（允许原生搜索）":"")+(t.history?"（含已授权文字历史）":"（仅本次）")+"："+[mentions.plan.background,mentions.plan.preview.find(p=>p.id===t.id)?.text].filter(Boolean).join("\n")).join("\n")))return
      const command: PendingSend = existing || {
        request_key: (tagged?"mention-":"")+crypto.randomUUID(),
        prompt,
        temporary,
        ...(tagged?{mention:{...plan,images:external.filter(t=>t.image).map(t=>t.id),redo:mentions.tags.length===1?mentions.tags[0].redo:undefined,history:Object.fromEntries(external.filter(t=>t.history).map(t=>[t.id,t.history])),after:Object.fromEntries(mentions.tags.filter(t=>t.after).map(t=>[t.id,t.after])),attachments:attachments.map(a=>a.id),recipients,reference:quote?.key,external:external.map(t=>t.id)}}:{}),
        attachments: attachments.map((ref) => ref.id),
        kind: tagged?"mention":runBusy ? "queue" : "submit",
        permission,
        confirm_full_access: false,
        capabilities: {
          ...capabilities,
          ...(turnSettings === undefined
            ? {}
            : { extension_settings: turnSettings }),
        },
        model: modelDirty ? model : "",
        reasoning: reasoningSelection(reasoning),
      };
      savePendingSend(chat, command);
      await submitCommand(chat, command);
      if (
        previousChat !== chat &&
        messageDraft(previousChat).trim() === command.prompt
      )
        saveMessageDraft(previousChat, "");
      await refresh();
    } catch (error) {
      if (
        error instanceof APIError &&
        error.status >= 400 &&
        error.status < 500 &&
        error.code !== "attention"
      )
        savePendingSend(chat, null);
      report(error);
    } finally {
      setMutating(false);
    }
  }
  async function submitCommand(chat: string, command: PendingSend) {
    savePendingSend(chat, command);
    const { kind, model: chosenModel,mention,temporary:once, ...body } = command;
    if(kind==="mention"){
      await api("chats/"+chat+"/mentions",{...mention,action:"send",request_key:body.request_key.slice(8),model:chosenModel})
    }else if (kind === "queue") {
      if (
        chosenModel === "auto" ||
        (!chosenModel && current().snapshot?.view.model_id === "auto")
      )
        throw new APIError(
          "排队消息需要选择一个具体模型，请先切换模型后再发送。",
          400,
          "queue_model",
        );
      await api("attach/inputs", {
        conversation_id: chat,
        operation: "accept",
        command: {
          request_key: command.request_key,
          prompt: command.prompt,
          attachments: command.attachments,
          action: "queue",
          reasoning: command.reasoning,
          capabilities: command.capabilities,
          model_id: chosenModel,
        },
      });
    } else {
      if (chosenModel && !once) await api(`chats/${chat}/model`, { model: chosenModel });
      const receipt=await api<{queued?:boolean}>(`chats/${chat}/submit`, once && chosenModel?{...body,model_id:chosenModel}:body);
      if(receipt.queued) notify("已排队，正在等待空闲执行位");
    }
    consumeSentDraft(chat, command);
    if (current().selected === chat) {
      setDraft(messageDraft(chat));
      setAttachments(attachmentDraft(chat));
      setModelDirty(false);
      setTemporary(false);
      saveMentionQuote(chat);
      setQuote(undefined);
      if (!messageDraft(chat)) {
        setReasoning("inherit");
        setTurnSettings(undefined);
      }
    }
  }
  async function addFiles(files: FileList | null) {
    if (!files || mutating) return;
    const selectedFiles = Array.from(files);
    const policy = state.environment?.attachments as
      | {
          max_files?: number;
          max_batch_bytes?: number;
          max_input_bytes?: number;
        }
      | undefined;
    const existingFiles = attachmentDraft(state.selected);
    if (
      existingFiles.length + selectedFiles.length >
      (policy?.max_files || 8)
    ) {
      report(
        new Error(
          `每条消息最多选择 ${policy?.max_files || 8} 个附件，请减少文件后重试。`,
        ),
      );
      return;
    }
    const bytes =
      existingFiles.reduce((sum, file) => sum + file.bytes, 0) +
      selectedFiles.reduce((sum, file) => sum + file.size, 0);
    if (
      (policy?.max_batch_bytes && bytes > policy.max_batch_bytes) ||
      selectedFiles.some(
        (file) => policy?.max_input_bytes && file.size > policy.max_input_bytes,
      )
    ) {
      report(
        new Error(
          "所选附件超过单文件或总大小限制，请减少附件；当前输入已保留。",
        ),
      );
      return;
    }
    setMutating(true);
    try {
      const chat = await ensureChat(draft || "附件对话");
      for (const file of selectedFiles) {
        const ref = (await upload(chat, file, deepSeek ? nextModel : undefined)) as Attachment;
        const values = [...attachmentDraft(chat), ref];
        saveAttachmentDraft(chat, values);
        if (current().selected === chat) setAttachments(values);
      }
    } catch (error) {
      report(error);
    } finally {
      setMutating(false);
    }
  }
  async function inputAction(operation: string, key?: string) {
    const chat = state.selected;
    if (!chat) return;
    const input = inputs.entries.find((item) => item.key === key);
    if (
      operation === "steer" &&
      (input?.reasoning || input?.capabilities) &&
      !window.confirm(
        "转为引导只发送文字和附件，放弃这条排队消息的思考和能力选择；当前任务的模型和配置保持不变。继续？",
      )
    )
      return;
    try {
      await api("attach/inputs", {
        conversation_id: chat,
        operation,
        key,
        run_id: latest?.key || "",
        discard_options: operation === "steer",
      });
      const next = await api<Inputs>(`attach/inputs?conversation_id=${chat}`);
      if (current().selected === chat) setInputs(next);
    } catch (error) {
      report(error);
    }
  }
  async function restoreInput(input: PendingInput) {
    const chat = state.selected;
    if (
      !chat ||
      !window.confirm(
        "把这条待发消息退回输入框，并按当前配置重新提交？已有文字和附件会保留。",
      )
    )
      return;
    try {
      const result = await api<PendingInput>("attach/inputs", {
        conversation_id: chat,
        operation: "cancel",
        key: input.key,
      });
      if (result.status !== "cancelled")
        throw new Error("这条消息已被任务接收，请查看记录，不能重复发送。");
      const text = [messageDraft(chat), input.prompt || ""]
        .filter(Boolean)
        .join("\n\n");
      saveMessageDraft(chat, text);
      saveAttachmentDraft(chat, [
        ...new Map(
          [...attachmentDraft(chat), ...(input.attachments || [])].map(
            (ref) => [ref.id, ref],
          ),
        ).values(),
      ]);
      const next = await api<Inputs>(`attach/inputs?conversation_id=${chat}`);
      if (current().selected === chat) {
        setInputs(next);
        setDraft(text);
        setAttachments(attachmentDraft(chat));
        setReasoning("inherit");
      }
      notify("消息已退回输入框，发送前可核对当前模型与权限。");
    } catch (error) {
      report(error);
    }
  }
  async function loadEarlier() {
    if (!state.selected || !state.snapshot || loadingEarlier) return;
    const chat = state.selected,
      before = earlierCursor || state.snapshot.view.before || "";
    if (!before) return;
    setLoadingEarlier(true);
    const oldHeight = reader.current?.scrollHeight || 0;
    try {
      const snapshot = await api<ChatSnapshot>(
        `chats/${encodeURIComponent(chat)}?before=${encodeURIComponent(before)}`,
      );
      if (current().selected !== chat) return;
      setEarlier((values) => [
        ...snapshot.view.turns.filter(
          (turn) => !values.some((old) => old.key === turn.key),
        ),
        ...values,
      ]);
      setEarlierCursor(snapshot.view.before || "");
      setHasEarlier(Boolean(snapshot.view.has_earlier));
      requestAnimationFrame(() => {
        if (reader.current)
          reader.current.scrollTop += reader.current.scrollHeight - oldHeight;
      });
    } catch (error) {
      report(error);
    } finally {
      setLoadingEarlier(false);
    }
  }
  const { ask: askBranch, dialog: branchDialog } = useActionDialog(state.selected);
  const restart = useCallback(
    async (messageID: string, mode: string) => {
      const snapshot = current().snapshot;
      if (!snapshot) return;
      const original = [...earlier, ...snapshot.view.turns]
        .flatMap((turn) => turn.messages)
        .find((message) => message.key === messageID);
      let raw = original?.raw || "";
      if (original?.truncated) {
        try {
          raw = (
            await api<{ raw: string }>(
              `chats/${snapshot.view.conversation.id}/raw?kind=message&key=${encodeURIComponent(messageID)}`,
            )
          ).raw;
        } catch (error) {
          report(error);
          return;
        }
      }
      const prompt = await askBranch({
        title: mode === "rerun" ? "编辑后创建分支" : "从这条回复创建分支",
        description: "保留原会话，工作区文件不会回滚。填写的消息将在新分支执行。",
        initial: mode === "rerun" ? raw : "",
        confirm: "创建分支",
      });
      if (prompt === null || current().selected !== snapshot.view.conversation.id) return;
      setMutating(true);
      let branchID = "";
      try {
        const sourceChat = snapshot.view.conversation.id;
        const branchKey = branchRequestKey(
          sourceChat,
          JSON.stringify([messageID, mode, prompt]),
        );
        const result = await api<{
          conversation: Conversation;
          prompt?: string;
          attachments?: Attachment[];
        }>("attach/branch", {
          conversation_id: snapshot.view.conversation.id,
          command: {
            request_key: branchKey,
            message_id: Number(messageID),
            mode,
            prompt,
          },
        });
        branchID = result.conversation.id;
        clearBranchRequest(sourceChat);
        await loadNavigation();
        await onOpenChat(result.conversation.id);
        saveMessageDraft(result.conversation.id, result.prompt || "");
        setDraft(result.prompt || "");
        saveAttachmentDraft(result.conversation.id, result.attachments || []);
        setAttachments(result.attachments || []);
        if (result.prompt?.trim()) {
          const selected = current().snapshot?.view;
          const command: PendingSend = {
            request_key: crypto.randomUUID(),
            prompt: result.prompt,
            attachments: (result.attachments || []).map((ref) => ref.id),
            kind: "submit",
            model: "",
            permission: effectiveMode(selected?.permission.mode || "none"),
            confirm_full_access: false,
            capabilities: selected?.capabilities || {},
          };
          await submitCommand(result.conversation.id, command);
          await loadSnapshot(result.conversation.id);
        }
      } catch (error) {
        if (
          error instanceof APIError &&
          error.status >= 400 &&
          error.status < 500 &&
          error.code !== "attention"
        ) {
          if (branchID) savePendingSend(branchID, null);
          else clearBranchRequest(snapshot.view.conversation.id);
        }
        report(error);
      } finally {
        setMutating(false);
      }
    },
    [onOpenChat, earlier, askBranch],
  );
  const modelOptions = Object.entries(state.environment?.models || {})
    .filter(([, model]) => model.provider_enabled !== false && !model.missing)
    .map(([id, model]) => [id, model.model || id] as [string, string]);
  if (state.environment?.auto === true)
    modelOptions.unshift(["auto", "自动路由"]);
  const turns = [
    ...new Map(
      [...earlier, ...(state.snapshot?.view.turns || [])].map((turn) => [
        turn.key,
        turn,
      ]),
    ).values(),
  ];
  const localDiscussion=state.snapshot?.view.conversation.discussion
  const inspected =
    turns.find((turn) => turn.key === inspectedRun) || turns.at(-1);
  const chain = turns.find((turn) => turn.key === chainRun);
  function inspect(run: string) {
    setOpened(null);
    setInspectedRun(run);
    if (wideOverview) setOverviewVisible(true);
    else setOverviewMobile(true);
  }
  function openChain(run: string, key = "", canvas = true) {
    setGraph(canvas);
    setOverviewMobile(false);
    setChainRun(run);
    setChainFocus(key);
  }
  function goToTurn(run: string) {
    setOpened(null);
    setOverviewMobile(false);
    setFollowing(false);
    requestAnimationFrame(() => {
      const node = document.querySelector<HTMLElement>(
        `[data-run="${CSS.escape(run)}"]`,
      );
      node?.scrollIntoView({ block: "center", behavior: "instant" });
      node
        ?.querySelector<HTMLButtonElement>(".approval-card button")
        ?.focus({ preventScroll: true });
    });
  }
  const nextModel =
    model ||
    state.snapshot?.view.model_id ||
    state.environment?.default_model ||
    modelOptions[0]?.[0] ||
    "";
  const deepSeek = state.environment?.models?.[nextModel]?.deepseek_tools;
  const media = attachments.filter((ref) => ref.input_model);
  const mismatchedMedia = media.some((ref) => !deepSeek || ref.input_model !== nextModel);
  const audioOnly = media.length > 0 && attachments.every((ref) => ref.mime?.startsWith("audio/"));
  const attachmentPrompt = !deepSeek || !attachments.length ? ""
    : audioOnly ? "请转写这段语音，保留原文。"
    : media.length ? "请阅读附件并总结要点。" : "请分析这些附件。";
  const workspace = state.environment?.workspace;
  const artifactModel = artifact?.message?.model_id ||
    turns.find((turn) => turn.key === artifact?.run)?.model_id;
  const workspaceName = workspace?.split(/[\\/]/).pop() || "工作区";
  return (
    <>
      {branchDialog}
      {header(
        <div className="conversation-toolbar">
          {latest && (
            <span
              aria-live="polite"
              className={`round-state state-${latest.state}`}
            >
              {!state.connected
                ? "正在核对"
                : state.snapshot?.stopping
                  ? "正在停止"
                  : statusLabels[latest.state] || "需要处理"}
            </span>
          )}
          {latest && (
            <button
              aria-label="打开执行图"
              title="打开执行图"
              onClick={() => openChain(latest.key)}
            >
              <Workflow size={16} />
            </button>
          )}
          <button
            aria-label="本轮详情"
            title={latest ? "本轮详情" : "查看运行环境"}
            aria-expanded={
              wideOverview ? overviewVisible && !artifact : overviewMobile
            }
            onClick={() => {
              if (artifact) {
                setOpened(null);
                if (wideOverview) setOverviewVisible(true);
                else setOverviewMobile(true);
              } else if (wideOverview) setOverviewVisible((value) => !value);
              else setOverviewMobile(true);
            }}
          >
            <PanelRight size={16} />
            <span>{latest ? "本轮详情" : "运行环境"}</span>
          </button>
        </div>,
      )}
      <div
        className={`conversation-workbench${artifact ? " reading-artifact" : ""}`}
      >
        {artifact && (
          <ArtifactView
            key={JSON.stringify([
              artifact.chat,
              artifact.run,
              artifact.file?.id,
              artifact.message?.key,
            ])}
            item={artifact}
            speechModel={artifactModel && state.environment?.models?.[artifactModel]?.deepseek_tools
              ? artifactModel : undefined}
            turn={turns.find((t) => t.key === artifact.run)}
            onClose={closeArtifact}
            onTrace={() => openChain(artifact.run)}
          />
        )}

        <div
          className={`conversation-main${state.selected ? "" : " is-start"}`}
        >
          <section
            className="messages"
            ref={reader}
            aria-label="对话消息"
            onScroll={() => {
              if (reader.current) {
                scrollPositions.set(state.selected, reader.current.scrollTop);
                setFollowing(
                  reader.current.scrollHeight -
                    reader.current.scrollTop -
                    reader.current.clientHeight <
                    90,
                );
              }
            }}
          >
            <div className="reading-frame">
              <div className="reading-column">
                {canDelegate && (
                    <MailboxPanel
                      key={state.selected}
                      chat={state.selected}
                      multi={delegateChat === state.selected}
                      closeDelegate={()=>setDelegateChat("")}
                      onOpenChat={(id) => void onOpenChat(id)}
                    />
                  )}
                {state.selected && (
                  <UnresolvedPanel
                    chat={state.selected}
                    revision={
                      (latest?.key || "") +
                      latest?.state +
                      state.snapshot?.snapshot_seq
                    }
                  />
                )}
                {state.snapshot?.view.conversation.space_id !== "local" &&
                  state.selected && (
                    <>
                      <DeliveryPanel
                        chat={state.selected}
                        run={latest?.key || ""}
                        revision={
                          (latest?.key || "") +
                          latest?.state +
                          state.snapshot?.snapshot_seq
                        }
                      />
                      {state.spaces.find(
                        (space) =>
                          space.id ===
                          state.snapshot?.view.conversation.space_id,
                      )?.source === "telegram" && (
                        <StickerPanel
                          key={state.selected}
                          chat={state.selected}
                        />
                      )}
                    </>
                  )}
                {state.snapshot?.view.background?.length ? (
                  <details className="run-evidence">
                    <summary>收到的背景与渠道命令（未自动执行）</summary>
                    {state.snapshot.view.background.map((message) => (
                      <p key={message.key}>{message.raw}</p>
                    ))}
                  </details>
                ) : null}
                {(hasEarlier ?? state.snapshot?.view.has_earlier) && (
                  <button
                    className="load-earlier"
                    disabled={loadingEarlier}
                    onClick={loadEarlier}
                  >
                    {loadingEarlier ? "正在读取…" : "加载更早的消息"}
                  </button>
                )}
                {state.selected && state.loading && !state.snapshot ? (
                  <p className="loading-label">正在读取对话…</p>
                ) : null}
                {turns.map((turn) => (
                  <TurnView
                    key={turn.key}
                    turn={turn}
                    chat={state.selected}
                    streams={byRun.get(turn.key) || emptyStreams}
                    onRefresh={onRefresh}
                    onRestart={restart}
                    onMember={memberAction}
                    onContext={() => setContextOpen(true)}
                    onInspect={() => inspect(turn.key)}
                    onArtifact={showArtifact}
                    onChain={() => openChain(turn.key)}
                  />
                ))}
              </div>
              <Divider
                axis="x"
                label="调整阅读宽度"
                value={reading}
                min={540}
                max={1120}
                reset={846}
                onChange={onReading}
              />
            </div>
          </section>
          {state.snapshot?.view.conversation.restricted ? (
            <section className="composer-area">
              <p className="mailbox-readonly">
                受限委派会话 ·
                仅供查看，不能输入或继续。运行中可在本轮详情停止。
              </p>
            </section>
          ) : (
            <section className="composer-area">
              <SlashCommands
                query={commandQuery(draft)}
                disabled={mutating}
                onChoose={(entry) => void chooseCommand(entry)}
              />
              <div className="composer-column">
                {!state.selected && (
                  <section className="start-focus">
                    <div className="start-mark" aria-hidden="true">
                      <i />
                      <i />
                      <i />
                    </div>
                    <h1>
                      {!state.ready
                        ? "正在连接工作区…"
                        : modelOptions.length
                          ? "今天要完成什么？"
                          : "连接你的第一个模型"}
                    </h1>
                    {!modelOptions.length &&
                      state.ready &&
                      onOpenModelSettings && (
                        <Button onClick={onOpenModelSettings}>
                          <Cpu size={16} />
                          配置模型
                        </Button>
                      )}
                  </section>
                )}
                {!following && (
                  <button
                    className="latest-button"
                    onClick={() => setFollowing(true)}
                  >
                    <ArrowDown size={14} />
                    回到最新消息
                  </button>
                )}
                {(inputs.paused || inputs.entries.some(
                  (item) =>
                    ["pending","expired","target_ended"].includes(item.status),
                )) && (
                  <div className="queue-list">
                    {inputs.paused && (
                      <p className="form-hint" role="status">
                        队列已暂停 · {pendingCount} 条待发。
                        {needsResolution
                          ? "请先处理或结束上一轮任务。"
                          : pendingCount
                            ? "恢复后只发送尚未处理的消息。"
                            : runBusy ? "当前任务仍在执行。" : "可以直接发送新消息，排队消息仍会暂停。"}
                      </p>
                    )}
                    {inputs.entries
                      .filter(
                        (item) =>
                          ["pending","expired","target_ended"].includes(item.status),
                      )
                      .map((item) => (
                        <div key={item.key}>
                          <Clock3 size={14} />
                          <span>
                            {item.prompt || item.action}
                            {item.ticket && item.status==="pending" && <QueueTime ticket={item.ticket}/>}
                            {item.status==="expired" && <small>排队已过期 · 未执行</small>}
                            {item.action === "queue" && (
                              <small>
                                准备使用{" "}
                                {item.model_id
                                  ? state.environment?.models[item.model_id]
                                      ?.model || item.model_id
                                  : "会话默认模型"}
                              </small>
                            )}
                          </span>
                          {item.status === "target_ended" && (
                            <span>目标任务已结束，尚未执行</span>
                          )}
                          {item.action === "queue" && item.status==="pending" && latest && runBusy && (
                            <button
                              onClick={() => inputAction("steer", item.key)}
                            >
                              转为引导
                            </button>
                          )}
                          <button onClick={() => void restoreInput(item)}>
                            退回输入框
                          </button>
                          <button
                            aria-label="取消排队"
                            title="取消排队"
                            onClick={() => inputAction("cancel", item.key)}
                          >
                            <X size={14} />
                          </button>
                        </div>
                      ))}
                    <button
                      disabled={Boolean(mutating || (inputs.paused && needsResolution))}
                      onClick={() =>
                        inputAction(inputs.paused ? "resume" : "pause")
                      }
                    >
                      {inputs.paused ? "恢复队列" : "暂停队列"}
                    </button>
                  </div>
                )}
                <div
                  className="composer"
                  onDragOver={(event) => {
                    if (event.dataTransfer.types.includes("Files"))
                      event.preventDefault();
                  }}
                  onDrop={(event) => {
                    if (event.dataTransfer.files.length) {
                      event.preventDefault();
                      void addFiles(event.dataTransfer.files);
                    }
                  }}
                >
                  <Divider
                    axis="y"
                    label="调整输入区最大高度"
                    value={composerMax}
                    min={88}
                    max={380}
                    reset={190}
                    onChange={onComposerMax}
                  />
                  {attachments.length > 0 && (
                    <div className="attachment-drafts">
                      {attachments.map((ref) => (
                        <span key={ref.id}>
                          <FileText size={14} />
                          {ref.name}
                          {ref.input_model && !mismatchedMedia && (
                            <small>{ref.mime?.startsWith("audio/") ? "语音转写" :
                              !ref.mime?.startsWith("image/") && state.environment?.models[nextModel]?.model === "deepseek-flash" ? "图文解析" : "文字识别"}</small>
                          )}
                          <button
                            aria-label={`移除 ${ref.name}`}
                            onClick={() => {
                              const values = attachments.filter(
                                (item) => item.id !== ref.id,
                              );
                              saveAttachmentDraft(state.selected, values);
                              setAttachments(values);
                            }}
                          >
                            <X size={13} />
                          </button>
                        </span>
                      ))}
                    </div>
                  )}
                  {localDiscussion && <div className="local-room-line">
                    <RoomEditor chat={state.selected} current={localDiscussion} openChat={async()=>{await refresh()}}/>
                    <span>{localDiscussion.members.length} 人 · {localDiscussion.default?"默认成员回复":"仅点名回复"}</span>
                  </div>}
                  {quote && <div className="mention-plan"><div><strong>{quote.name}</strong><span>{quote.raw}</span><button type="button" onClick={()=>{setQuote(undefined);saveMentionQuote(state.selected)}}>取消引用</button></div></div>}
                  {attachments.length>0 && mentions.tags.length>0 && <div className="mention-plan"><div>接收附件{mentions.tags.filter(t=>!t.id.startsWith("cli_")).map(t=><label key={t.id}><input type="checkbox" checked={!t.excludeFiles} onChange={e=>{
                        changeDraft(draft,mentions.tags.map(tag=>tag===t?{...tag,excludeFiles:!e.target.checked}:tag))
                        refreshTags(v=>v+1)
                      }}/>{t.name}</label>)}</div></div>}
                  {mentions.preview}
                  {mentions.open && <div className="mention-anchor">{mentions.menu}{state.selected&&!localDiscussion&&<RoomEditor chat={state.selected} turns={turns} current={state.snapshot?.view.conversation.discussion} openChat={onOpenChat}/>}{!remote && <MemberPanel key={state.selected} chat={state.selected} openChat={onOpenChat} />}</div>}
                  <textarea
                    aria-controls={mentions.open?"mention-options":undefined}
                    aria-activedescendant={mentions.open && mentions.active?"member-"+mentions.active:undefined}
                    aria-label="消息"
                    ref={textarea}
                    rows={2}
                    value={draft}
                    placeholder={
                      runBusy
                        ? "补充消息，先加入队列，也可转为引导…"
                        : attachmentPrompt || (localDiscussion?"发言或 @成员…":"说说接下来要做什么…")
                    }
                    {...mentions.events}
                    onClick={mentions.close}
                    onKeyDown={(event) => {
                      if(mentions.key(event))return;
                      if (
                        event.key === "Enter" &&
                        !event.shiftKey &&
                        !event.nativeEvent.isComposing &&
                        event.keyCode !== 229
                      ) {
                        event.preventDefault();
                        void send();
                      }
                    }}
                  />
                  <div className="composer-tools">
                    <input
                      hidden
                      type="file"
                      multiple
                      ref={fileInput}
                      onChange={(event) => {
                        void addFiles(event.target.files);
                        event.target.value = "";
                      }}
                    />
                    <button
                      aria-label="添加附件"
                      title="添加附件"
                      disabled={mutating}
                      onClick={() => fileInput.current?.click()}
                    >
                      <Paperclip size={18} />
                    </button>

                    {canDelegate && (
                      <button type="button" title="委派核对" aria-label="委派核对"
                        disabled={mutating} onClick={()=>setDelegateChat(state.selected)}>
                        <Workflow size={18}/>
                      </button>
                    )}
                    {modelOptions.length > 0 && (
                      <Choice
                        label="当前模型"
                        prefix="模型："
                        value={
                          model ||
                          state.snapshot?.view.model_id ||
                          state.environment?.default_model ||
                          modelOptions[0][0]
                        }
                        options={modelOptions}
                        onChange={(value) => {
                          setModel(value);
                          setModelDirty(true);
                        }}
                      />
                    )}
                    {modelDirty && !mentions.tags.length && <button type="button" className="temporary-model" aria-pressed={temporary} onClick={()=>setTemporary(!temporary)}>仅本轮</button>}
                    <Capabilities
                      reasoningControl={
                        <ReasoningChoice
                          info={
                            state.environment?.models[
                              model ||
                                state.snapshot?.view.model_id ||
                                state.environment.default_model
                            ]?.reasoning_info
                          }
                          caps={
                            state.environment?.models[
                              model ||
                                state.snapshot?.view.model_id ||
                                state.environment.default_model
                            ]?.capabilities?.reasoning as
                              | ReasoningCapabilities
                              | undefined
                          }
                          protocol={String(
                            state.environment?.models[
                              model ||
                                state.snapshot?.view.model_id ||
                                state.environment.default_model
                            ]?.capabilities?.protocol || "chat",
                          )}
                          value={reasoning}
                          onChange={setReasoning}
                          onConfigure={onOpenModelSettings}
                        />
                      }
                      reasoningOverride={reasoning !== "inherit"}
                      turnSettings={turnSettings}
                      onTurnSettingsChange={setTurnSettings}
                      builtin={state.environment?.enabled_tools}
                      onManage={onOpenSettings}
                      conversationID={state.selected}
                      catalog={state.environment?.capabilities}
                      selection={capabilities}
                      busy={runBusy}
                      saving={capabilitySaving}
                      onChange={(next) => {
                        void saveCapabilities(next);
                      }}
                    />
                    <span className="composer-spacer" />
                    {runBusy ? (
                      <>
                        <button
                          aria-label="加入队列"
                          title="加入队列"
                          className="send-button"
                          disabled={
                            (!draft.trim() && !attachmentPrompt) ||
                            mutating ||
                            !state.ready ||
                            (Boolean(state.selected) && !state.snapshot)
                          }
                          onClick={send}
                        >
                          <ArrowUp size={18} />
                        </button>
                        <button
                          aria-label="停止运行"
                          title="停止运行"
                          className="send-button stop-button"
                          onClick={() =>
                            api(`chats/${state.selected}/stop`, {})
                              .then(refresh)
                              .catch(report)
                          }
                        >
                          <Square size={12} fill="currentColor" />
                        </button>
                      </>
                    ) : (
                      <button
                        aria-label="发送消息"
                        title={
                          modelOptions.length ? "发送消息" : "请先配置模型"
                        }
                        className="send-button"
                        disabled={
                          (!draft.trim() && !attachmentPrompt) ||
                          mutating ||
                          !modelOptions.length ||
                          !state.ready ||
                          (Boolean(state.selected) && !state.snapshot)
                        }
                        onClick={send}
                      >
                        {mutating ? (
                          <LoaderCircle size={17} className="spin" />
                        ) : (
                          <ArrowUp size={20} />
                        )}
                      </button>
                    )}
                  </div>
                </div>
                <div className="composer-meta">
                  <span className="scope-choice" data-mode={selectedPermission}>
                    <ShieldCheck size={14} aria-hidden="true" />
                    <span>空间权限</span>
                    <Choice
                      label="当前权限"
                      value={selectedPermission}
                      disabled={mutating || !state.ready || (!!state.selected && !state.snapshot)}
                      onChange={(value) => void choosePermission(value)}
                      options={[
                        ["inherit", "继承 Core"],
                        ["none", "仅聊天"],
                        ["ask", "修改前确认"],
                        ["workspace", "工作区可写"],
                        ["full", "完全访问"],
                      ]}
                    />
                  </span>
                  {review && (
                    <FullAccessDialog
                      review={review.data}
                      title={review.title}
                      onCancel={() => setReview(null)}
                      onConfirm={() => void choosePermission("full", review.data)}
                    />
                  )}
                  {permission !== selectedPermission && (
                    <span>下一轮：{permissionLabels[permission]}</span>
                  )}
                  {selectedPermission === "full" && permission !== "full" && (
                    <button type="button" disabled={mutating} onClick={() => void choosePermission("full")}>
                      <ShieldCheck size={14} />启用完全访问
                    </button>
                  )}
                  <span className="composer-path" title={workspace}>
                    <FolderOpen size={14} aria-hidden="true" />
                    <span>
                      {remote ? "远端 / " : ""}
                      {workspaceName}
                    </span>
                  </span>
                  {remoteLimit && (
                    <button
                      type="button"
                      title="网络与访问"
                      onClick={() => onOpenSettings("public")}
                    >
                      {limitName}：{permissionLabels[remoteLimit]}
                      <ArrowUpRight size={12} />
                    </button>
                  )}
                  {mismatchedMedia ? (
                    <span className="inline-warning">附件与当前模型不匹配</span>
                  ) : media.length ? (
                    <span>发送后由 DeepSeek 处理{!media.some((ref) => ref.mime?.startsWith("application/")) || state.environment?.models[nextModel]?.model !== "deepseek-flash" ? "" : " · 文档用后请求删除"}</span>
                  ) : attachments.length > 0 && !draft.trim() && !deepSeek && (
                    <span>请补充你希望如何处理附件。</span>
                  )}
                  {(!state.ready || (state.selected && !state.snapshot)) && (
                    <span>正在读取目标会话；输入会保留。</span>
                  )}
                  {state.selected && (
                    <span className="context-action">
                      <button onClick={() => setContextOpen(true)}>
                        <History size={12} />
                        上下文
                      </button>
                    </span>
                  )}
                </div>
                {!state.selected && modelOptions.length > 0 && (
                  <div className="start-shortcuts">
                    <button onClick={() => fileInput.current?.click()}>
                      <Paperclip size={15} />
                      添加文件
                    </button>
                    <button onClick={() => onOpenSettings("search")}>
                      <Globe size={15} />
                      联网搜索设置
                      <ArrowUpRight size={13} />
                    </button>
                  </div>
                )}
              </div>
            </section>
          )}
        </div>
        <TurnOverview
          chat={state.selected}
          turn={inspected}
          nextModel={state.environment?.models[nextModel]?.model || nextModel}
          permission={permission}
          historical={!!inspected && inspected.key !== latest?.key}
          onLatest={() => setInspectedRun("")}
          visible={overviewVisible && !artifact}
          mobile={overviewMobile}
          onClose={() => setOverviewVisible(false)}
          onMobileClose={() => setOverviewMobile(false)}
          onChain={(key) =>
            inspected && openChain(inspected.key, key, Boolean(key))
          }
          onContext={() => {
            setOverviewMobile(false);
            setContextOpen(true);
          }}
          onSettings={onOpenSettings}
          onGoToTurn={() => inspected && goToTurn(inspected.key)}
        />
        {chain && (
          <ExecutionChain
            key={state.selected + chain.key}
            chat={state.selected}
            turn={chain}
            focus={chainFocus}
            initialGraph={graph}
            onClose={() => setChainRun("")}
            onInspect={() => goToTurn(chain.key)}
          />
        )}
        <Dialog open={contextOpen} onOpenChange={setContextOpen}>
          <DialogContent className="context-dialog">
            <DialogHeader>
              <DialogTitle>上下文管理</DialogTitle>
              <DialogDescription>
                查看实际请求预算，管理当前对话摘要。
              </DialogDescription>
            </DialogHeader>
            {contextOpen && state.selected && (
              <ContextPanel chat={state.selected} onDone={onRefresh} />
            )}
          </DialogContent>
        </Dialog>
      </div>
    </>
  );
}
