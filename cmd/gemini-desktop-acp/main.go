package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/rectcircle/gemini-desktop-acp/internal/acp"
	"github.com/rectcircle/gemini-desktop-acp/internal/ax"
	"github.com/rectcircle/gemini-desktop-acp/internal/config"
	"github.com/rectcircle/gemini-desktop-acp/internal/geminiui"
	"github.com/rectcircle/gemini-desktop-acp/internal/lock"
	"github.com/rectcircle/gemini-desktop-acp/internal/mcpserver"
	"github.com/rectcircle/gemini-desktop-acp/internal/pool"
	"github.com/rectcircle/gemini-desktop-acp/internal/runner"
	"github.com/rectcircle/gemini-desktop-acp/internal/takeover"
)

const modelsCacheTTL = 24 * time.Hour

func newGeminiDriver() (*geminiui.Driver, *ax.RPCClient) {
	rpc := ax.NewRPCClient("")
	return geminiui.NewDriver(rpc), rpc
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Load ~/.local/share/gemini-desktop-acp/config.json as defaults for unset env vars.
	if err := config.ApplyFileDefaults(""); err != nil {
		fmt.Fprintf(os.Stderr, "[gemini-desktop-acp] warning: failed to load config.json defaults: %v\n", err)
	}

	args := os.Args[1:]
	if len(args) > 0 {
		switch args[0] {
		case "mcp-serve":
			if len(args) > 1 && (args[1] == "--http" || strings.HasPrefix(args[1], "--http=")) {
				addr := mcpserver.ResolveHTTPAddr()
				if strings.HasPrefix(args[1], "--http=") {
					addr = strings.TrimPrefix(args[1], "--http=")
				} else if len(args) > 2 && !strings.HasPrefix(args[2], "-") {
					addr = args[2]
				}
				if err := mcpserver.ServeHTTP(ctx, addr); err != nil {
					fmt.Fprintf(os.Stderr, "gemini-desktop-acp mcp-serve --http error: %v\n", err)
					os.Exit(1)
				}
				return
			}
			if err := mcpserver.ServeStdio(ctx); err != nil {
				fmt.Fprintf(os.Stderr, "gemini-desktop-acp mcp-serve error: %v\n", err)
				os.Exit(1)
			}
			return
		case "check", "status":
			os.Exit(runCheck(ctx))
		case "models":
			os.Exit(runModels(ctx, args[1:]))
		case "attach-folder":
			os.Exit(runAttachFolder(ctx, args[1:]))
		case "switch-model":
			os.Exit(runSwitchModel(ctx, args[1:]))
		case "debug":
			os.Exit(runDebug(ctx, args[1:]))
		case "pool":
			os.Exit(runPool())
		case "ask":
			os.Exit(runAsk(ctx, args[1:]))
		case "version", "--version", "-v":
			// Emit clean semver so Orca's ACP capability check passes directly against
			// the main binary without any shell wrapper script.
			fmt.Println("0.99.0")
			return
		case "help", "--help", "-h":
			printUsage()
			return
		}
		// Also handle version flags passed after slot flags (e.g. `--acp --version`).
		for _, a := range args[1:] {
			if a == "--version" || a == "-v" {
				fmt.Println("0.99.0")
				return
			}
		}
	}

	// Default mode (including when invoked by Orca ACP slots with arbitrary flags like
	// `agent ... stdio` or `--profile acp`): run the ACP v1 NDJSON stdio server.
	if err := runACP(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "gemini-desktop-acp error: %v\n", err)
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Fprintf(os.Stderr, `gemini-desktop-acp %s — macOS Gemini.app ACP v1 Bridge (Go UI + Generic Swift AX)

Usage:
  gemini-desktop-acp [acp|stdio]     Start ACP v1 NDJSON stdio server (default)
  gemini-desktop-acp mcp-serve       Start built-in minimal local MCP server over stdio
  gemini-desktop-acp check           Check macOS Accessibility permission & Gemini.app status
  gemini-desktop-acp models [--refresh] [--debug]
                                     List available models (cached 24h; --refresh probes Gemini.app)
  gemini-desktop-acp attach-folder --dir <path> [--debug]
                                     Pre-attach a folder via Gemini.app's composer folder picker
  gemini-desktop-acp switch-model --model <id>
                                     Switch Gemini.app's active model (with locked-model fallback)
  gemini-desktop-acp debug <rpc|batch|tree|toolbar> [...]
                                     Generic AX debug tools for scripted multi-case exploration
  gemini-desktop-acp pool            List conversation pool slots in conv_pool.json
  gemini-desktop-acp ask [flags] <prompt>
                                     Run one prompt directly against Gemini.app

Environment Variables:
  GEMINI_DESKTOP_AX_HELPER           Path to compiled gemini-ax-helper binary
  GEMINI_DESKTOP_STATE_DIR           State directory (default: ~/.local/share/gemini-desktop-acp/state)
  GEMINI_DESKTOP_MODE                Default mode: "task" (default) or "ask"
  GEMINI_DESKTOP_MODEL               Default model ID (default: "gemini-4-neon")
  GEMINI_DESKTOP_AUTO_APPROVE        Auto-click Gemini.app tool confirmation cards: "1" (default) or "0"
`, acp.Version)
}

