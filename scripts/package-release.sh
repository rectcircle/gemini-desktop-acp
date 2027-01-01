#!/usr/bin/env bash
# Package "Gemini ACP.app" (with embedded gemini-desktop-acp & gemini-ax-helper + AppIcon.icns)
# into distributable macOS .tar.gz and .dmg artifacts with SHA-256 checksums.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

if [ "$#" -ge 1 ] && [ -n "$1" ]; then
  VERSION="${1#v}"
else
  VERSION="$(cd "$ROOT" && bash "$ROOT/scripts/resolve-version.sh" --app-version)"
fi

ARCH="${2:-$(uname -m)}"
case "$ARCH" in
  arm64|aarch64) GOARCH="arm64"; ARCH_LABEL="arm64" ;;
  x86_64|amd64)  GOARCH="amd64"; ARCH_LABEL="amd64" ;;
  *) printf 'Unsupported arch: %s\n' "$ARCH" >&2; exit 1 ;;
esac

if ! printf '%s\n' "$VERSION" | grep -Eq '^[0-9]+(\.[0-9]+){2}([.-][0-9A-Za-z.-]+)?$'; then
  printf 'Invalid version: %s\n' "$VERSION" >&2
  exit 1
fi

CF_BUNDLE_VERSION="$(cd "$ROOT" && BUILD_NUMBER="${BUILD_NUMBER:-}" CF_BUNDLE_VERSION="${CF_BUNDLE_VERSION:-}" bash "$ROOT/scripts/resolve-version.sh" --cf-bundle-version)"

BUILD_COMMIT="${BUILD_COMMIT:-$(cd "$ROOT" && bash "$ROOT/scripts/resolve-version.sh" --commit 2>/dev/null || echo "dev")}"
if [ -z "$BUILD_COMMIT" ] || [ "$BUILD_COMMIT" = "unknown" ]; then
  BUILD_COMMIT="dev"
fi

OUT_DIR="${OUT_DIR:-$ROOT/bin/release}"
ARTIFACT_BASE="GeminiACP-${VERSION}-macos-${ARCH_LABEL}"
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
APP_NAME="Gemini ACP.app"
EXEC_NAME="GeminiACP"
APP="$STAGE_TMP/${APP_NAME}"
mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources/bin"
(
  cd "$ROOT/tools/config-ui"
  CGO_ENABLED=0 GOOS=darwin GOARCH="$GOARCH" go build -trimpath -ldflags "-s -w -X main.AppVersion=${VERSION} -X main.AppCommit=${BUILD_COMMIT}" -o "$APP/Contents/MacOS/${EXEC_NAME}" .
)

# 4. Populate bundle metadata, icon, and embedded binaries
cp "$ROOT/resources/icons/AppIcon.icns" "$APP/Contents/Resources/AppIcon.icns"
cp "$STAGE_TMP/bin/gemini-desktop-acp" "$APP/Contents/Resources/bin/gemini-desktop-acp"
cp "$STAGE_TMP/bin/gemini-ax-helper" "$APP/Contents/Resources/bin/gemini-ax-helper"
chmod 755 "$APP/Contents/MacOS/${EXEC_NAME}" "$APP/Contents/Resources/bin/gemini-desktop-acp" "$APP/Contents/Resources/bin/gemini-ax-helper"

cat > "$APP/Contents/PkgInfo" <<'EOF'
APPL????
EOF

cat > "$APP/Contents/Info.plist" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleDisplayName</key>
	<string>Gemini ACP</string>
	<key>CFBundleExecutable</key>
	<string>GeminiACP</string>
	<key>CFBundleIconFile</key>
	<string>AppIcon</string>
	<key>CFBundleIdentifier</key>
	<string>cn.rectcircle.geminidesktopacp</string>
	<key>CFBundleInfoDictionaryVersion</key>
	<string>6.0</string>
	<key>CFBundleName</key>
	<string>Gemini ACP</string>
	<key>CFBundlePackageType</key>
	<string>APPL</string>
	<key>CFBundleShortVersionString</key>
	<string>${VERSION}</string>
	<key>CFBundleVersion</key>
	<string>${CF_BUNDLE_VERSION}</string>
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
ditto --norsrc "$APP" "$DMG_STAGE/${APP_NAME}"
tar -czf "$ARCHIVE" -C "$DMG_STAGE" "${APP_NAME}"

ln -s /Applications "$DMG_STAGE/Applications"
DMG_OK=0
for attempt in 1 2 3 4; do
  rm -f "$DMG"
  if hdiutil create \
    -volname "Gemini ACP ${VERSION}" \
    -srcfolder "$DMG_STAGE" \
    -format UDZO \
    -ov \
    "$DMG" >/dev/null; then
    DMG_OK=1
    break
  fi
  printf 'hdiutil create attempt %d failed (resource busy), retrying...\n' "$attempt" >&2
  sleep 2
done
if [ "$DMG_OK" -ne 1 ]; then
  printf 'hdiutil create failed after 4 attempts\n' >&2
  exit 1
fi

(
  cd "$OUT_DIR"
  shasum -a 256 "$(basename "$ARCHIVE")" > "$(basename "$ARCHIVE").sha256"
  shasum -a 256 "$(basename "$DMG")" > "$(basename "$DMG").sha256"
)

printf 'Packaged:\n  %s\n  %s\n' "$ARCHIVE" "$DMG"
