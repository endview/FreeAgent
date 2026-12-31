import { useEffect, useRef, useState } from "react";
import {
  AudioLines,
  FileSearch,
  Mic,
  ScanText,
  Globe,
  Search,
  Square,
  ArrowDownToLine,
  Send,
  Sparkles,
} from "lucide-react";
import {
  Dialog,
  DialogContent,
  DialogTitle,
  DialogHeader,
  DialogDescription,
} from "@/components/ui/dialog";
import { Button } from "@/components/ui/button";
import { headers } from "@/lib/api/client";

const jobs = [
  [
    "document",
    "图文问答",
    FileSearch,
    ".pdf,.ppt,.pptx,.doc,.docx,.png,.jpg,.jpeg",
    "对文档的提问",
  ],
  [
    "ocr",
    "文字识别",
    ScanText,
    ".pdf,.ppt,.pptx,.doc,.docx,.png,.jpg,.jpeg",
    "",
  ],
  [
    "images",
    "图片搜索",
    Search,
    "image/png,image/jpeg,image/webp",
    "搜图关键词或参考图",
  ],
  ["fetch", "阅读链接", Globe, "", "https://"],
  ["asr", "语音转写", Mic, ".wav,.ogg,.opus", ""],
  ["tts", "朗读", AudioLines, "", "要朗读的内容"],
] as const;

async function playSpeech(
  audio: AudioContext,
  response: Response,
  signal: AbortSignal,
) {
  const reader = response.body?.getReader();
  if (!reader) throw Error("没有收到音频流");
  let next = 0,
    tail: number | undefined;
  let last: Promise<void> | undefined;
  while (!signal.aborted) {
    const { done, value } = await reader.read();
    if (done) break;
    let data = value;
    if (tail !== undefined) {
      data = new Uint8Array(value.length + 1);
      data[0] = tail;
      data.set(value, 1);
    }
    tail = data.length % 2 ? data[data.length - 1] : undefined;
    const samples = Math.floor(data.length / 2);
    if (!samples) continue;
    const pcm = new DataView(data.buffer, data.byteOffset, data.length);
    const buf = audio.createBuffer(1, samples, 24000);
    const channel = buf.getChannelData(0);
    for (let i = 0; i < samples; i++)
      channel[i] = pcm.getInt16(2 * i, true) / 32768;
    const source = audio.createBufferSource();
    source.buffer = buf;
    source.connect(audio.destination);
    last = new Promise<void>((done) => {
      source.onended = () => done();
    });
    next = Math.max(next, audio.currentTime + 0.03);
    source.start(next);
    next += buf.duration;
    while (!signal.aborted && next - audio.currentTime > 4)
      await new Promise((done) => setTimeout(done, 100));
  }
  if (signal.aborted) return;
  if (!last || tail !== undefined) throw Error("音频未完整返回");
  await Promise.race([
    last,
    new Promise<void>((done) =>
      signal.addEventListener("abort", () => done(), { once: true }),
    ),
  ]);
}