func loadConfig() (stateDir, defaultModel, defaultMode string, autoApprove bool) {
	stateDir = strings.TrimSpace(os.Getenv("GEMINI_DESKTOP_STATE_DIR"))
	defaultModel = strings.TrimSpace(os.Getenv("GEMINI_DESKTOP_MODEL"))
	if defaultModel == "" {
		defaultModel = "gemini-4-neon"
	}
	defaultMode = strings.TrimSpace(os.Getenv("GEMINI_DESKTOP_MODE"))
	if defaultMode == "" {
		defaultMode = runner.ModeTask
	}
	autoApprove = strings.TrimSpace(os.Getenv("GEMINI_DESKTOP_AUTO_APPROVE")) != "0"
	return
}

func runACP(ctx context.Context) error {
	// Host the unsandboxed loopback Streamable HTTP MCP server inside the ACP process
	// lifecycle with live hot-rebind when config.json's mcp_http_addr changes.
	cfgPath := config.DefaultPath()
	resolveLiveMCPAddr := func() string {
		if fc, exists, err := config.Load(cfgPath); err == nil && exists && strings.TrimSpace(fc.MCPHTTPAddr) != "" {
			return strings.TrimSpace(fc.MCPHTTPAddr)
		}
		return mcpserver.ResolveHTTPAddr()
	}
	var mcpMgr *mcpserver.DynamicLoopbackHTTP
	if mgr, mcpErr := mcpserver.NewDynamicLoopbackHTTP(ctx, resolveLiveMCPAddr()); mcpErr == nil {
		mcpMgr = mgr
		defer mcpMgr.Close()
		mcpMgr.StartWatch(ctx, cfgPath, 1500*time.Millisecond, resolveLiveMCPAddr)
	} else {
		fmt.Fprintf(os.Stderr, "[gemini-desktop-acp] warning: loopback MCP HTTP server unavailable: %v\n", mcpErr)
	}

	stateDir, defaultModel, defaultMode, autoApprove := loadConfig()
	store, err := pool.NewStore(stateDir)
	if err != nil {
		return err
	}
	driver, rpc := newGeminiDriver()
	defer rpc.Close()

	cfg := runner.DefaultConfig()
	cfg.DefaultMode = defaultMode
	cfg.AutoApprove = autoApprove
	cfg.LiveConfigPath = cfgPath
	if mcpMgr != nil {
		cfg.OnBeforeTurn = mcpMgr.SyncNow
	}

	autoPause := strings.TrimSpace(os.Getenv("GEMINI_DESKTOP_AUTO_PAUSE")) != "0"
	tk := takeover.NewController(takeover.DefaultStatePath(stateDir), autoPause, takeover.DefaultAutoResumeSec)

	r := runner.New(driver, store, cfg)
	r.Takeover = tk
	srv := acp.NewServer(r, store, os.Stdout, defaultModel, defaultMode)
	srv.Takeover = tk
	srv.ResolveModels = func(rctx context.Context) []acp.ModelInfo {
		models, _, _ := resolveModels(rctx, store, driver, modelsCacheTTL, false)
		return models
	}
	go func() {
		ticker := time.NewTicker(takeover.DefaultPollInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				tk.Tick()
			}
		}
	}()
	go func() {
		<-ctx.Done()
		mcpserver.DefaultTaskManager().CleanupAll()
		_ = os.Stdin.Close()
		time.Sleep(250 * time.Millisecond)
		_ = rpc.Close()
		os.Exit(0)
	}()
	return srv.Serve(ctx, os.Stdin)
}

