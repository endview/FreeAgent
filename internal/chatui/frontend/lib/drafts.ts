import type {
  Attachment,
  CapabilitySelection,
  Permission,
  ReasoningSelection,
} from "./api/types.ts";
// Secrets and settings drafts are volatile, and never enter client storage.
const forms = new Map<string, Record<string, unknown>>();
let pendingSecret = false;
export function markProviderSecret(present: boolean) {
  pendingSecret = present;
}
export function allowProviderExit() {
  return (
    !pendingSecret ||
    window.confirm("离开后未保存的 Provider 密钥会清空。继续离开？")
  );
}
export function hasPendingWork() {
  return (
    pendingSecret ||
    [...forms.keys()].some(hasFormDraft) ||
    [...messages.values()].some((text) => text.trim()) ||
    [...attachments.values()].some((files) => files.length) ||
    requests.size > 0
  );
}
const formBaselines = new Map<string, string>();
const guardedForms = new Set<string>();
const formListeners = new Set<() => void>();
export function hasFormDraft(id: string) {
  return (
    forms.has(id) && JSON.stringify(forms.get(id)) !== formBaselines.get(id)
  );
}
export function hasUnsavedForms() {
  return [...guardedForms].some(hasFormDraft);
}
export function subscribeFormDrafts(listener: () => void) {
  formListeners.add(listener);
  return () => {
    formListeners.delete(listener);
  };
}
function warnUnsaved(event: BeforeUnloadEvent) {
  if (!hasUnsavedForms()) return;
  event.preventDefault();
  event.returnValue = "";
}
function formsChanged() {
  if (typeof window !== "undefined") {
    window.removeEventListener("beforeunload", warnUnsaved);
    if (hasUnsavedForms()) window.addEventListener("beforeunload", warnUnsaved);
  }
  formListeners.forEach((listener) => listener());
}
export type MentionTag = {
  start: number;
  id: string;
  name: string;
  revision: number;
  model: string;
  excludeFiles?: boolean;
 nativeSearch?:boolean;
 canImage?:boolean;
 image?:boolean;
 redo?:string;
  after?: string;
  history?: string;
};
export type MentionQuote = { key: string; name: string; raw: string };
const quotes = new Map<string, MentionQuote>();
export function mentionQuote(chat: string) {
  return quotes.get(chat);
}
export function saveMentionQuote(chat: string, q?: MentionQuote) {
  if (q) quotes.set(chat, q);
  else quotes.delete(chat);
  schedule();
}
const tags = new Map<string, MentionTag[]>();
export function mentionTags(chat: string) {
  return tags.get(chat) || [];
}
const messages = new Map<string, string>();
const requests = new Map<string, PendingSend>();
const attachments = new Map<string, Attachment[]>();
const branches = new Map<string, { signature: string; request_key: string }>();
export interface PendingSend {
  request_key: string;
  prompt: string;
  attachments: string[];
  kind: "submit" | "queue" | "mention";
  mention?: Record<string, unknown>;
  temporary?: boolean;
  permission: Permission;
  confirm_full_access: boolean;
  capabilities: CapabilitySelection;
  model: string;
  reasoning?: ReasoningSelection;
}
let scope = "",
  timer: ReturnType<typeof setTimeout> | undefined;
