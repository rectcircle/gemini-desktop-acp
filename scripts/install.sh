#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
INSTALL_DIR="${HOME}/.local/share/gemini-desktop-acp"
BIN_LINK_DIR="${HOME}/.local/bin"

mkdir -p "${INSTALL_DIR}" "${BIN_LINK_DIR}"

echo "[1/3] Building Go ACP binary..."
(cd "${ROOT}" && go build -o "${INSTALL_DIR}/gemini-desktop-acp" ./cmd/gemini-desktop-acp)

echo "[2/3] Checking native Swift AX helper..."
if [[ ! -f "${INSTALL_DIR}/gemini-ax-helper" || "${ROOT}/native/ax_helper.swift" -nt "${INSTALL_DIR}/gemini-ax-helper" || "${FORCE_SWIFT_REBUILD:-0}" == "1" ]]; then
  echo "      Compiling native Swift AX helper (no Gatekeeper quarantine)..."
  swiftc -O -framework AppKit -framework ApplicationServices \
    "${ROOT}/native/ax_helper.swift" \
    -o "${INSTALL_DIR}/gemini-ax-helper"
else
  echo "      Up-to-date (skipping Swift rebuild to preserve macOS Accessibility grant)."
fi

echo "[3/3] Linking into ${BIN_LINK_DIR}..."
ln -sf "${INSTALL_DIR}/gemini-desktop-acp" "${BIN_LINK_DIR}/gemini-desktop-acp"
ln -sf "${INSTALL_DIR}/gemini-ax-helper" "${BIN_LINK_DIR}/gemini-ax-helper"
cp -f "${ROOT}/scripts/orca-slot-wrapper.sh" "${INSTALL_DIR}/orca-slot-wrapper.sh"
chmod 0755 "${INSTALL_DIR}/orca-slot-wrapper.sh"

echo ""
echo "Installed successfully:"
echo "  ACP Binary : ${BIN_LINK_DIR}/gemini-desktop-acp"
echo "  AX Helper  : ${INSTALL_DIR}/gemini-ax-helper"
echo "  Orca Slot  : ${INSTALL_DIR}/orca-slot-wrapper.sh"
echo ""
echo "Next step: Grant macOS Accessibility permission to:"
echo "  ${INSTALL_DIR}/gemini-ax-helper"
echo "Run: gemini-desktop-acp check"