func cachedToModelInfo(items []pool.CachedModel) []acp.ModelInfo {
	out := make([]acp.ModelInfo, 0, len(items))
	for _, m := range items {
		out = append(out, acp.ModelInfo{
			ModelID:     m.ID,
			Name:        m.Name,
			Description: m.Description,
		})
	}
	return out
}

func resolveModels(ctx context.Context, store *pool.Store, driver ax.Driver, maxAge time.Duration, forceRefresh bool) ([]acp.ModelInfo, string, error) {
	var cached []pool.CachedModel
	if store != nil {
		var fresh bool
		cached, fresh, _ = store.LoadModelsCache(maxAge)
		if !forceRefresh && fresh && len(cached) > 0 {
			return cachedToModelInfo(cached), "cache", nil
		}
	}

	probeCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	var lk *lock.FileLock
	if store != nil {
		lockCtx, lockCancel := context.WithTimeout(probeCtx, 4*time.Second)
		var err error
		lk, err = lock.Acquire(lockCtx, store.DispatchLockPath())
		lockCancel()
		if err != nil {
			if len(cached) > 0 {
				return cachedToModelInfo(cached), "stale-cache", err
			}
			return acp.AvailableModels, "fallback", err
		}
		defer lk.Release()
	}

	res, err := driver.ListModels(probeCtx)
	if err == nil && res != nil && len(res.Models) > 0 {
		toCache := make([]pool.CachedModel, 0, len(res.Models))
		out := make([]acp.ModelInfo, 0, len(res.Models))
		for _, m := range res.Models {
			if strings.TrimSpace(m.ID) == "" {
				continue
			}
			desc := m.Description
			if desc == "" {
				desc = m.Name + " via macOS Gemini.app"
			}
			toCache = append(toCache, pool.CachedModel{
				ID:          m.ID,
				Name:        m.Name,
				Description: desc,
			})
			out = append(out, acp.ModelInfo{
				ModelID:     m.ID,
				Name:        m.Name,
				Description: desc,
			})
		}
		if len(out) > 0 {
			if store != nil {
				_ = store.SaveModelsCache(toCache)
			}
			return out, "live", nil
		}
	}
	if err == nil {
		err = fmt.Errorf("list-models returned empty model list")
	}

	if len(cached) > 0 {
		return cachedToModelInfo(cached), "stale-cache", err
	}
	return acp.AvailableModels, "fallback", err
}

func runModels(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("models", flag.ContinueOnError)
	refresh := fs.Bool("refresh", false, "bypass cache and probe Gemini.app live")
	debug := fs.Bool("debug", false, "print AX popover tree debug output")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	driver, rpc := newGeminiDriver()
	defer rpc.Close()

	if *debug {
		res, err := driver.ListModelsWithDebug(ctx, true)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			return 1
		}
		enc, _ := json.MarshalIndent(res, "", "  ")
		fmt.Println(string(enc))
		return 0
	}

	stateDir, _, _, _ := loadConfig()
	store, err := pool.NewStore(stateDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "open store: %v\n", err)
		return 1
	}
	models, source, probeErr := resolveModels(ctx, store, driver, modelsCacheTTL, *refresh)
	out := map[string]any{
		"source": source,
		"models": models,
	}
	if probeErr != nil {
		out["probe_error"] = probeErr.Error()
	}
	enc, _ := json.MarshalIndent(out, "", "  ")
	fmt.Println(string(enc))
	return 0
}