export function DeepSeekTools({
  model,
  flash,
  draft,
  insert,
}: {
  model: string;
  flash: boolean;
  draft: string;
  insert: (text: string) => void;
}) {
  const [open, setOpen] = useState(false);
  const [tab, choose] = useState(flash ? 0 : 1);
  const [action, label, , accept, placeholder] = jobs[tab];
  const [file, pick] = useState<File>();
  const [text, edit] = useState("");
  const [answer, show] = useState("");

  const [error, fail] = useState("");
  const [busy, setBusy] = useState(false);
  const ref = useRef<AbortController | null>(null);
  useEffect(() => () => ref.current?.abort(), []);

  function clear() {
    ref.current?.abort();
    ref.current = null;
    setBusy(false);
    pick(undefined);
    show("");
    fail("");
  }
  async function run() {
    if (ref.current) return;
    if (file && file.size > (action === "asr" ? 8 : 16) * 1024 * 1024) {
      fail("文件超过大小限制。");
      return;
    }
    const control = new AbortController();
    ref.current = control;
    fail("");
    show("");
    setBusy(true);
    let audio: AudioContext | undefined;
    try {
      if (action === "tts") {
        audio = new AudioContext();
        await audio.resume();
      }
      const body = new FormData();
      body.append("model", model);
      body.append("action", action);
      if (file) body.append("file", file);
      if (placeholder) body.append("text", text);
      const r = await fetch("/api/attachments/deepseek", {
        method: "POST",
        headers: headers(
          { "X-FreeAgent-DeepSeek": "confirmed", "X-FreeAgent-Audio": "pcm" },
          true,
        ),
        body,
        signal: control.signal,
        cache: "no-store",
        credentials: "same-origin",
      });
      if (!r.ok) {
        const e = await r.json();
        throw Error(
          e.message || e.error?.message || "请求未完成，请核对当前服务和凭据。",
        );
      }
      if (audio) {
        await playSpeech(audio, r, control.signal);
      } else {
        const result = await r.json();
        if (!control.signal.aborted) show(result.text);
      }
    } catch (e) {
      if (!control.signal.aborted) fail((e as Error).message);
    } finally {
      if (audio) void audio.close();
      if (ref.current === control) {
        ref.current = null;
        setBusy(false);
      }
    }
  }
  return (
    <>
      <button
        type="button"
        title="DeepSeek · 文件、搜图与语音"
        aria-label="DeepSeek 工具"
        onClick={() => {
          edit(draft);
          setOpen(true);
        }}
      >
        <Sparkles size={18} />
      </button>
      <Dialog
        open={open}
        onOpenChange={(v) => {
          if (!v) clear();
          setOpen(v);
        }}
      >
        <DialogContent className="max-h-[88dvh] overflow-y-auto">
          <DialogHeader>
            <DialogTitle>DeepSeek 工具</DialogTitle>
            <DialogDescription>
              {model} ·{" "}
              {action === "document"
                ? "文档上传后请求删除，最长保留 1 小时"
                : "仅提交本次选定的内容"}
            </DialogDescription>
          </DialogHeader>
          <div className="grid grid-cols-3 gap-2">
            {jobs.map(([id, title, Icon], i) => (
              <Button
                key={id}
                type="button"
                variant={tab === i ? "default" : "outline"}
                aria-pressed={tab === i}
                disabled={busy || (!flash && i === 0)}
                onClick={() => {
                  clear();
                  choose(i);
                  edit(draft);
                }}
              >
                <Icon />
                {title}
              </Button>
            ))}
          </div>
          {accept && (
            <input
              disabled={busy}
              key={action}
              className="min-w-0 w-full text-sm"
              type="file"
              accept={accept}
              aria-label={label + "文件"}
              onChange={(e) => pick(e.target.files?.[0])}
            />
          )}
          {placeholder && (
            <textarea
              disabled={busy}
              aria-label={label}
              placeholder={placeholder}
              value={text}
              onChange={(e) => edit(e.target.value)}
              className="w-full min-h-24 rounded-md border bg-background p-3 text-sm"
            />
          )}
          {error && (
            <p role="alert" className="text-sm text-destructive">
              {error}
            </p>
          )}
          {answer && (
            <textarea
              readOnly
              aria-label="结果"
              className="min-h-40 w-full rounded-md border bg-background p-3 text-sm"
              value={answer}
            />
          )}

          <div className="flex flex-wrap gap-2 justify-end">
            {answer && (
              <Button
                type="button"
                variant="outline"
                onClick={() => {
                  insert(answer);
                  clear();
                  setOpen(false);
                }}
              >
                <ArrowDownToLine />
                放入草稿
              </Button>
            )}
            {busy ? (
              <Button
                type="button"
                variant="outline"
                onClick={() => ref.current?.abort()}
              >
                <Square />
                停止
              </Button>
            ) : (
              <Button
                type="button"
                disabled={
                  action === "images"
                    ? !file && !text.trim()
                    : accept
                      ? !file
                      : !text.trim()
                }
                onClick={() => void run()}
              >
                <Send />
                发送给 DeepSeek · {label}
              </Button>
            )}
          </div>
        </DialogContent>
      </Dialog>
    </>
  );
}
