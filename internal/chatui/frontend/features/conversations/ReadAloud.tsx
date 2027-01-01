import { useEffect, useRef, useState } from "react";
import { Square, Volume2 } from "lucide-react";
import { headers } from "@/lib/api/client";
import { report } from "@/lib/store/runtime";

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

export function ReadAloud({ model, text }: { model: string; text: string }) {
  const active = useRef<AbortController | null>(null);
  const [playing, setPlaying] = useState(false);
  useEffect(() => () => active.current?.abort(), [model, text]);
  async function speak() {
    if (active.current) {
      active.current.abort();
      return;
    }
    const controller = new AbortController();
    active.current = controller;
    setPlaying(true);
    let audio: AudioContext | undefined;
    try {
      audio = new AudioContext();
      await audio.resume();
      for (const part of text.match(/.{1,8000}/gsu) || []) {
        const body = new FormData();
        body.append("model", model);
        body.append("action", "tts");
        body.append("text", part);
        const response = await fetch("/api/attachments/deepseek", {
          method: "POST",
          headers: headers(
            { "X-FreeAgent-DeepSeek": "confirmed", "X-FreeAgent-Audio": "pcm" },
            true,
          ),
          body,
          signal: controller.signal,
          cache: "no-store",
          credentials: "same-origin",
        });
        if (!response.ok) {
          const e = await response.json();
          throw Error(
            e.message ||
              e.error?.message ||
              "朗读未完成，请检查当前模型和凭据。",
          );
        }
        await playSpeech(audio, response, controller.signal);
        if (controller.signal.aborted) break;
      }
    } catch (error) {
      if (!controller.signal.aborted) report(error);
    } finally {
      if (audio) void audio.close();
      active.current = null;
      setPlaying(false);
    }
  }
  const label = playing ? "停止朗读" : "朗读回复";
  return (
    <button
      type="button"
      onClick={() => void speak()}
      aria-label={label}
      title={playing ? label : "使用 DeepSeek 朗读这条回复"}
      aria-pressed={playing}
    >
      {playing ? <Square size={16} /> : <Volume2 size={16} />}
    </button>
  );
}