func runAttachFolder(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("attach-folder", flag.ContinueOnError)
	dir := fs.String("dir", "", "folder path to attach")
	debug := fs.Bool("debug", false, "include AX debug details")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	driver, rpc := newGeminiDriver()
	defer rpc.Close()

	res, err := driver.AttachFolder(ctx, *dir, *debug)
	if err != nil {
		out := map[string]any{"ok": false, "error": err.Error()}
		enc, _ := json.MarshalIndent(out, "", "  ")
		fmt.Println(string(enc))
		return 1
	}
	enc, _ := json.MarshalIndent(res, "", "  ")
	fmt.Println(string(enc))
	return 0
}

func runSwitchModel(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("switch-model", flag.ContinueOnError)
	model := fs.String("model", "", "target model ID")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	driver, rpc := newGeminiDriver()
	defer rpc.Close()

	res, err := driver.SwitchModel(ctx, *model)
	if err != nil {
		out := map[string]any{"ok": false, "error": err.Error()}
		if res != nil {
			out["result"] = res
		}
		enc, _ := json.MarshalIndent(out, "", "  ")
		fmt.Println(string(enc))
		return 1
	}
	enc, _ := json.MarshalIndent(res, "", "  ")
	fmt.Println(string(enc))
	return 0
}

func runCheck(ctx context.Context) int {
	driver, rpc := newGeminiDriver()
	defer rpc.Close()

	res, err := driver.Check(ctx)
	if err != nil {
		out := map[string]any{
			"ok":          false,
			"helper_path": driver.BinPath(),
			"error":       err.Error(),
		}
		if res != nil {
			out["result"] = res
		}
		enc, _ := json.MarshalIndent(out, "", "  ")
		fmt.Println(string(enc))
		return 1
	}
	out := map[string]any{
		"ok":          true,
		"helper_path": driver.BinPath(),
		"result":      res,
	}
	enc, _ := json.MarshalIndent(out, "", "  ")
	fmt.Println(string(enc))
	return 0
}

func runPool() int {
	stateDir, _, _, _ := loadConfig()
	store, err := pool.NewStore(stateDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "open store: %v\n", err)
		return 1
	}
	slots, err := store.ListSlots()
	if err != nil {
		fmt.Fprintf(os.Stderr, "list slots: %v\n", err)
		return 1
	}
	enc, _ := json.MarshalIndent(slots, "", "  ")
	fmt.Println(string(enc))
	return 0
}

func runAsk(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("ask", flag.ContinueOnError)
	mode := fs.String("mode", runner.ModeTask, "mode: task or ask")
	model := fs.String("model", "gemini-auto", "model ID")
	convID := fs.String("conv-id", "", "existing Gemini conversation ID to continue")
	cwd := fs.String("cwd", "", "workspace directory")
	timeoutSec := fs.Int("timeout", 300, "timeout in seconds")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	prompt := strings.TrimSpace(strings.Join(fs.Args(), " "))
	if prompt == "" {
		fmt.Fprintln(os.Stderr, "error: prompt is required")
		return 2
	}
	if _, stopMCP, _, mcpErr := mcpserver.StartLoopbackHTTP(ctx, mcpserver.ResolveHTTPAddr()); mcpErr == nil {
		defer stopMCP()
	} else {
		fmt.Fprintf(os.Stderr, "[gemini-desktop-acp] warning: loopback MCP HTTP server unavailable: %v\n", mcpErr)
	}

	stateDir, _, _, autoApprove := loadConfig()
	store, err := pool.NewStore(stateDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "open store: %v\n", err)
		return 1
	}
	cfg := runner.DefaultConfig()
	cfg.DefaultMode = *mode
	cfg.AutoApprove = autoApprove
	cfg.TurnTimeout = time.Duration(*timeoutSec) * time.Second

	driver, rpc := newGeminiDriver()
	defer rpc.Close()

	r := runner.New(driver, store, cfg)
	resp, err := r.RunTurn(ctx, runner.Request{
		SessionID: "cli-ask",
		ConvID:    *convID,
		Cwd:       *cwd,
		Model:     *model,
		Mode:      *mode,
		Prompt:    prompt,
		OnStatus: func(s string) {
			fmt.Fprintf(os.Stderr, "[gemini-desktop-acp] %s\n", s)
		},
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	fmt.Println(resp.Text)
	return 0
}