let storage: Pick<Storage, "getItem" | "setItem" | "removeItem"> | undefined;
const storageKey = () => "freeagent.drafts.v81:" + scope;
function persist() {
  if (!scope || !storage) return;
  const text = JSON.stringify({
    messages: [...messages].slice(-100),
    tags: [...tags].slice(-100),
    quotes: [...quotes].slice(-100),
    requests: [...requests].slice(-100),
    attachments: [...attachments].slice(-100),
    branches: [...branches].slice(-100),
  });
  try {
    storage.setItem(storageKey(), text);
  } catch {
    /* Denied or full client storage must not prevent input. */
  }
}
function schedule() {
  clearTimeout(timer);
  timer = setTimeout(persist, 180);
}
export function configureDrafts(
  environment: string,
  source?: Pick<Storage, "getItem" | "setItem" | "removeItem">,
) {
  if (environment === scope) return;
  clearTimeout(timer);
  persist();
  forms.clear();
  formBaselines.clear();
  guardedForms.clear();
  formsChanged();
  messages.clear();
  tags.clear();
  quotes.clear();
  requests.clear();
  attachments.clear();
  branches.clear();
  scope = environment;
  try {
    storage =
      source ||
      (typeof sessionStorage !== "undefined" ? sessionStorage : undefined);
    const raw = storage?.getItem(storageKey());
    if (!raw || raw.length > 4 * 1048576) return;
    const parsed = JSON.parse(raw);
    for (const pair of (parsed.branches || []).slice(-100)) {
      if (
        Array.isArray(pair) &&
        typeof pair[0] === "string" &&
        typeof pair[1]?.signature === "string" &&
        typeof pair[1]?.request_key === "string"
      )
        branches.set(pair[0], pair[1]);
    }
    for (const pair of (parsed.messages || []).slice(-100))
      if (
        Array.isArray(pair) &&
        typeof pair[0] === "string" &&
        typeof pair[1] === "string"
      )
        messages.set(pair[0], pair[1]);
    for (const [chat, q] of parsed.quotes || []) {
      if (
        typeof chat === "string" &&
        typeof q?.key === "string" &&
        typeof q.name === "string" &&
        typeof q.raw === "string"
      )
        quotes.set(chat, q);
    }
    for (const [chat, list] of parsed.tags || []) {
      const text = messages.get(chat);
      if (
        text &&
        Array.isArray(list) &&
        list.every(
          (t) =>
            typeof t?.id === "string" &&
            typeof t.name === "string" &&
            Number.isSafeInteger(t.revision) &&
            Number.isSafeInteger(t.start) &&
            t.start >= 0 &&
            text.startsWith("@" + t.name, t.start),
        )
      )
        tags.set(chat, list);
    }
    for (const pair of (parsed.attachments || []).slice(-100))
      if (
        Array.isArray(pair) &&
        typeof pair[0] === "string" &&
        Array.isArray(pair[1])
      )
        attachments.set(
          pair[0],
          pair[1].filter((item: unknown) => {
            const ref = item as Attachment;
            return (
              ref &&
              typeof ref.id === "string" &&
              typeof ref.name === "string" &&
              typeof ref.bytes === "number"
            );
          }),
        );
    for (const pair of (parsed.requests || []).slice(-100)) {
      const value = pair?.[1];
      if (
        Array.isArray(pair) &&
        typeof pair[0] === "string" &&
        value &&
        typeof value.request_key === "string" &&
        typeof value.prompt === "string" &&
        Array.isArray(value.attachments) &&
        (value.kind === "submit" ||
          value.kind === "queue" ||
          value.kind === "mention")
      )
        requests.set(pair[0], value);
    }
  } catch {}
}
export function formDraft<T extends Record<string, unknown>>(
  id: string,
  initial: T,
  guard = false,
): T {
  if (!forms.has(id)) formBaselines.set(id, JSON.stringify(initial));
  if (guard) guardedForms.add(id);
  return (forms.get(id) || initial) as T;
}
export function saveFormDraft(id: string, value: Record<string, unknown>) {
  if (JSON.stringify(value) === formBaselines.get(id)) forms.delete(id);
  else forms.set(id, value);
  formsChanged();
}
export function clearFormDraft(id: string) {
  if (forms.has(id)) formBaselines.set(id, JSON.stringify(forms.get(id)));
  forms.delete(id);
  formsChanged();
}
export function messageDraft(chat: string) {
  return messages.get(chat) || "";
}
export function saveMessageDraft(
  chat: string,
  value: string,
  selected: MentionTag[] = [],
) {
  if (value && selected.length) tags.set(chat, selected);
  else tags.delete(chat);
  if (value) messages.set(chat, value);
  else messages.delete(chat);
  schedule();
}
export function attachmentDraft(chat: string) {
  return attachments.get(chat) || [];
}
export function saveAttachmentDraft(chat: string, value: Attachment[]) {
  attachments.set(chat, value);
  schedule();
}
export function pendingSend(chat: string) {
  return requests.get(chat);
}
export function savePendingSend(chat: string, value: PendingSend | null) {
  if (value) requests.set(chat, value);
  else requests.delete(chat);
  persist();
}
export function branchRequestKey(chat: string, signature: string) {
  const previous = branches.get(chat);
  if (previous && previous.signature !== signature)
    throw new Error("上一条分支创建结果尚未核对，请先用原消息和原文重试。");
  if (previous) return previous.request_key;
  const request_key = crypto.randomUUID();
  branches.set(chat, { signature, request_key });
  persist();
  return request_key;
}
export function clearBranchRequest(chat: string) {
  branches.delete(chat);
  persist();
}
export function clearConversationDraft(chat: string) {
  quotes.delete(chat);
  tags.delete(chat);
  messages.delete(chat);
  requests.delete(chat);
  attachments.delete(chat);
  branches.delete(chat);
  persist();
}
export function conversationDraftIDs() {
  return [
    ...new Set([...messages.keys(), ...requests.keys(), ...attachments.keys()]),
  ]
    .filter(Boolean)
    .slice(0, 100);
}
// Consume only the submitted text and attachments. New edits made while the
// request was in flight, including edits in a different chat, remain intact.
export function consumeSentDraft(chat: string, request: PendingSend) {
  if (messageDraft(chat).trim() === request.prompt) saveMessageDraft(chat, "");
  const submitted = new Set(request.attachments);
  saveAttachmentDraft(
    chat,
    attachmentDraft(chat).filter((ref) => !submitted.has(ref.id)),
  );
  savePendingSend(chat, null);
}
export function clearDrafts() {
  pendingSecret = false;
  clearTimeout(timer);
  forms.clear();
  formBaselines.clear();
  guardedForms.clear();
  formsChanged();
  messages.clear();
  tags.clear();
  quotes.clear();
  requests.clear();
  attachments.clear();
  branches.clear();
  try {
    storage?.removeItem(storageKey());
  } catch {}
}
if (typeof window !== "undefined") window.addEventListener("pagehide", persist);

export async function prepareClientDrafts(environment: string) {
  if (scope === environment) return;
  if (
    typeof window === "undefined" ||
    !window.faLoadDrafts ||
    !window.faSaveDrafts
  ) {
    configureDrafts(environment);
    return;
  }
  let raw = "";
  try {
    raw = await window.faLoadDrafts(environment);
  } catch {}
  if (scope === environment) return;
  const empty = '{"messages":[],"requests":[],"attachments":[]}';
  configureDrafts(environment, {
    getItem: () => raw || null,
    setItem: (_key, value) => {
      raw = value;
      void window.faSaveDrafts!(environment, value).catch(() => {});
    },
    removeItem: () => {
      raw = "";
      void window.faSaveDrafts!(environment, empty).catch(() => {});
    },
  });
}
