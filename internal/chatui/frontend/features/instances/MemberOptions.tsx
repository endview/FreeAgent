import { Choice } from "@/components/Choice";
import type { Assistant } from "./RoomAssistants";

export type Options = {
  model?: string;
  effort?: string;
  mode?: string;
  tier?: string;
  fallback?: string;
  budget_usd?: number;
  role?: string;
  history?: number;
  history_off?: boolean;
  timeout?: number;
  search_off?: boolean;
  work?: boolean;
};
export type ModelChoice = { id: string; name: string; efforts?: string[] };
export const maxReminderSeconds = 3600;

export function MemberOptions({
  a,
  models,
  onChange,
  discover,
}: {
  a: Assistant;
  models?: ModelChoice[];
  onChange: (v: Options) => void;
  discover: (model: string) => void;
}) {
  const o = a.options || {};
  const change = (v: Options) => onChange({ ...o, ...v });
  const claude = a.kind === "claude";
  const choices = models?.length
    ? models
    : claude
      ? ["sonnet", "opus", "haiku"].map((id) => ({ id, name: id }))
      : [];
  const effort =
    models?.find((m) => m.id === o.model)?.efforts ??
    (claude ? ["low", "medium", "high", "xhigh", "max"] : []);
  const model = (id: string) => {
    change({ model: id, effort: "" });
    if (a.kind === "agy") discover(id);
  };
  const names: Record<string, string> = {
    low: "低",
    medium: "中",
    high: "高",
    xhigh: "极高",
    max: "最高",
    none: "关闭",
    minimal: "最低",
  };
  return (
    <div className="member-settings">
      <label>
        模型
        {choices.length ? (
          <Choice
            label={a.name + " 模型"}
            value={o.model || "default"}
            options={[
              ["default", "官方默认"],
              ...choices.map((m) => [m.id, m.name] as [string, string]),
            ]}
            onChange={(v) => model(v === "default" ? "" : v)}
          />
        ) : (
          <input
            aria-label={a.name + " 模型"}
            value={o.model || ""}
            maxLength={128}
            placeholder="官方默认 · 可填模型 ID"
            onChange={(e) => change({ model: e.target.value, effort: "" })}
          />
        )}
      </label>
      <label>
        思考强度
        <Choice
          label={a.name + " 思考强度"}
          value={o.effort || "default"}
          options={[
            ["default", "自动"],
            ...Array.from(
              new Set([...effort, ...(o.effort ? [o.effort] : [])]),
            ).map((v) => [v, names[v.toLowerCase()] || v] as [string, string]),
          ]}
          onChange={(v) => change({ effort: v === "default" ? "" : v })}
        />
      </label>
      <label className="check-line">
        <input
          type="checkbox"
          checked={!!o.work}
          onChange={(e) => change({ work: e.target.checked })}
        />
        允许工作任务
      </label>
      <details>
        <summary>上下文与高级设置</summary>
        <div className="member-settings">
          <label>
            上下文
            <Choice
              label="成员上下文"
              value={o.history_off ? "off" : o.history ? "custom" : "inherit"}
              options={[
                ["inherit", "继承房间 · 最多 50 条"],
                ["custom", "自定义条数"],
                ["off", "仅本条"],
              ]}
              onChange={(v) =>
                change({
                  history_off: v === "off",
                  history: v === "custom" ? o.history || 50 : undefined,
                })
              }
            />
          </label>
          {!o.history_off && !!o.history && (
            <label>
              历史消息条数
              <input
                type="number"
                min={1}
                max={50}
                value={o.history}
                onChange={(e) =>
                  change({
                    history: Math.max(1, Math.min(50, Number(e.target.value))),
                  })
                }
              />
            </label>
          )}
          <label>
            超时提醒（秒）
            <input
              type="number"
              min={30}
              max={maxReminderSeconds}
              value={o.timeout ?? maxReminderSeconds}
              onChange={(e) => change({ timeout: Number(e.target.value) })}
            />
          </label>
          {claude && (
            <>
              <label>
                备用模型
                <input
                  value={o.fallback || ""}
                  placeholder="不启用"
                  maxLength={128}
                  onChange={(e) => change({ fallback: e.target.value })}
                />
              </label>
              <label>
                预算上限（美元）
                <input
                  type="number"
                  min={0}
                  max={100}
                  placeholder="默认"
                  value={o.budget_usd || ""}
                  onChange={(e) =>
                    change({ budget_usd: Number(e.target.value) })
                  }
                />
              </label>
            </>
          )}
          {a.kind === "agy" && (
            <label>
              执行模式
              <Choice
                label="执行模式"
                value={o.mode || "default"}
                options={[
                  ["default", "默认"],
                  ["plan", "计划"],
                ]}
                onChange={(mode) =>
                  change({ mode: mode === "default" ? "" : mode })
                }
              />
            </label>
          )}
          {a.kind === "codex" && (
            <label>
              服务等级
              <Choice
                label="服务等级"
                value={o.tier || "default"}
                options={[
                  ["default", "默认"],
                  ["fast", "Fast"],
                  ["flex", "Flex"],
                ]}
                onChange={(tier) =>
                  change({ tier: tier === "default" ? "" : tier })
                }
              />
            </label>
          )}
          <label className="check-line">
            <input
              type="checkbox"
              checked={!o.search_off}
              onChange={(e) => change({ search_off: !e.target.checked })}
            />
            允许联网检索
          </label>
          <label className="col-span-full">
            讨论角色（房间可见）
            <input
              value={o.role || ""}
              maxLength={240}
              onChange={(e) => change({ role: e.target.value })}
            />
          </label>
        </div>
      </details>
    </div>
  );
}
