import { FileText, ShieldCheck } from "lucide-react";
import type { Confirmation } from "@/lib/api/types";
import { Button } from "@/components/ui/button";
import { diffLines } from "../lib/presentation/diff.mjs";

export function ApprovalView({
  preview,
  busy = false,
  error = "",
  ready = true,
  onDecide,
  onRetry,
  onEnd,
}: {
  preview: Confirmation | null;
  busy?: boolean;
  error?: string;
  ready?: boolean;
  onDecide: (approved: boolean) => void;
  onRetry?: () => void;
  onEnd?: () => void;
}) {
  const channelDecision =
    preview?.required_entry === "telegram_requester" &&
    !preview?.control_operation_id;
  const item = preview?.items?.length === 1 ? preview.items[0] : null;
  const creation =
    preview?.tool === "file_create" && !preview.control_operation_id &&
    item?.kind === "file_create" && item.new && !item.old && !item.fields &&
    /^[a-f0-9]{64}$/.test(item.sha256 || "") &&
    preview.preview === `${item.target}\nCREATE (must not exist)\nSHA-256: ${item.sha256}\n+++ content\n${item.new}\n\n`
      ? item : null;
  return (
    <section className="approval-card" aria-label="待确认操作">
      <div className="approval-heading">
        <div className="approval-icon">
          <FileText size={18} />
        </div>
        <div>
          <strong>
            {creation ? "新建文件" : preview?.control_operation_id
              ? "确认产品设置变更"
              : "确认本次工具操作"}
          </strong>
          <p>
            {channelDecision
              ? "请由原请求人在 Telegram 原卡确认。本机可以停止本轮。"
              : "批准仅绑定下方内容与当前版本"}
          </p>
        </div>
        <span className="risk-label">
          {creation ? "待确认" : preview?.tool || (error ? "预览未就绪" : "等待预览")}
        </span>
      </div>
      {creation ? (
        <>
          <div className="approval-preview file-proposal">
            <strong>{creation.target}</strong>
            <span>仅当文件不存在时创建</span>
            <pre className="diff-add">{creation.new}</pre>
          </div>
          <details className="approval-item">
            <summary>原始预览与 SHA-256</summary>
            <pre>{preview?.preview}</pre>
          </details>
        </>
      ) : (
        <>
      <pre className="approval-preview">
        {preview?.preview ||
          (error
            ? "未能取得操作预览，尚未执行本次待确认操作。"
            : "正在读取精确变更…")}
      </pre>
      {preview?.items?.map((item, index) => (
        <details className="approval-item" key={index} open={index === 0}>
          <summary>
            {item.kind} · {item.target}
          </summary>
          {["file_edit", "file_create", "file_delete", "setting"].includes(
            item.kind,
          ) && <Diff oldText={item.old || ""} newText={item.new || ""} />}
          <dl>
            {Object.entries(item.fields || {}).map(([name, value]) => (
              <div key={name}>
                <dt>{name}</dt>
                <dd>
                  <pre>{value}</pre>
                </dd>
              </div>
            ))}
          </dl>
        </details>
      ))}
        </>
      )}
      {error && (
        <p className="inline-error" role="alert">
          {error}
        </p>
      )}
      <div className="approval-footer">
        <span>
          <ShieldCheck size={14} />
          内容变化后重新确认
        </span>
        {error && onRetry && (
          <Button variant="outline" disabled={busy} onClick={onRetry}>
            重新读取预览
          </Button>
        )}
        {(error || channelDecision) && onEnd && (
          <Button variant="ghost" disabled={busy} onClick={onEnd}>
            结束任务
          </Button>
        )}
        {!channelDecision && (
          <Button
            variant="ghost"
            disabled={busy || !preview}
            onClick={() => onDecide(false)}
          >
            拒绝
          </Button>
        )}
        {!channelDecision && (
          <Button
            disabled={busy || !preview || !ready}
            onClick={() => onDecide(true)}
          >
            批准并继续
          </Button>
        )}
      </div>
    </section>
  );
}
function Diff({ oldText, newText }: { oldText: string; newText: string }) {
  const diff = diffLines(oldText, newText);
  return diff.bounded ? (
    <div className="approval-diff">
      <pre className="diff-remove">{oldText}</pre>
      <pre className="diff-add">{newText}</pre>
    </div>
  ) : (
    <pre className="approval-diff">
      {(diff.lines || []).map(
        (line: { kind: string; text: string }, index: number) => (
          <span key={index} className={"diff-" + line.kind}>
            {line.kind === "remove" ? "-" : line.kind === "add" ? "+" : " "}
            {line.text}
            {"\n"}
          </span>
        ),
      )}
    </pre>
  );
}
