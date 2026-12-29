import { ArrowRight } from "lucide-react";
import type { Environment, SpacePermission } from "@/lib/api/types";
import { Button } from "@/components/ui/button";
import {
  Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle,
} from "@/components/ui/dialog";
import { permissionLabels } from "./TurnOverview";

export function reviewAccess(space_id: string, space: SpacePermission, env: Environment) {
  const rev = env.control_revisions || {};
  const entrance = env.web_entrance || "";
  return {
    space_id, space, entrance,
    core: env.core_max_permission || "ask",
    limit: env.remote_max_permission || "",
    core_revision: rev["config.execution.set_permission"] || 1,
    space_revision: rev.spaces || 1,
    entry_revision: rev[entrance === "local_password" ? "config.local_web" : "config.public_web"] || 1,
  } as const;
}

export type AccessReview = ReturnType<typeof reviewAccess>;

export function FullAccessDialog({ review, title, onCancel, onConfirm }: {
  review: AccessReview;
  title: string;
  onCancel: () => void;
  onConfirm: () => void;
}) {
  const rows: [string, SpacePermission, string][] = [];
  const local = review.entrance === "local_password";
  if (review.space !== "full")
    rows.push(["空间权限", review.space, "此空间的所有对话"]);
  if (review.core !== "full")
    rows.push(["Core 上限", review.core, "此 Core 的所有入口；继承和高权限空间可能同时提权"]);
  if (review.limit && review.limit !== "full")
    rows.push([local ? "本机上限" : "公网上限", review.limit, local ? "所有空间的本机密码登录请求" : "所有空间的公网请求"]);
  const labels: Record<SpacePermission, string> = { ...permissionLabels, inherit: "继承 Core" };
  return (
    <Dialog open onOpenChange={(open) => { if (!open) onCancel(); }}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto border-border">
        <DialogHeader className="pr-6 text-left">
          <DialogTitle>启用完全访问</DialogTitle>
          <DialogDescription className="break-all">空间 · {title}</DialogDescription>
        </DialogHeader>
        <dl className="divide-y divide-border border-y border-border">
          {rows.map(([name, mode, impact]) => (
            <div key={name} className="grid gap-1 py-3 text-sm">
              <dt className="flex flex-wrap items-center justify-between gap-1 font-medium">
                <span>{name}</span>
                <span className="flex items-center gap-2 text-muted-foreground">
                  {labels[mode]}<ArrowRight size={14} aria-hidden />
                  <strong className="text-destructive">{permissionLabels.full}</strong>
                </span>
              </dt>
              <dd className="text-xs leading-5 text-muted-foreground">{impact}</dd>
            </div>
          ))}
        </dl>
        <p className="text-sm leading-6">
          已启用的命令可使用系统账号权限执行。已有任务不会提权。
        </p>
        <div className="flex flex-wrap justify-end gap-2">
          <Button variant="outline" onClick={onCancel}>取消</Button>
          <Button variant="destructive" onClick={onConfirm}>确认并应用</Button>
        </div>
      </DialogContent>
    </Dialog>
  );
}
