import { consumeLaunchKey } from "@/app/bootstrap";
import type { PublicSession } from "./types";
import { apiPath as publicAPIPath } from "../presentation/public-auth.mjs";

const key = consumeLaunchKey();
let csrf = "";
const webUI =
  !key &&
  location.protocol === "http:" &&
  !!document.querySelector('meta[name="freeagent-webui"]');
let session = "",
  challenge = "";
export const remote = webUI || location.protocol === "https:";
const clientID =
  (globalThis as typeof globalThis & { __freeagentClientID?: string })
    .__freeagentClientID || crypto.randomUUID();
export class APIError extends Error {
  constructor(
    message: string,
    public status: number,
    public code: string,
    public data: Record<string, unknown> = {},
  ) {
    super(message);
  }
}
export function apiPath(path: string): string {
  try {
    return publicAPIPath(path, remote);
  } catch {
    throw new APIError("此操作需要本机管理入口。", 403, "local_only");
  }
}
export function headers(
  extra: Record<string, string> = {},
  active = false,
): Record<string, string> {
  return remote
    ? {
        ...(webUI
          ? {
              "X-FreeAgent-WebUI": "1",
              "X-FreeAgent-Web-Session": session,
              "X-FreeAgent-Web-Challenge": challenge,
            }
          : {}),
        ...(csrf ? { "X-FreeAgent-CSRF": csrf } : {}),
        ...(active ? { "X-FreeAgent-Activity": "1" } : {}),
        "X-FreeAgent-Client": clientID,
        ...extra,
      }
    : { "X-FreeAgent-Key": key, "X-FreeAgent-Client": clientID, ...extra };
}
export function setCSRF(value: string) {
  csrf = value;
}
export async function api<T = Record<string, unknown>>(
  path: string,
  body?: unknown,
  method?: string,
  signal?: AbortSignal,
): Promise<T> {
  const response = await fetch(apiPath(path), {
    method: method || (body === undefined ? "GET" : "POST"),
    headers: headers(
      body === undefined ? {} : { "Content-Type": "application/json" },
      body !== undefined,
    ),
    credentials: "same-origin",
    cache: "no-store",
    signal,
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  if (webUI) {
    session = response.headers.get("X-FreeAgent-Web-Session") ?? session;
    challenge = response.headers.get("X-FreeAgent-Web-Challenge") ?? challenge;
    if (response.status === 401 || path === "public/logout") session = "";
  }
  if (remote && response.status === 401 && path !== "public/login") {
    setCSRF("");
    window.dispatchEvent(new Event("freeagent-auth-required"));
  }
  let data;
  try {
    data = await response.json();
  } catch {
    throw new APIError(
      response.status === 404
        ? "此接口不可用（HTTP 404），请确认已更新服务器版本后刷新页面。"
        : `服务器响应无法读取（HTTP ${response.status}），请重试。`,
      response.status,
      "invalid_response",
    );
  }
  if (!response.ok) {
    const failure = data && typeof data === "object" ? data : {};
    if (failure.code === "reauthentication_required")
      window.dispatchEvent(new Event("freeagent-reauthentication-required"));
    throw new APIError(
      failure.error || `请求未完成（HTTP ${response.status}）。`,
      response.status,
      failure.code || "request",
      failure,
    );
  }
  return data as T;
}
export async function publicSession(): Promise<PublicSession> {
  return api<PublicSession>("public/session", undefined, undefined, AbortSignal.timeout(15000));
}
export async function apiText(path: string): Promise<string> {
  const response = await fetch(apiPath(path), {
    headers: headers(),
    credentials: "same-origin",
    cache: "no-store",
  });
  if (!response.ok) {
    const value = await response.json().catch(() => ({}));
    throw new APIError(
      value.error || "读取日志失败。",
      response.status,
      value.code || "request",
    );
  }
  return response.text();
}
export async function login(
  username: string,
  password: string,
): Promise<PublicSession> {
  await publicSession();
  const info = await api<PublicSession>("public/login", { username, password });
  setCSRF(info.csrf || "");
  return info;
}
export async function upload(chat: string, file: File, inputModel?: string): Promise<unknown> {
  const response = await fetch(
    `/api/attachments?conversation_id=${encodeURIComponent(chat)}&name=${encodeURIComponent(file.name)}&request_key=${crypto.randomUUID()}${inputModel ? `&input_model=${encodeURIComponent(inputModel)}` : ""}`,
    {
      method: "POST",
      headers: headers({ "Content-Type": "application/octet-stream" }, true),
      body: file,
      credentials: "same-origin",
      cache: "no-store",
    },
  );
  const data = await response.json();
  if (!response.ok)
    throw new APIError(
      data.error || "附件上传失败。",
      response.status,
      data.code || "upload",
      data,
    );
  return data;
}
