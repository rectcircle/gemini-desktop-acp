#!/usr/bin/env bash
# Package GeminiACPConfig.app (with embedded gemini-desktop-acp & gemini-ax-helper + AppIcon.icns)
# into distributable macOS .tar.gz and .dmg artifacts with SHA-256 checksums.
set -euo pipefail

if [ "$#" -lt 1 ]; then
  printf 'Usage: %s <version> [arch]\n' "$0" >&2
  printf 'Example: %s 0.1.0 arm64\n' "$0" >&2
  exit 1
fi

VERSION="${1#v}"
ARCH="${2:-$(uname -m)}"
case "$ARCH" in
  arm64|aarch64) GOARCH="arm64"; ARCH_LABEL="arm64" ;;
  x86_64|amd64)  GOARCH="amd64"; ARCH_LABEL="amd64" ;;
  *) printf 'Unsupported arch: %s\n' "$ARCH" >&2; exit 1 ;;
esac

if ! printf '%s\n' "$VERSION" | grep -Eq '^[0-9]+(\.[0-9]+){2}([.-][0-9A-Za-z.-]+)?$'; then
  printf 'Invalid version: %s\n' "$1" >&2
  exit 1
fi

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
OUT_DIR="$ROOT/bin/release"
ARTIFACT_BASE="GeminiACPConfig-${VERSION}-macos-${ARCH_LABEL}"
ARCHIVE="$OUT_DIR/${ARTIFACT_BASE}.tar.gz"
DMG="$OUT_DIR/${ARTIFACT_BASE}.dmg"

STAGE_TMP="$(mktemp -d "${TMPDIR:-/tmp}/gemini-acp-pkg.XXXXXX")"
trap 'rm -rf "$STAGE_TMP"' EXIT

mkdir -p "$OUT_DIR"

# 1. Ensure icons exist
if [ ! -f "$ROOT/resources/icons/AppIcon.icns" ]; then
  "$ROOT/scripts/generate-icons.sh"
fi

# 2. Build core CLI and Swift AX helper
mkdir -p "$STAGE_TMP/bin"
(
  cd "$ROOT"
  GOOS=darwin GOARCH="$GOARCH" go build -trimpath -ldflags "-s -w" -o "$STAGE_TMP/bin/gemini-desktop-acp" ./cmd/gemini-desktop-acp
)
swiftc -O -framework AppKit -framework ApplicationServices "$ROOT/native/ax_helper.swift" -o "$STAGE_TMP/bin/gemini-ax-helper"

# 3. Build MyGo Config UI binary
APP="$STAGE_TMP/GeminiACPConfig.app"
mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources/bin"
(
  cd "$ROOT/tools/config-ui"
  CGO_ENABLED=0 GOOS=darwin GOARCH="$GOARCH" go build -trimpath -ldflags "-s -w" -o "$APP/Contents/MacOS/GeminiACPConfig" .
)

# 4. Populate bundle metadata, icon, and embedded binaries
cp "$ROOT/resources/icons/AppIcon.icns" "$APP/Contents/Resources/AppIcon.icns"
cp "$STAGE_TMP/bin/gemini-desktop-acp" "$APP/Contents/Resources/bin/gemini-desktop-acp"
cp "$STAGE_TMP/bin/gemini-ax-helper" "$APP/Contents/Resources/bin/gemini-ax-helper"
chmod 755 "$APP/Contents/MacOS/GeminiACPConfig" "$APP/Contents/Resources/bin/gemini-desktop-acp" "$APP/Contents/Resources/bin/gemini-ax-helper"

cat > "$APP/Contents/PkgInfo" <<'EOF'
APPL????
EOF

cat > "$APP/Contents/Info.plist" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleDisplayName</key>
	<string>Gemini ACP 配置</string>
	<key>CFBundleExecutable</key>
	<string>GeminiACPConfig</string>
	<key>CFBundleIconFile</key>
	<string>AppIcon</string>
	<key>CFBundleIdentifier</key>
	<string>io.github.gemini-desktop-acp.config-ui</string>
	<key>CFBundleInfoDictionaryVersion</key>
	<string>6.0</string>
	<key>CFBundleName</key>
	<string>GeminiACPConfig</string>
	<key>CFBundlePackageType</key>
	<string>APPL</string>
	<key>CFBundleShortVersionString</key>
	<string>${VERSION}</string>
	<key>CFBundleVersion</key>
	<string>${VERSION}</string>
	<key>LSMinimumSystemVersion</key>
	<string>13.0</string>
	<key>NSHighResolutionCapable</key>
	<true/>
	<key>NSPrincipalClass</key>
	<string>NSApplication</string>
	<key>NSSupportsAutomaticGraphicsSwitching</key>
	<true/>
</dict>
</plist>
EOF

# 5. Ad-hoc sign embedded binaries and the outer app bundle, then verify
SIGN_ID="${CODESIGN_IDENTITY:--}"
codesign --force --sign "$SIGN_ID" "$APP/Contents/Resources/bin/gemini-ax-helper"
codesign --force --sign "$SIGN_ID" "$APP/Contents/Resources/bin/gemini-desktop-acp"
codesign --force --deep --sign "$SIGN_ID" "$APP"
codesign --verify --deep --strict "$APP"

# 6. Create .tar.gz and .dmg (with Applications symlink) + SHA-256 checksums
rm -f "$ARCHIVE" "$ARCHIVE.sha256" "$DMG" "$DMG.sha256"

DMG_STAGE="$STAGE_TMP/dmg"
mkdir -p "$DMG_STAGE"
ditto --norsrc "$APP" "$DMG_STAGE/GeminiACPConfig.app"
tar -czf "$ARCHIVE" -C "$DMG_STAGE" GeminiACPConfig.app

ln -s /Applications "$DMG_STAGE/Applications"
hdiutil create \
  -volname "Gemini Config ${VERSION}" \
  -srcfolder "$DMG_STAGE" \
  -format UDZO \
  -ov \
  "$DMG" >/dev/null

(
  cd "$OUT_DIR"
  shasum -a 256 "$(basename "$ARCHIVE")" > "$(basename "$ARCHIVE").sha256"
  shasum -a 256 "$(basename "$DMG")" > "$(basename "$DMG").sha256"
)

printf 'Packaged:\n  %s\n  %s\n' "$ARCHIVE" "$DMG"
