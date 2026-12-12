import { useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { ChevronLeft, ChevronRight, Network } from "lucide-react";
export type TraceNode = {
  id: string;
  title: string;
  subtitle: string;
  icon: ReactNode;
  label: string;
  status: string;
  duration?: string;
  order?: number;
};

export function TraceCanvas({
  nodes,
  focus = "",
  hub,
  detail,
}: {
  nodes: TraceNode[];
  focus?: string;
  hub?: string;
  detail: (index: number) => ReactNode;
}) {
  const [selected, setSelected] = useState(focus);
  const inspector = useRef<HTMLElement>(null);
  const found = nodes.findIndex((n) => n.id === selected);
  const index = found < 0 ? nodes.length - 1 : found;
  const field = useRef<HTMLDivElement>(null);
  const current = nodes[index]?.id;
  useLayoutEffect(() => {
    const area = field.current;
    const node = area?.querySelector<HTMLElement>('[aria-pressed="true"]');
    if (!area || !node) return;
    const box = area.getBoundingClientRect(),
      bounds = node.getBoundingClientRect();
    if (bounds.top < box.top || bounds.bottom > box.bottom)
      area.scrollTop += bounds.top - box.top - (box.height - bounds.height) / 2;
  }, [current]);
  if (!nodes.length) return null;
  function choose(i: number, scroll = false) {
    setSelected(nodes[i].id);
    if (scroll && window.matchMedia("(max-width:760px)").matches) {
      inspector.current?.scrollIntoView({ block: "nearest" });
      inspector.current?.focus({ preventScroll: true });
    }
  }
  return (
    <div className="trace-canvas">
      <div ref={field} className="trace-field">
        <div className={hub ? "trace-fan" : "trace-path"}>
          {hub && (
            <strong className="trace-hub">
              <Network size={17} />
              {hub}
            </strong>
          )}
          <div className="trace-steps">
            {nodes.map((node, i) => (
              <button
                type="button"
                key={node.id}
                aria-pressed={index === i}
                title={[node.title, node.subtitle, node.label]
                  .filter(Boolean)
                  .join(" · ")}
                className={"trace-node activity-" + node.status}
                onClick={() => choose(i, true)}
              >
                <span>
                  {node.icon}
                  <strong>{node.title}</strong>
                  {!hub && (
                    <small>
                      #{String(node.order ?? i + 1).padStart(2, "0")}
                    </small>
                  )}
                </span>
                <code>{node.subtitle || "未记录"}</code>
                <span className="trace-meta">
                  <span className="activity-status">{node.label}</span>
                  <time>{node.duration}</time>
                </span>
              </button>
            ))}
          </div>
        </div>
      </div>
      <aside
        tabIndex={-1}
        ref={inspector}
        className="trace-inspector"
        aria-label="节点详情"
      >
        <header>
          <strong>节点详情</strong>
          <span>
            {index + 1} / {nodes.length}
          </span>
          <button
            aria-label="上一个节点"
            title="上一个节点"
            disabled={!index}
            onClick={() => choose(index - 1)}
          >
            <ChevronLeft size={16} />
          </button>
          <button
            aria-label="下一个节点"
            title="下一个节点"
            disabled={index === nodes.length - 1}
            onClick={() => choose(index + 1)}
          >
            <ChevronRight size={16} />
          </button>
        </header>
        <div className="trace-detail" key={nodes[index].id}>
          {detail(index)}
        </div>
      </aside>
    </div>
  );
}
