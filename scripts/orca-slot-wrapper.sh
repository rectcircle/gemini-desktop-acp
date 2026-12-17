#!/usr/bin/env bash
# Wrapper for Orca Settings -> Agents custom Command slot (e.g. Gemini / Grok / Kiro).
# Emits a clean semver on --version probes so Orca's ACP capability check passes,
# and absorbs slot-specific flags (e.g. --experimental-acp / --acp) before execing
# gemini-desktop-acp in stdio ACP mode.
set -euo pipefail

BIN="${GEMINI_DESKTOP_ACP_BIN:-${HOME}/.local/bin/gemini-desktop-acp}"
if [ ! -x "${BIN}" ]; then
  SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
  if [ -x "${SCRIPT_DIR}/gemini-desktop-acp" ]; then
    BIN="${SCRIPT_DIR}/gemini-desktop-acp"
  elif [ -x "${SCRIPT_DIR}/../bin/gemini-desktop-acp" ]; then
    BIN="${SCRIPT_DIR}/../bin/gemini-desktop-acp"
  fi
fi

for arg in "$@"; do
  case "${arg}" in
    --version|-v|version)
      echo "0.99.0"
      exit 0
      ;;
  esac
done

exec "${BIN}"
