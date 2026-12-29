# Developer Guide (`gemini-desktop-acp`)

This document covers architecture, local source builds, release packaging, environment variables, and debugging commands for contributors and advanced users. For end-user installation and usage, see [README.md](../README.md) / [README.zh-CN.md](../README.zh-CN.md).

## Architecture

- **ACP Protocol Layer (`internal/acp`)**: Pure Go stdlib ACP v1 NDJSON stdio server supporting `initialize`, `session/new`, `session/load`, `session/prompt`, `session/cancel`, `session/set_model`, `session/set_config_option`, `session/close`, multimodal image/audio attachments, and streaming updates (`agent_thought_chunk`, `agent_message_chunk`).
- **Task Runner & State Layer (`internal/runner`, `internal/lock`, `internal/pool`, `internal/takeover`)**:
  - **Task Mode (default)**: Uses a dedicated exchange hub directory (`~/.gemini/users/user1/gemini-desktop-acp-hub`) for `result.md`, attachments, and cross-agent handoff (`prior_context.md`). Includes `.task-owner` markers, bare-`DONE` retry (`3 x 2s`), and safe sibling recovery.
  - **Ask Mode**: Lightweight Q&A mode reading Markdown replies via `copy-button` with automatic clipboard restoration.
  - **Instant Dispatch Lock + Concurrency Slots**: `dispatch.lock` (`flock(2)`) is held strictly during UI dispatch and released immediately after sending.
  - **Human Takeover**: Auto-pauses background automation on manual keyboard/mouse activity and resumes after idle timeout.
- **Gemini.app UI Driver (`internal/geminiui`)**: Pure Go Accessibility UI driver (New Chat, Hub folder mounting, model switching with locked-model fallback, virtualized sidebar top-down switching, progress scraping).
- **Built-in Local MCP (`internal/mcpserver`)**: 8 tools (`read_file`, `write_file`, `replace`, `list_directory`, `grep_search`, `glob`, `run_shell_command`, `manage_shell_task`) hosted on loopback Streamable HTTP (`127.0.0.1:47321/mcp` + `/healthz`) during `acp`/`ask` sessions to bypass Gemini.app's Seatbelt sandbox; also available via `mcp-serve` stdio.
- **Desktop Config UI (`tools/config-ui`)**: macOS native MyGo desktop app (`GeminiACPConfig.app`) with bilingual (`zh`/`en`) frontend, 4-step Quick Setup, one-click `~/.gemini/config/mcp_config.json` (`0600`) registration, Chat Test, takeover overlay, and Orca slot setup.
- **Generic macOS AX Executor (`native/ax_helper.swift`)**: Business-agnostic low-level `AXUIElement` RPC executor (`serve` NDJSON RPC + CLI `check`/`frontmost`/`tree`).

See [docs/adr/README.md](./adr/README.md) for architectural decision records.

## Build, Test & Packaging

Prerequisites: Apple Silicon Mac, macOS 15+, Go 1.25+ (Go 1.27.3 auto-toolchain for `tools/config-ui`), Xcode Command Line Tools (`swiftc`).

```bash
# Run tests (both Go modules with race detector)
make test

# Build & install CLI + AX helper to ~/.local/
make install

# Regenerate AppIcon.icns, AppIcon-1024.png, and website/assets/app-icon.png
make icons

# Package distributable macOS .app, .tar.gz, .dmg, and .sha256 into bin/release/
make package VERSION=0.1.0
```

`./scripts/package-release.sh <version> [arch]` builds `gemini-desktop-acp`, `gemini-ax-helper`, and `GeminiACPConfig.app`, embeds `AppIcon.icns` and both binaries into `Contents/Resources/bin/`, ad-hoc signs and verifies with `codesign --verify --deep --strict`, and creates `.tar.gz`, `.dmg` (with `/Applications` symlink), and `.sha256` files under `bin/release/`.

## Website Deployment

The static landing page lives in `website/` and is configured for Netlify via `netlify.toml` (`publish = "website"`). Preview locally with any static file server:

```bash
python3 -m http.server 8080 --directory website
```

## Environment Variables

All settings can be configured in `~/.local/share/gemini-desktop-acp/config.json` (explicit environment variables always take precedence):

| Variable | Default | Description |
| :--- | :--- | :--- |
| `GEMINI_DESKTOP_MODE` | `task` | Default mode: `task` or `ask` |
| `GEMINI_DESKTOP_MODEL` | `gemini-4-neon` | Default model ID |
| `GEMINI_DESKTOP_AUTO_APPROVE` | `1` | `1` to auto-click tool confirmation cards, `0` to disable |
| `GEMINI_DESKTOP_AUTO_PAUSE` | `1` | `1` to auto-pause automation on manual activity in `Gemini.app` |
| `GEMINI_DESKTOP_AUTO_PAUSE_RESUME_S` | `5` | Idle seconds before resuming after manual pause |
| `GEMINI_DESKTOP_HUB_DIR` | `~/.gemini/users/user1/gemini-desktop-acp-hub` | Dedicated directory for `result.md`, attachments, and `prior_context.md` |
| `GEMINI_DESKTOP_PREFERRED_TOOL` | *(empty)* | Preferred MCP tool mention (e.g. `@gemini-local-mcp`) |
| `GEMINI_DESKTOP_PROMPT_LANG` | `auto` | Prompt instruction language: `auto`, `zh`, or `en` |
| `GEMINI_DESKTOP_STATE_DIR` | `~/.local/share/gemini-desktop-acp/state` | Directory for locks, session pool, tasks logs, and transcripts |
| `GEMINI_DESKTOP_MAX_CONCURRENCY` | `10` | Max cross-process concurrent session slots (range `[1, 20]`) |
| `GEMINI_DESKTOP_TURN_TIMEOUT_SEC` | `7200` | Per-turn timeout in seconds (range `[30, 86400]`) |
| `GEMINI_DESKTOP_DISPATCH_COOLDOWN_MS` | `2500` | Minimum cooldown between consecutive UI dispatches (range `[100, 60000]`) |
| `GEMINI_DESKTOP_BG_INSPECT_SEC` | `18` | Background inspection interval for non-active conversations (range `[3, 300]`) |
| `GEMINI_DESKTOP_MCP_HTTP_ADDR` | `127.0.0.1:47321` | Loopback address for the built-in Streamable HTTP MCP server |
| `GEMINI_DESKTOP_BUNDLE_MATCH` | `/Veneer/` | Preferred app path substring when multiple instances exist |
| `GEMINI_DESKTOP_LAUNCH_APP` | *(auto-detect)* | Custom app bundle path to launch |
| `GEMINI_DESKTOP_AX_HELPER` | *(auto-detect)* | Custom path to `gemini-ax-helper` binary |

## Debug Commands

```bash
# Check environment & Accessibility status
gemini-desktop-acp check

# Smoke test one Task-mode prompt
gemini-desktop-acp ask --mode task "Summarize the current directory structure"

# Inspect current Gemini.app window toolbar buttons
gemini-desktop-acp debug toolbar

# Call low-level generic AX RPC primitives directly
gemini-desktop-acp debug rpc --method app.frontmost
```
