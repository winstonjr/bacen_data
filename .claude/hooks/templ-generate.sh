#!/bin/bash
# PostToolUse(Edit|Write): regenerate templ Go code after a .templ edit.
f=$(jq -r '.tool_input.file_path // ""')
case "$f" in
  *.templ)
    cd "$CLAUDE_PROJECT_DIR" || exit 0
    if ! out=$(templ generate 2>&1); then
      echo "templ generate failed:" >&2
      echo "$out" >&2
      exit 2
    fi
    ;;
esac
exit 0
