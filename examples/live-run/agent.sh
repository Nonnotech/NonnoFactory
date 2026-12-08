#!/usr/bin/env bash
# The agent command used for the recorded live run in this directory.
# It asks Claude Code to fix the task, allows it to read and edit files only,
# caps the spend, and keeps just the fields worth recording from its report.
set -euo pipefail

claude -p "Fix the bug described in ISSUE.md in the current directory. Read ISSUE.md, slug.go and slug_test.go, then edit slug.go only. Do not modify any other file. When done, reply with one sentence describing the fix." \
  --allowedTools "Read,Edit,Glob,Grep" \
  --permission-mode acceptEdits \
  --max-budget-usd 0.50 \
  --output-format json |
  python -c '
import json, sys
report = json.load(sys.stdin)
keep = ["result", "is_error", "num_turns", "duration_ms", "total_cost_usd", "modelUsage"]
print(json.dumps({k: report.get(k) for k in keep}, indent=2))
if report.get("is_error"):
    sys.exit(1)
'
