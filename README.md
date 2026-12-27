# gemini-desktop-acp

**English** | [中文](./README.zh-CN.md)

A lightweight **ACP v1 (JSON-RPC over stdio)** bridge for the native macOS `Gemini.app` (`com.google.GeminiMacOS`), built with pure Go standard library and a generic native Swift `AXUIElement` executor. Connect Orca or any ACP v1 client to reuse your local Gemini desktop app in the background.

## Architecture

- **ACP Protocol Layer (`internal/acp`)**: Pure Go stdlib ACP v1 NDJSON stdio server supporting `initialize`, `session/new`, `session/load`, `session/prompt`, `session/cancel`, `session/set_model`, `session/set_config_option`, `session/close`, multimodal image/audio attachments, and streaming updates (`agent_thought_chunk`, `agent_message_chunk`).
- **Task Runner & State Layer (`internal/runner`, `internal/lock`, `internal/pool`)**:
  - **Task Mode (default)**: Uses a dedicated exchange hub directory (default `~/.local/share/gemini-desktop-acp/workspace`) for `result.md`, multimodal attachments, and cross-agent handoff context (`prior_context.md`) without polluting your project repository. Supports low-frequency background polling to auto-approve tool confirmation cards and automatic conversation recovery from local transcripts if a thread is deleted in `Gemini.app`.
  - **Ask Mode**: Lightweight Q&A mode that reads full Markdown replies via `copy-button` and automatically restores the system clipboard.
  - **Instant Dispatch Lock + Concurrency Slots**: Uses `dispatch.lock` (`flock(2)`) strictly during UI dispatch and releases it immediately after sending, enabling multiple concurrent sessions across processes.
