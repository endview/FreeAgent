import { useEffect, useState } from "react";
import { QrCode, X } from "lucide-react";
import { Button } from "@/components/ui/button";
import { api } from "@/lib/api/client";

type Scan = {
  id: string;
  image: string;
  status: string;
  application_id?: string;
  name?: string;
};
export function WeixinLogin({
  connected,
}: {
  connected: (app: string, key: string, name: string) => void;
}) {
  const [scan, setScan] = useState<Scan>();
  const [busy, setBusy] = useState(false);
  const [code, setCode] = useState("");
  const [error, setError] = useState("");
  async function start() {
    setBusy(true);
    setError("");
    setCode("");
    try {
      setScan(await api<Scan>("channels/weixin/login", {}));
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }
  const [verification, submit] = useState("");
  useEffect(() => {
    if (!scan || (scan.status === "need_verifycode" && !verification)) return;
    let disposed = false;
    const timer = setTimeout(
      async () => {
        try {
          const next = await api<Scan>("channels/weixin/login", {
            id: scan.id,
            code: verification || undefined,
          });
          if (disposed) return;
          submit("");
          if (next.status === "confirmed" && next.application_id && next.name) {
            setScan(undefined);
            connected(next.application_id, next.id, next.name);
            return;
          }
          if (
            ![
              "scaned",
              "scaned_but_redirect",
              "wait",
              "need_verifycode",
            ].includes(next.status)
          )
            throw new Error(
              next.status === "binded_redirect"
                ? "微信已绑定其他服务，请先在微信中处理绑定。"
                : "二维码已失效，请重新扫码。",
            );
          setScan({ ...scan, status: next.status });
        } catch (e) {
          if (!disposed) {
            setError((e as Error).message);
            setScan(undefined);
            submit("");
          }
        }
      },
      verification ? 0 : 1500,
    );
    return () => {
      disposed = true;
      clearTimeout(timer);
    };
  }, [scan, verification]);
  return (
    <div className="flex flex-col items-start gap-2">
      {!scan ? (
        <Button
          type="button"
          disabled={busy}
          variant="outline"
          onClick={() => void start()}
        >
          <QrCode /> {busy ? "正在获取…" : "微信扫码登录"}
        </Button>
      ) : (
        <>
          <img
            width={220}
            height={220}
            src={scan.image}
            alt="微信 ClawBot 登录二维码"
          />
          <div className="flex items-center gap-2">
            <span role="status">
              {scan.status === "wait"
                ? "等待微信扫码"
                : scan.status === "need_verifycode"
                  ? "输入微信验证码"
                  : "已扫码，等待手机确认"}
            </span>
            <Button
              type="button"
              variant="ghost"
              title="取消扫码"
              aria-label="取消扫码"
              onClick={() => {
                setScan(undefined);
                submit("");
                setCode("");
              }}
            >
              <X />
            </Button>
          </div>
          {scan.status === "need_verifycode" && (
            <div className="flex gap-2">
              <input
                aria-label="微信验证码"
                autoComplete="one-time-code"
                type="password"
                maxLength={16}
                value={code}
                onChange={(e) => setCode(e.target.value)}
              />
              <Button
                type="button"
                disabled={!code || !!verification}
                onClick={() => {
                  submit(code);
                  setCode("");
                }}
              >
                验证
              </Button>
            </div>
          )}
        </>
      )}
      {error && <span role="alert">{error}</span>}
    </div>
  );
}
