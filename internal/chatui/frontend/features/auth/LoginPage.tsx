import { useEffect, useState, type FormEvent } from "react";
import {
  ArrowRight,
  ChevronDown,
  Eye,
  EyeOff,
  LockKeyhole,
  UserRound,
  Sun,
  Moon,
  Globe,
  LoaderCircle,
} from "lucide-react";
import { Button } from "@/components/ui/button";
import "@/styles/login.css";

export function LoginPage({
  light,
  onToggleTheme,
  username,
  onUsernameChange,
  password,
  onPasswordChange,
  error,
  busy,
  onSubmit,
}: {
  light: boolean;
  onToggleTheme: () => void;
  username: string;
  onUsernameChange: (value: string) => void;
  password: string;
  onPasswordChange: (value: string) => void;
  error: string;
  busy: boolean;
  onSubmit: (event: FormEvent<HTMLFormElement>) => void;
}) {
  const [visible, setVisible] = useState(false);
  useEffect(() => {
    if (busy) setVisible(false);
  }, [busy]);
  return (
    <main className="login-page">
      <button
        type="button"
        className="login-theme"
        aria-label="切换主题"
        title={light ? "切换至深色" : "切换至浅色"}
        onClick={onToggleTheme}
      >
        {light ? <Moon size={18} /> : <Sun size={18} />}
      </button>
      <section className="login-entry" aria-labelledby="login-title">
        <header>
          <h1 id="login-title">
            <span className="brand-symbol" aria-hidden="true">
              <span />
              <span />
              <span />
            </span>
            <span translate="no">FreeAgent</span>
            <span className="sr-only">登录工作台</span>
          </h1>
          <div className="login-host" title={window.location.host}>
            <Globe size={14} aria-hidden="true" />
            <bdi translate="no">{window.location.host}</bdi>
          </div>
        </header>
        <form onSubmit={onSubmit} aria-busy={busy}>
          <label htmlFor="login-username">用户名</label>
          <div className="login-field">
            <UserRound size={17} aria-hidden="true" />
            <input
              id="login-username"
              name="username"
              autoComplete="username"
              autoCapitalize="none"
              maxLength={64}
              spellCheck={false}
              required
              value={username}
              onChange={(event) => onUsernameChange(event.target.value)}
              readOnly={busy}
            />
          </div>
          <label htmlFor="login-password">管理员密码</label>
          <div className="login-field">
            <LockKeyhole size={17} aria-hidden="true" />
            <input
              id="login-password"
              name="password"
              type={visible ? "text" : "password"}
              autoComplete="current-password"
              autoCapitalize="none"
              spellCheck={false}
              required
              value={password}
              onChange={(event) => onPasswordChange(event.target.value)}
              placeholder="输入管理员密码"
              aria-describedby={error ? "login-feedback" : undefined}
              readOnly={busy}
            />
            <button
              type="button"
              className="login-password-toggle"
              disabled={busy}
              aria-label={visible ? "隐藏密码" : "显示密码"}
              title={visible ? "隐藏密码" : "显示密码"}
              aria-pressed={visible}
              onClick={() => setVisible((value) => !value)}
            >
              {visible ? (
                <EyeOff size={19} aria-hidden="true" />
              ) : (
                <Eye size={19} aria-hidden="true" />
              )}
            </button>
          </div>
          {error && (
            <p id="login-feedback" className="login-feedback" role="alert">
              {error}
            </p>
          )}
          <Button type="submit" className="login-enter" disabled={busy}>
            {busy ? (
              <>
                <LoaderCircle size={17} className="spin" aria-hidden="true" />
                正在登录…
              </>
            ) : (
              <>
                进入工作台
                <ArrowRight size={18} aria-hidden="true" />
              </>
            )}
          </Button>
        </form>
        <details className="login-assistance">
          <summary>
            无法登录？
            <ChevronDown size={14} aria-hidden="true" />
          </summary>
          <p>
            请核对用户名和密码，并允许此站点使用
            Cookie。若已触发登录限制，请稍后重试。
          </p>
          <p>忘记密码，请联系此实例管理员。</p>
        </details>
      </section>
    </main>
  );
}
