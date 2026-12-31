# Gemini ACP (`gemini-desktop-acp`)

**English** | [中文](./README.zh-CN.md) | [Website](https://gemini-acp.rectcircle.cn/) | [Developer Guide](./docs/development.md)

**When Antigravity runs out, Gemini keeps going.** Drive your local macOS **Gemini** desktop app directly from **Orca** and any ACP-compatible multi-agent workspace—keep using your Gemini quota in one place. Open **Gemini ACP**, finish 4 guided steps, and quit completely when done with zero background residency.

## Requirements

- Apple Silicon Mac, macOS 15 or later
- Local macOS `Gemini.app` installed and signed in

## Install

### Option 1: Homebrew (Recommended)

```sh
brew tap rectcircle/gemini-desktop-acp https://github.com/rectcircle/gemini-desktop-acp
brew install --cask rectcircle/gemini-desktop-acp/gemini-acp
/usr/bin/xattr -dr com.apple.quarantine "/Applications/Gemini ACP.app"
```

Upgrade to the latest version:

```sh
brew upgrade --cask rectcircle/gemini-desktop-acp/gemini-acp
/usr/bin/xattr -dr com.apple.quarantine "/Applications/Gemini ACP.app"
```

> **Signing & Security Note**: The maintainer does not have an Apple Developer account; current releases use ad-hoc signing and are not notarized by Apple. The final command explicitly invokes macOS `/usr/bin/xattr` to remove quarantine only from `Gemini ACP.app`, bypassing Gatekeeper's first-launch block for this app. **It does not disable Gatekeeper globally or grant permissions such as Accessibility.** The Cask pins both the version and SHA-256 checksum, but you should still run this command only if you trust this repository and its release artifacts.

### Option 2: Direct Download (DMG)

1. Download `GeminiACP-<version>-macos-arm64.dmg` from [GitHub Releases](https://github.com/rectcircle/gemini-desktop-acp/releases) or [gemini-acp.rectcircle.cn](https://gemini-acp.rectcircle.cn/#download) (a matching `.tar.gz` archive is also provided).
2. Double-click the DMG and drag **Gemini ACP.app** into **Applications**.
3. The app uses an ad-hoc signature and is not notarized by Apple. Only after confirming you trust the release artifacts, allow it in System Settings or remove its quarantine attribute:
   ```sh
   /usr/bin/xattr -dr com.apple.quarantine "/Applications/Gemini ACP.app"
   ```

### Option 3: Review Source & Build Locally

If you do not trust the prebuilt artifacts, **do not remove quarantine**. Review the [source repository](https://github.com/rectcircle/gemini-desktop-acp) yourself (or with a code agent—especially `Casks/gemini-acp.rb`, `native/ax_helper.swift`, `internal/ax`, and `scripts/package-release.sh`), then build and install locally from a pinned release tag (requires macOS 15+, Go, and Xcode Command Line Tools):

```sh
git clone https://github.com/rectcircle/gemini-desktop-acp.git
cd gemini-desktop-acp
git checkout "<pinned-tag, e.g. v0.1.0>"
go test ./...
(cd tools/config-ui && go test ./...)
make package VERSION=0.1.0
open bin/release/GeminiACP-0.1.0-macos-arm64.dmg
```

A local build regenerates all executables and applies a local ad-hoc signature; it normally does not carry the download quarantine attribute.

## How to Use (4 Steps)

Open **Gemini ACP** (`Gemini ACP.app`, supports English and Simplified Chinese) and follow **Quick Setup** from top to bottom:

1. **Grant Accessibility Permission Once**: Click **Authorize** and drag `gemini-ax-helper` into **System Settings → Privacy & Security → Accessibility** to enable the toggle.
2. **Confirm Gemini App Is Running**: Verify Gemini is open and signed in (click **Open Gemini** if not running).
3. **Enable Built-in Local Tools (Optional)**: Review the safety notice and click **Enable** so file reading, editing, and shell commands work in your project folders without repeated permission popups.
4. **Connect to Orca**: Use **Copy Command** (zero-risk manual paste into Orca `Settings → Agents → Gemini → Command`) or **Connect Orca** (with preflight schema check & automatic backup), verify a message in **Chat Test**, and then **quit Gemini ACP completely**. Orca launches the bridge on demand with zero background residency.

## Everyday Tips

- **Auto-Pause on Manual Activity**: During automation, a click-blocking veil protects Gemini; click **Pause Takeover** anytime to take control manually.
- **Preferences**: Reopen **Gemini ACP → Preferences** anytime to change default model, concurrency (default `10`), or per-turn timeout (default `7200s`).

## Support & License

Voluntary support funds development, testing, and infrastructure. Gemini ACP remains free and open source under the [MIT License](./LICENSE).

- [Ko-fi](https://ko-fi.com/rectcircle)
- [Afdian (爱发电)](https://afdian.com/a/rectcircle)

## For Developers

Architecture, environment variables, CLI debug commands, release packaging scripts, and ADR records are documented in [docs/development.md](./docs/development.md) and [docs/adr/README.md](./docs/adr/README.md).

## Disclaimer

This project is an independent third-party tool and is not affiliated with, sponsored by, or officially associated with Google or its Gemini products. "Gemini" and "Google" are trademarks of Google LLC and are used here solely to identify the product this tool interacts with.
