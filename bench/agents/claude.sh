#!/usr/bin/env bash
# NonnoBench agent command: Claude Code, headless.
#
#   bash bench/agents/claude.sh MODEL MAX_USD
#
# Both harnesses run this same command with the same arguments. It reads the
# task from NONNOFACTORY_TASK_FILE, which nonnofactory run and nonnobench's
# bare harness both provide, lets the model read, write and edit files in the
# current directory and nothing else (no shell, so it cannot run the tests),
# caps the spend, and writes what the agent reports about its own usage to
# NONNOBENCH_USAGE_FILE. User and local settings, MCP servers and session
# files are not loaded or written.
set -euo pipefail

model="$1"
budget="$2"
task="$(cat "$NONNOFACTORY_TASK_FILE")"
prompt="You are working on a Go repository in the current directory. This is the task:

${task}

Change files in the current directory only. Do not change any test file, go.mod, nonnofactory.json or ISSUE.md. You cannot run commands. When you are done, reply with one sentence describing your change."

set +e
claude -p "$prompt" \
  --model "$model" \
  --allowedTools "Read,Edit,Write,Glob,Grep" \
  --permission-mode acceptEdits \
  --max-budget-usd "$budget" \
  --setting-sources project \
  --strict-mcp-config \
  --no-session-persistence \
  --output-format json >"${NONNOBENCH_USAGE_FILE}.raw"
status=$?
set -e

python - "${NONNOBENCH_USAGE_FILE}.raw" "$NONNOBENCH_USAGE_FILE" <<'PY'
import json, sys
raw, out = sys.argv[1], sys.argv[2]
try:
    report = json.load(open(raw, encoding="utf-8"))
except Exception as e:
    print("no report from the agent:", e)
    sys.exit(0)
usage = {"cost_usd": report.get("total_cost_usd") or 0, "turns": report.get("num_turns") or 0,
         "is_error": bool(report.get("is_error")), "input_tokens": 0, "output_tokens": 0,
         "cache_read_tokens": 0, "cache_write_tokens": 0}
models = report.get("modelUsage") or {}
for name, m in models.items():
    usage["input_tokens"] += m.get("inputTokens", 0)
    usage["output_tokens"] += m.get("outputTokens", 0)
    usage["cache_read_tokens"] += m.get("cacheReadInputTokens", 0)
    usage["cache_write_tokens"] += m.get("cacheCreationInputTokens", 0)
usage["model"] = ",".join(sorted(models))
json.dump(usage, open(out, "w", encoding="utf-8"))
print(json.dumps({"result": report.get("result"), "is_error": report.get("is_error"),
                  "num_turns": report.get("num_turns"), "total_cost_usd": report.get("total_cost_usd"),
                  "models": sorted(models)}, indent=2))
PY
rm -f "${NONNOBENCH_USAGE_FILE}.raw"

if [ "$status" -ne 0 ]; then
  exit "$status"
fi
python -c 'import json,sys; sys.exit(1 if json.load(open(sys.argv[1])).get("is_error") else 0)' "$NONNOBENCH_USAGE_FILE"
