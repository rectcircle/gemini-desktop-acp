# Gemini Desktop for Orca (`gemini-desktop-acp`)

**English** | [中文](./README.zh-CN.md) | [Developer Guide](./docs/development.md)

Use your local macOS **Gemini** desktop app directly inside **Orca** or other AI coding tools. Open the **Gemini Config** app, follow 4 guided steps, and quit the config app completely when done—nothing stays resident in the background.

## Requirements

- Apple Silicon Mac, macOS 15 or later
- Local macOS `Gemini.app` installed and signed in

## Install

### Option 1: Download Prebuilt App (Recommended)

1. Download `GeminiACPConfig-<version>-macos-arm64.dmg` from [GitHub Releases](https://github.com/rectcircle/gemini-desktop-acp/releases).
2. Double-click the DMG and drag **GeminiACPConfig.app** into **Applications**.
3. Current releases use ad-hoc signing (not notarized by Apple). If macOS blocks the first launch and you trust this release, remove quarantine once:
   ```sh
   /usr/bin/xattr -dr com.apple.quarantine /Applications/GeminiACPConfig.app
   ```

### Option 2: Build Locally from Source

Requires Go and Xcode Command Line Tools (`swiftc`):

```sh
make install
make package VERSION=0.1.0
open bin/release/GeminiACPConfig-0.1.0-macos-arm64.dmg
```

## How to Use (4 Steps)

Open **Gemini Config** (`GeminiACPConfig.app`, supports English and Simplified Chinese) and follow **Quick Setup** from top to bottom:

1. **Grant Accessibility Permission Once**: Click **Authorize** and allow the helper binary in **System Settings → Privacy & Security → Accessibility**.
2. **Confirm Gemini App Is Running**: Verify Gemini is open and signed in (click **Open Gemini** if not running).
3. **Enable Built-in Local Tools (Optional)**: Review the safety notice and click **Enable** so file reading, editing, and shell commands work in your project folders without repeated permission popups.
4. **Connect to Orca**: Click **Connect**, verify a message in **Chat Test**, and then **quit Gemini Config completely**. Orca launches the bridge on demand with zero background residency.

## Everyday Tips

- **Auto-Pause on Manual Activity**: If you click or type inside the Gemini window while a task is running, automation pauses automatically and resumes after a few seconds of idle time (or click **Resume**).
- **Preferences**: Reopen **Gemini Config → Preferences** anytime to change default model, concurrency (default `10`), or per-turn timeout (default `7200s`).

## For Developers

Architecture, environment variables, CLI debug commands, release packaging scripts, and ADR records are documented in [docs/development.md](./docs/development.md) and [docs/adr/README.md](./docs/adr/README.md).

## Disclaimer

This project is an independent third-party tool and is not affiliated with, sponsored by, or officially associated with Google or its Gemini products. "Gemini" and "Google" are trademarks of Google LLC and are used here solely to identify the product this tool interacts with.
