import { useState } from "react";
import { Search, X } from "lucide-react";
import "./resource-list.css";

type Filter<T> = [string, (item: T) => boolean];

export function useResourceList<T>(
  items: T[],
  label: string,
  searchText: (item: T) => string,
  filters: Filter<T>[] = [],
) {
  const [query, setQuery] = useState("");
  const [filter, setFilter] = useState("全部");
  const normalized = query.trim().toLowerCase();
  const choices: Filter<T>[] = [["全部", () => true], ...filters];
  const matching = normalized
    ? items.filter((item) =>
        searchText(item).toLowerCase().includes(normalized),
      )
    : items;
  const selected = choices.find(([name]) => name === filter) ?? choices[0];
  const rows = matching.filter(selected[1]);
  function reset() {
    setQuery("");
    setFilter("全部");
  }
  const controls = (items.length > 3 || query || filter !== "全部") && (
    <>
      <div className="resource-toolbar">
        <div
          role="group"
          aria-label={label + "筛选"}
          className="resource-filters"
        >
          {choices.map(([name, accepts]) => (
            <button
              key={name}
              type="button"
              aria-pressed={selected[0] === name}
              onClick={() => setFilter(name)}
            >
              {name}
              <span>{matching.filter(accepts).length}</span>
            </button>
          ))}
        </div>
        <div className="resource-search">
          <Search size={15} aria-hidden="true" />
          <input
            aria-label={"搜索" + label}
            placeholder={"搜索 " + label}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
          />
          {query && (
            <button
              type="button"
              title="清除搜索"
              aria-label="清除搜索"
              onClick={() => setQuery("")}
            >
              <X size={15} />
            </button>
          )}
        </div>
      </div>
      {!rows.length && (
        <div className="resource-missing" role="status">
          没有匹配项
          <button type="button" onClick={reset}>
            清除筛选
          </button>
        </div>
      )}
    </>
  );
  return { rows, controls, reset };
}
