#!/usr/bin/env bash
set -uo pipefail

REPORT_FILE="${1:-coupling-audit-report.md}"
MODULE_PATH="$(go list -m 2>/dev/null || echo "")"

if [[ -z "$MODULE_PATH" ]]; then
  echo "Error: 未检测到 go.mod，请在 Go 仓库根目录运行。" >&2
  exit 1
fi

# 通用安全执行器：避免 grep 无匹配时异常退出，并截断超长输出
run_probe() {
  local max_lines="${1:-80}"
  shift
  local out
  out="$("$@" 2>/dev/null || true)"
  if [[ -z "$out" ]]; then
    echo "_未命中_"
    return
  fi
  local total
  total="$(printf '\%s\n' "$out" | wc -l | tr -d ' ')"
  echo '```text'
  printf '%s\n' "$out" | head -n "$max_lines"
  if (( total > max_lines )); then
    echo "... (已截断，共 ${total} 行，完整结果请查看或本地运行)"
  fi
  echo '```'
}

# 生成报告头
{
  echo "# FreeAgent 代码库耦合债务审计报告"
  echo ""
  echo "- **Module**: \`${MODULE_PATH}\`"
  echo "- **Commit**: \`$(git rev-parse --short HEAD 2>/dev/null || echo unknown)\`"
  echo "- **生成时间**: \`$(date -u '+%Y-%m-%d %H:%M:%S UTC')\`"
  echo ""
} > "$REPORT_FILE"

# ---------------------------------------------------------
# 1. 包依赖红线检查（反向依赖 & 渠道直连存储）
# ---------------------------------------------------------
DEPS_RAW="$(go list -f '{{.ImportPath}}|{{join .Imports ","}}' ./internal/... 2>/dev/null || true)"

REVERSE_HITS=""
CHANNEL_DB_HITS=""
GOD_PKGS=""

while IFS='|' read -r pkg imports; do
  [[ -z "$pkg" ]] && continue
  short_pkg="${pkg#${MODULE_PATH}/}"

  # 只看模块内部依赖
  internal_deps="$(echo "$imports" | tr ',' '\n' | grep "^${MODULE_PATH}/" \vert{} sed "s\vert{}^${MODULE_PATH}/||" || true)"
  dep_count="$(printf '%s\n' "$internal_deps" \vert{} sed '/^$/d' | wc -l | tr -d ' ')"

  # 扇出过高的包（依赖超过 8 个内部包，疑似 God Package）
  if (( dep_count >= 8 )); then
    GOD_PKGS+="- \`${short_pkg}\` 依赖了 **${dep_count}** 个内部包"$'\n'
  fi

  # 红线 A：核心层（harness/core/agent/runtime）反向依赖渠道/前端层
  if [[ "$short_pkg" =~ internal/(harness|core|agent|runtime) ]]; then
    bad="$(printf '\%s\n' "$internal_deps" | grep -E '(channel|telegram|feishu|lark|qq|webui|http|api|server)' || true)"
    if [[ -n "$bad" ]]; then
      REVERSE_HITS+="- \`${short_pkg}\` -> $(echo "$bad" \vert{} tr '\n' ' ')"$'\n'
    fi
  fi

  # 红线 B：渠道层绕过核心层直连数据库/存储层
  if [[ "$short_pkg" =~ internal/(channel|channels|im|telegram|feishu|lark|qq|bot) ]]; then
    bad="$(printf '\%s\n' "$internal_deps" | grep -E '(db|database|store|storage|postgres|pg|repo|sql)' || true)"
    if [[ -n "$bad" ]]; then
      CHANNEL_DB_HITS+="- \`${short_pkg}\` -> $(echo "$bad" \vert{} tr '\n' ' ')"$'\n'
    fi
  fi
done <<< "$DEPS_RAW"

{
  echo "## 1. 包依赖拓扑与架构红线"
  echo ""
  echo "### 1.1 核心层反向依赖渠道/接口层"
  [[ -n "$REVERSE_HITS" ]] && printf '\%s\n' "$REVERSE_HITS" || echo "_未检测到明显反向依赖_"
  echo ""
  echo "### 1.2 渠道层疑似绕过门面直连存储层"
  [[ -n "$CHANNEL_DB_HITS" ]] && printf '\%s\n' "$CHANNEL_DB_HITS" || echo "_未检测到明显直连存储_"
  echo ""
  echo "### 1.3 高扇出包（内部依赖 >= 8，疑似 God Package）"
  [[ -n "$GOD_PKGS" ]] && printf '\%s\n' "$GOD_PKGS" || echo "_无_"
  echo ""
  echo "<details><summary>展开完整 internal 包依赖矩阵</summary>"
  echo ""
  echo '```text'
  while IFS='|' read -r pkg imports; do
    [[ -z "$pkg" ]] && continue
    short_pkg="${pkg#${MODULE_PATH}/}"
    internal_deps="$(echo "$imports" | tr ',' '\n' | grep "^${MODULE_PATH}/" | sed "s|^${MODULE_PATH}/||" | paste -sd ', ' - || true)"
    printf "%-42s => %s\n" "$short_pkg" "${internal_deps:-<none>}"
  done <<< "$DEPS_RAW"
  echo '```'
  echo "</details>"
  echo ""
} >> "$REPORT_FILE"

