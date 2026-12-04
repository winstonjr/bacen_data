#!/bin/bash
# PreToolUse(Bash): refuse `git commit` while on the uat branch.
cmd=$(jq -r '.tool_input.command // ""')
if echo "$cmd" | grep -qE '(^|[;&|[:space:]])git commit'; then
  branch=$(git -C "$CLAUDE_PROJECT_DIR" branch --show-current 2>/dev/null)
  if [ "$branch" = "uat" ]; then
    echo "Blocked: never commit directly to uat. Create a feat/<desc> or bug/<desc> branch from uat first." >&2
    exit 2
  fi
fi
exit 0
