import { useState } from "react";
import { Button } from "@/components/ui/button";
import { Choice } from "@/components/Choice";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { api } from "@/lib/api/client";
import { Field } from "@/features/settings/shared";

export type CoreDefaults = {
  workspace_root: string;
  suggested_name: string;
  source_core_id: string;
  model_id: string;
  base_url: string;
  protocol: string;
  model_source: string;
};
export type CoreWizard = {
  id: string;
  hash: string;
  core_id: string;
  step: number;
  status: string;
  reason?: string;
  options: {
    name: string;
    workspace: string;
    workspace_root: string;
    reuse_provider: boolean;
    receiving: boolean;
    model_source: string;
    mailbox: string;
  };
  source: CoreDefaults;
};
const steps = [
  "创建独立实例",
  "启动 Core",
  "配置模型",
  "创建专用空间",
  "检查只读目录",
  "加入协作邮箱",
  "激活收发",
  "保存接单选择",
];

// Local administrators review concrete destinations before creating a Core.
// Hierarchy: name and destination first, progress second. Existing workbench
// typography, semantic surfaces, subtle borders and 4/8px rhythm are reused.
export function CreateCore({
  defaults,
  resume,
  onClose,
  onChanged,
  forRoom = false,
}: {
  defaults: CoreDefaults;
  resume?: CoreWizard;
  onClose: () => void;
  onChanged: (name?: string) => Promise<void>;
  forRoom?: boolean;
}) {
  const [name, setName] = useState(defaults.suggested_name);
  const [root, setRoot] = useState(defaults.workspace_root);
  const [custom, setCustom] = useState("");
  const [source, setSource] = useState(defaults.model_source);
  const [reuse, setReuse] = useState(Boolean(defaults.model_id));
  const [receiving, setReceiving] = useState(
    !forRoom && Boolean(defaults.model_id),
  );
  const [sample, setSample] = useState("");
  const [box, setBox] = useState("team");
  const [wizard, setWizard] = useState<CoreWizard | null>(resume ?? null);
  const [key] = useState(() => crypto.randomUUID());
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  async function preview() {
    setBusy(true);
    setError("");
    try {
      setWizard(
        await api<CoreWizard>("instances", {
          action: "wizard.preview",
          request_key: key,
          wizard: {
            name: name.trim(),
            workspace_root: root,
            workspace: custom,
            model_source: source,
            reuse_provider: reuse,
            receiving: receiving && reuse,
            mailbox: box,
            sample,
          },
        }),
      );
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }
  async function run() {
    if (!wizard || busy) return;
    setBusy(true);
    setError("");
    let current = wizard;
    try {
      while (current.step < 8) {
        current = await api<CoreWizard>("instances", {
          action: "wizard.step",
          id: current.id,
          hash: current.hash,
          step: current.step + 1,
        });
        setWizard(current);
        if (current.status === "paused") {
          setError(current.reason || "此步骤未完成，请重试。");
          break;
        }
      }
      await onChanged(current.options.name);
    } catch (e) {
      setError((e as Error).message + "；已完成步骤会保留，请沿用本向导继续。");
      await onChanged();
    } finally {
      setBusy(false);
    }
  }
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !busy) onClose();
      }}
    >
      <DialogContent
        className="management-dialog"
        onEscapeKeyDown={(e) => {
          if (busy) e.preventDefault();
        }}
        onInteractOutside={(e) => {
          if (busy) e.preventDefault();
        }}
      >
        <DialogHeader>
          <DialogTitle>
            {wizard?.status === "done" ? "Core 已创建" : "创建并接入 Core"}
          </DialogTitle>
          <DialogDescription>
            {forRoom
              ? "新成员使用独立工作区和凭据。创建后再确认入房和点名回复。"
              : "独立工作区和凭据，使用同一协作邮箱。当前 Core 无需重启。"}
          </DialogDescription>
        </DialogHeader>
        <div className="cw-form">
          {wizard ? (
            <>
              <dl className="cw-review">
                <dt>实例</dt>
                <dd>{wizard.options.name}</dd>
                <dt>工作区</dt>
                <dd>{wizard.options.workspace}</dd>
                <dt>模型</dt>
                <dd>
                  {wizard.options.reuse_provider
                    ? `${wizard.source.model_id} · ${wizard.source.base_url || "本机"}`
                    : "稍后独立配置"}
                </dd>
                <dt>邮箱</dt>
                <dd>{wizard.options.mailbox}</dd>
                <dt>接单</dt>
                <dd>
                  {wizard.options.receiving
                    ? "两项只读工具检查通过后开启"
                    : "保持关闭"}
                </dd>
              </dl>
              <ol className="cw-steps" aria-label="创建进度">
                {steps.map((s, i) => (
                  <li
                    key={s}
                    aria-current={i === wizard.step ? "step" : undefined}
                  >
                    <span>{i < wizard.step ? "✓" : i + 1}</span>
                    {s}
                    <small>
                      {i < wizard.step
                        ? "已完成"
                        : i === wizard.step
                          ? busy
                            ? "正在处理"
                            : "待处理"
                          : ""}
                    </small>
                  </li>
                ))}
              </ol>
              {wizard.status === "done" && (
                <p role="status">
                  {wizard.options.receiving
                    ? "已完成接入并开启只读接单，可返回会话发起核对。"
                    : "已接入；接单关闭，可在目标 Core 中配置模型或读取目录。"}
                </p>
              )}
            </>
          ) : (
            <>
              <Field label="实例名称">
                <input value={name} onChange={(e) => setName(e.target.value)} />
              </Field>
              <Field label="新实例工作区根目录">
                <input value={root} onChange={(e) => setRoot(e.target.value)} />
              </Field>
              <details>
                <summary>自定义工作区和样本</summary>
                <Field label="自定义工作区（可选）">
                  <input
                    value={custom}
                    onChange={(e) => {
                      setCustom(e.target.value);
                      setReceiving(false);
                    }}
                  />
                </Field>
                <Field
                  label="样本路径（相对工作区）"
                  hint="例如 reports/test.txt；自定义工作区不写入自检文件。"
                >
                  <input
                    value={sample}
                    onChange={(e) => setSample(e.target.value)}
                  />
                </Field>
              </details>
              <label className="check-line">
                <input
                  type="checkbox"
                  checked={reuse}
                  disabled={!defaults.model_id}
                  onChange={(e) => {
                    setReuse(e.target.checked);
                    if (!e.target.checked) setReceiving(false);
                  }}
                />
                复用当前默认 Provider 配置为独立副本
              </label>
              <p className="cw-note">
                {defaults.model_id
                  ? `${defaults.model_id} · ${defaults.base_url || "本机模型"} · ${defaults.protocol || "本机"}`
                  : "当前没有可复用的 Provider，创建后需在目标 Core 配置。"}
              </p>
              <Choice
                label="模型来源"
                value={source}
                onChange={setSource}
                options={[
                  ["local", "本机"],
                  ["official", "官方"],
                  ["relay", "中转"],
                ]}
              />
              <Field label="本机邮箱">
                <input value={box} onChange={(e) => setBox(e.target.value)} />
              </Field>
              <label className="check-line">
                <input
                  type="checkbox"
                  checked={receiving}
                  disabled={!reuse}
                  onChange={(e) => setReceiving(e.target.checked)}
                />
                检查通过后开启只读接单
              </label>
            </>
          )}
          {error && <p role="alert">{error}</p>}
        </div>
        <DialogFooter>
          <Button variant="ghost" disabled={busy} onClick={onClose}>
            {wizard?.status === "done"
              ? forRoom
                ? "返回讨论室"
                : "完成"
              : "关闭"}
          </Button>
          {wizard ? (
            wizard.status !== "done" && (
              <Button disabled={busy} onClick={() => void run()}>
                {busy
                  ? `正在处理第 ${Math.min(wizard.step + 1, 8)} 步…`
                  : wizard.step > 0 || wizard.status === "paused"
                    ? "继续此向导"
                    : "确认创建并接入"}
              </Button>
            )
          ) : (
            <Button
              disabled={busy || !source || !root}
              onClick={() => void preview()}
            >
              预览创建设置
            </Button>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
