#!/usr/bin/env bash
set -uo pipefail

# One-shot non-destructive diagnostic script:
# 1. Rebuilds Go binary only (install.sh automatically skips Swift rebuild, preserving TCC).
# 2. Saves current active chat -> opens New Task chat -> dumps toolbar before ->
#    runs attach-folder --debug (captures full popover AX tree & selection) ->
#    dumps toolbar after -> restores previous chat!
# 3. Writes full output to .debug/folder-picker.log inside this repo.

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
LOG_DIR="${ROOT}/.debug"
LOG_FILE="${LOG_DIR}/folder-picker.log"
mkdir -p "${LOG_DIR}"

TARGET_DIR="${1:-${HOME}/.local/share/gemini-desktop-acp/workspace}"

{
  echo "=== Timestamp: $(date -Iseconds) ==="
  echo "=== [0] Install Go binary (Swift skipped if unchanged) ==="
  "${ROOT}/scripts/install.sh" || true

  BIN="${HOME}/.local/bin/gemini-desktop-acp"
  echo ""
  echo "=== [1] Check & Frontmost ==="
  "${BIN}" debug rpc system.check || true
  "${BIN}" debug rpc app.frontmost || true

  echo ""
  echo "=== [2] Auto New-Task Folder Picker Probe (${TARGET_DIR}) ==="
  "${BIN}" debug probe-folder-picker --dir "${TARGET_DIR}" || true
} > "${LOG_FILE}" 2>&1

echo "Done. Log written to: ${LOG_FILE}"