- **Gemini.app UI Driver (`internal/geminiui`)**: All `Gemini.app` UI logic (starting Task conversations, auto-attaching the Hub folder, model selection with locked-model fallback, focus restoration, progress scraping) lives in Go, so iterating on UI behavior requires no Swift rebuilds.
- **Built-in Local MCP (`internal/mcpserver`)**: 8 Gemini CLI / Antigravity-aligned local tools (`read_file`, `write_file`, `replace`, `list_directory`, `grep_search`, `glob`, `run_shell_command`, `manage_shell_task`) served over a stateless loopback Streamable HTTP endpoint (`127.0.0.1:47321/mcp` + `/healthz`, auto-started with `acp`/`ask` to bypass Gemini.app's Seatbelt sandbox; also available via `mcp-serve` stdio). Long shell commands automatically transition to background tasks with file-backed logs and process-group kill.
- **Desktop Config UI (`tools/config-ui`)**: Native macOS MyGo configuration & diagnostics app (`GeminiACPConfig.app`) providing 4-step Quick Setup, one-click `~/.gemini/config/mcp_config.json` registration (`0600`), built-in Chat Test, human takeover pause/resume overlay, and Orca slot registration.
- **Generic macOS AX Executor (`native/ax_helper.swift`)**: Business-agnostic low-level `AXUIElement` primitive executor (`serve` NDJSON RPC + CLI `check`/`frontmost`/`tree`). Compile and grant macOS Accessibility permission once.

## Build & Install

Prerequisites: Apple Silicon Mac, macOS 15+, Go, Xcode Command Line Tools (`swiftc`), and `Gemini.app`.

```bash
make test
make install
```

`make install` (invoking `./scripts/install.sh`) builds and installs:
- `~/.local/bin/gemini-desktop-acp` (natively handles `--version` probes and arbitrary Orca slot flags; also persisted at `~/.local/share/gemini-desktop-acp/gemini-desktop-acp`)
- `~/.local/share/gemini-desktop-acp/gemini-ax-helper` (automatically skips Swift rebuild when unchanged to preserve macOS Accessibility grant)

## One-Time Permission & Verification

1. Open **System Settings → Privacy & Security → Accessibility**, click `+`, and add:
   `~/.local/share/gemini-desktop-acp/gemini-ax-helper`
2. Launch `Gemini.app` and sign in.
3. Run health check and smoke test:
   ```bash
   gemini-desktop-acp check
   gemini-desktop-acp ask --mode task "Summarize the current directory structure"
   ```

## Connecting an ACP Client (Orca Example)

1. Open Orca: `Settings → Agents`, and choose a custom ACP slot (or use **Config UI → Clients** for one-click setup).
2. Set `Command` directly to `gemini-desktop-acp` (it natively handles `--version` probing and forwards ACP stdio):
   ```text
   /Users/<your-username>/.local/bin/gemini-desktop-acp
   ```
3. *(Optional)* Enable the built-in `@gemini-local-mcp` via Config UI (writes `~/.gemini/config/mcp_config.json` with `0600` permissions pointing to `http://127.0.0.1:47321/mcp`), or set `GEMINI_DESKTOP_PREFERRED_TOOL=@gemini-local-mcp` (or `@desktop-commander`) in `~/.local/share/gemini-desktop-acp/config.json` / slot environment variables:
   ```text
   /usr/bin/env GEMINI_DESKTOP_PREFERRED_TOOL=@gemini-local-mcp /Users/<your-username>/.local/bin/gemini-desktop-acp
   ```
4. Click `Refresh` and open a new Chat tab.

## Environment Variables

| Variable | Default | Description |
| :--- | :--- | :--- |
| `GEMINI_DESKTOP_MODE` | `task` | Default mode: `task` or `ask` |
| `GEMINI_DESKTOP_MODEL` | `gemini-4-neon` | Default model ID |
| `GEMINI_DESKTOP_AUTO_APPROVE` | `1` | `1` to auto-click tool confirmation cards, `0` to disable |
| `GEMINI_DESKTOP_HUB_DIR` | `~/.local/share/gemini-desktop-acp/workspace` | Dedicated directory for task handoff files (`result.md`, attachments, `prior_context.md`) |
| `GEMINI_DESKTOP_PREFERRED_TOOL` | *(empty)* | Optional MCP tool mention (e.g. `@desktop-commander`) preferred for project-directory operations, with one automatic retry on disconnect |
| `GEMINI_DESKTOP_PROMPT_LANG` | `auto` | Prompt instruction language: `auto` (follows OS language — Chinese if macOS/locale is `zh*`, otherwise English), `zh`, or `en` |
| `GEMINI_DESKTOP_STATE_DIR` | `~/.local/share/gemini-desktop-acp/state` | Directory for locks, session pool, and local transcripts |
| `GEMINI_DESKTOP_MAX_CONCURRENCY` | `10` | Maximum cross-process concurrent session slots |
| `GEMINI_DESKTOP_TURN_TIMEOUT_SEC` | `7200` | Per-turn execution timeout in seconds (valid range `[30, 86400]`, 2 hours default) |
| `GEMINI_DESKTOP_MCP_HTTP_ADDR` | `127.0.0.1:47321` | Loopback address for the built-in Streamable HTTP MCP server (`/mcp` + `/healthz`) |
| `GEMINI_DESKTOP_AUTO_PAUSE` | `1` | `1` to auto-pause automation when manual mouse/keyboard activity is detected on `Gemini.app` |
| `GEMINI_DESKTOP_AUTO_PAUSE_RESUME_S` | `5` | Idle seconds before automatically resuming after manual activity pause |
| `GEMINI_DESKTOP_DISPATCH_COOLDOWN_MS` | `2500` | Minimum cooldown between consecutive UI dispatches (ms) |
| `GEMINI_DESKTOP_BG_INSPECT_SEC` | `18` | Low-frequency background inspection interval for non-active conversations (s) |
| `GEMINI_DESKTOP_BUNDLE_MATCH` | `/Veneer/` | Preferred app path substring when multiple instances exist (automatically falls back to standard `Gemini.app`) |
| `GEMINI_DESKTOP_LAUNCH_APP` | *(auto-detect)* | Custom app bundle path to launch (defaults to `/Applications/Gemini-Proxy.app` if present, otherwise `/Applications/Gemini.app`) |
| `GEMINI_DESKTOP_AX_HELPER` | *(auto-detect)* | Custom path to `gemini-ax-helper` binary |

## Debug Commands

```bash
# Inspect current Gemini.app window toolbar buttons
gemini-desktop-acp debug toolbar

# End-to-end diagnostic for creating a Task conversation and attaching the Hub directory (restores previous conversation)
gemini-desktop-acp debug probe-folder-picker --dir ~/.local/share/gemini-desktop-acp/workspace

# Call low-level generic AX RPC primitives directly
gemini-desktop-acp debug rpc --method app.frontmost
```

## Acknowledgements

- [GeminiDock](https://github.com/hejingzhouai/geminidock) — Inspired the core design of driving macOS `Gemini.app` in the background via Accessibility APIs, Task mode `result.md` handoff, and the instant dispatch-lock concurrency pattern.