# ---------------------------------------------------------
# 2. 核心层中的渠道硬编码渗透
# ---------------------------------------------------------
CORE_DIRS=()
for d in ./internal/harness ./internal/core ./internal/agent ./internal/runtime; do
  [[ -d "$d" ]] && CORE_DIRS+=("$d")
done

{
  echo "## 2. 核心层中的渠道硬编码渗透"
  echo ""
  if (( ${#CORE_DIRS[@]} > 0 )); then
    run_probe 60 grep -rnEi --exclude='*_test.go' '\b(telegram|feishu|lark|qq|webui|discord|slack)\b' "${CORE_DIRS[@]}"
  else
    echo "_未匹配到标准核心目录，请按实际目录名调整脚本中的 CORE_DIRS_"
  fi
  echo ""
} >> "$REPORT_FILE"

# ---------------------------------------------------------
# 3. 硬编码并发/限流/超时暗桩 & ExecutionGate 引用追踪
# ---------------------------------------------------------
{
  echo "## 3. 并发门控、限流与超时硬编码扫描"
  echo ""
  echo "### 3.1 ExecutionGate / MaxForegroundRuns 调用链"
  run_probe 60 grep -rnE --exclude='*_test.go' '(execution_gate|ExecutionGate|MaxForegroundRuns|Acquire|Release)' ./internal
  echo ""
  echo "### 3.2 其他疑似硬编码上限常量"
  run_probe 60 grep -rnE --exclude='*_test.go' 'const[[:space:]]+[A-Za-z0-9_]*(Max|Limit|Timeout|Retry|Concurrency|Queue|Cap)[A-Za-z0-9_]*' ./internal
  echo ""
} >> "$REPORT_FILE"

# ---------------------------------------------------------
# 4. 子进程调用与进程组清理审计（沙盒 / 外部 CLI 僵尸进程风险）
# ---------------------------------------------------------
{
  echo "## 4. 子进程执行点与进程组回收审计"
  echo ""
  echo "### 4.1 所有 exec.Command 调用点"
  run_probe 60 grep -rnE --exclude='*_test.go' 'exec\.Command(Context)?\(' ./internal
  echo ""
  echo "### 4.2 进程组/强杀回收信号（Setpgid / JobObject / Kill）"
  run_probe 40 grep -rnE --exclude='*_test.go' '(Setpgid|SysProcAttr|JobObject|syscall\.Kill|Process\.Kill)' ./internal
  echo ""
} >> "$REPORT_FILE"

# ---------------------------------------------------------
# 5. 配置真源分散度（os.Getenv 散落分布）
# ---------------------------------------------------------
{
  echo "## 5. 配置真源分散度（非 config 包中的环境变量直读）"
  echo ""
  run_probe 50 grep -rnE --exclude='*_test.go' 'os\.(Getenv|LookupEnv)\(' ./internal
  echo ""
} >> "$REPORT_FILE"

# ---------------------------------------------------------
# 6. 领域模型 / DB / JSON DTO 混用扫描
# ---------------------------------------------------------
{
  echo "## 6. Struct 标签混用扫描（同字段同时带 db/gorm/sql 与 json 标签）"
  echo ""
  run_probe 50 grep -rnE --exclude='*_test.go' '`[^`]*(db|gorm|sql):"[^"]*"[^`]*json:"[^"]*"|`[^`]*json:"[^"]*"[^`]*(db|gorm|sql):"[^"]*"' ./internal
  echo ""
} >> "$REPORT_FILE"

# ---------------------------------------------------------
# 7. 大文件热点 Top 15（快速定位膨胀模块）
# ---------------------------------------------------------
{
  echo "## 7. 单文件行数 Top 15（排除测试文件）"
  echo ""
  echo '```text'
  find ./internal -type f -name '*.go' ! -name '*_test.go' -print0 \
    | xargs -0 wc -l 2>/dev/null \
    | grep -v ' total$' \
    | sort -rn \
    | head -n 15 || true
  echo '```'
  echo ""
} >> "$REPORT_FILE"

# 自动写入 GitHub Actions Summary
if [[ -n "${GITHUB_STEP_SUMMARY:-}" ]]; then
  cat "$REPORT_FILE" >> "$GITHUB_STEP_SUMMARY"
fi

echo "审计完成，报告已输出至: ${REPORT_FILE}"
