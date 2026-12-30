package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/rectcircle/gemini-desktop-acp/internal/ax"
	"github.com/rectcircle/gemini-desktop-acp/internal/geminiui"
)

func runDebug(ctx context.Context, args []string) int {
	if len(args) == 0 {
		printDebugUsage()
		return 2
	}
	sub := args[0]
	rest := args[1:]

	switch sub {
	case "rpc":
		return runDebugRPC(ctx, rest)
	case "batch":
		return runDebugBatch(ctx, rest)
	case "tree":
		return runDebugTree(ctx, rest)
	case "toolbar":
		return runDebugToolbar(ctx, rest)
	case "probe-folder-picker":
		return runDebugProbeFolderPicker(ctx, rest)
	case "help", "--help", "-h":
		printDebugUsage()
		return 0
	default:
		fmt.Fprintf(os.Stderr, "unknown debug subcommand: %s\n", sub)
		printDebugUsage()
		return 2
	}
}

func printDebugUsage() {
	fmt.Fprintf(os.Stderr, `Usage:
  gemini-desktop-acp debug rpc <method> [json-params]
      Execute one generic AX RPC method and print JSON result.

  gemini-desktop-acp debug batch [--stop-on-error]
      Read NDJSON commands from stdin and execute them in ONE persistent AX session
      (so element refs like "e1" stay valid across steps). Supports special local ops:
        {"op":"sleep","ms":200}
        {"method":"app.find","params":{"bundle_id":"com.google.GeminiMacOS"}}
        {"method":"ui.query","params":{"root_ref":"$last_win","match":{...}}}

  gemini-desktop-acp debug tree [--bundle <id>] [--path-contains <hint>] [--max-depth <n>] [--prune-roles <csv>]
      Dump the AX tree of an app's windows (default bundle: %s).

  gemini-desktop-acp debug toolbar [--bundle <id>] [--path-contains <hint>]
      Dump direct children of Gemini.app's composer toolbar (parent of tab_stop_model_selector).
`, geminiui.GeminiBundleID)
}

func runDebugRPC(ctx context.Context, args []string) int {
	if len(args) < 1 {
		fmt.Fprintln(os.Stderr, "error: method is required")
		return 2
	}
	method := args[0]
	var params any
	if len(args) >= 2 && strings.TrimSpace(args[1]) != "" {
		if err := json.Unmarshal([]byte(args[1]), &params); err != nil {
			fmt.Fprintf(os.Stderr, "error: invalid json params: %v\n", err)
			return 2
		}
	}

	rpc := ax.NewRPCClient("")
	defer rpc.Close()

	var result json.RawMessage
	if err := rpc.Call(ctx, method, params, &result); err != nil {
		out := map[string]any{"ok": false, "method": method, "error": err.Error()}
		enc, _ := json.MarshalIndent(out, "", "  ")
		fmt.Println(string(enc))
		return 1
	}
	out := map[string]any{"ok": true, "method": method, "result": result}
	enc, _ := json.MarshalIndent(out, "", "  ")
	fmt.Println(string(enc))
	return 0
}

type debugBatchStep struct {
	ID     any            `json:"id,omitempty"`
	Op     string         `json:"op,omitempty"`
	MS     int            `json:"ms,omitempty"`
	Method string         `json:"method,omitempty"`
	Params map[string]any `json:"params,omitempty"`
}

func runDebugBatch(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("debug batch", flag.ContinueOnError)
	stopOnErr := fs.Bool("stop-on-error", false, "abort remaining steps on first error")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	rpc := ax.NewRPCClient("")
	defer rpc.Close()

	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)

	exitCode := 0
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		var step debugBatchStep
		if err := json.Unmarshal([]byte(line), &step); err != nil {
			writeDebugLine(map[string]any{"ok": false, "error": "invalid json line: " + err.Error()})
			exitCode = 1
			if *stopOnErr {
				return exitCode
			}
			continue
		}
		if step.Op == "sleep" {
			d := time.Duration(step.MS) * time.Millisecond
			if d > 0 {
				time.Sleep(d)
			}
			writeDebugLine(map[string]any{"ok": true, "id": step.ID, "op": "sleep", "ms": step.MS})
			continue
		}
		if step.Method == "" {
			writeDebugLine(map[string]any{"ok": false, "id": step.ID, "error": "missing method or op"})
			exitCode = 1
			if *stopOnErr {
				return exitCode
			}
			continue
		}
		var res json.RawMessage
		err := rpc.Call(ctx, step.Method, step.Params, &res)
		if err != nil {
			writeDebugLine(map[string]any{"ok": false, "id": step.ID, "method": step.Method, "error": err.Error()})
			exitCode = 1
			if *stopOnErr {
				return exitCode
			}
			continue
		}
		writeDebugLine(map[string]any{"ok": true, "id": step.ID, "method": step.Method, "result": res})
	}
	if err := scanner.Err(); err != nil && err != io.EOF {
		fmt.Fprintf(os.Stderr, "read stdin error: %v\n", err)
		return 1
	}
	return exitCode
}

func writeDebugLine(v any) {
	b, _ := json.Marshal(v)
	fmt.Println(string(b))
}

func runDebugTree(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("debug tree", flag.ContinueOnError)
	bundle := fs.String("bundle", geminiui.GeminiBundleID, "target app bundle ID")
	pathContains := fs.String("path-contains", "/Veneer/", "prefer app instance whose bundle path contains this substring")
	maxDepth := fs.Int("max-depth", 8, "max tree depth")
	pruneRaw := fs.String("prune-roles", "AXScrollArea,AXOutline,AXTable,AXWebArea", "comma-separated roles to prune")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	var pruneRoles []string
	for _, r := range strings.Split(*pruneRaw, ",") {
		if t := strings.TrimSpace(r); t != "" {
			pruneRoles = append(pruneRoles, t)
		}
	}

	rpc := ax.NewRPCClient("")
	defer rpc.Close()

	apps, err := rpc.FindApps(ctx, *bundle, *pathContains)
	if err != nil || len(apps) == 0 {
		out := map[string]any{"ok": false, "error": fmt.Sprintf("app not found: %s (%v)", *bundle, err)}
		enc, _ := json.MarshalIndent(out, "", "  ")
		fmt.Println(string(enc))
		return 1
	}
	wins, err := rpc.Windows(ctx, apps[0].Ref)
	if err != nil {
		out := map[string]any{"ok": false, "error": err.Error()}
		enc, _ := json.MarshalIndent(out, "", "  ")
		fmt.Println(string(enc))
		return 1
	}
	type winTree struct {
		Window ax.NodeInfo `json:"window"`
		Lines  []string    `json:"lines"`
	}
	var outWins []winTree
	for _, w := range wins {
		lines, _ := rpc.Tree(ctx, w.Ref, *maxDepth, pruneRoles)
		outWins = append(outWins, winTree{Window: w, Lines: lines})
	}
	enc, _ := json.MarshalIndent(map[string]any{
		"ok":      true,
		"app":     apps[0],
		"windows": outWins,
	}, "", "  ")
	fmt.Println(string(enc))
	return 0
}

func runDebugToolbar(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("debug toolbar", flag.ContinueOnError)
	bundle := fs.String("bundle", geminiui.GeminiBundleID, "target app bundle ID")
	pathContains := fs.String("path-contains", "/Veneer/", "prefer app instance whose bundle path contains this substring")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	rpc := ax.NewRPCClient("")
	defer rpc.Close()

	apps, err := rpc.FindApps(ctx, *bundle, *pathContains)
	if err != nil || len(apps) == 0 {
		out := map[string]any{"ok": false, "error": fmt.Sprintf("app not found: %s (%v)", *bundle, err)}
		enc, _ := json.MarshalIndent(out, "", "  ")
		fmt.Println(string(enc))
		return 1
	}
	wins, err := rpc.Windows(ctx, apps[0].Ref)
	if err != nil || len(wins) == 0 {
		out := map[string]any{"ok": false, "error": fmt.Sprintf("no windows: %v", err)}
		enc, _ := json.MarshalIndent(out, "", "  ")
		fmt.Println(string(enc))
		return 1
	}
	mw := wins[0]
	for _, w := range wins {
		if w.ID != "open-panel" {
			mw = w
			break
		}
	}
	sels, _ := rpc.Query(ctx, ax.QueryOpts{
		RootRef:  mw.Ref,
		MaxDepth: 16,
		Limit:    1,
		Match:    ax.QueryMatch{IDExact: "tab_stop_model_selector"},
	})
	if len(sels) == 0 {
		out := map[string]any{"ok": false, "error": "tab_stop_model_selector not found", "window": mw}
		enc, _ := json.MarshalIndent(out, "", "  ")
		fmt.Println(string(enc))
		return 1
	}
	parent, _ := rpc.Parent(ctx, sels[0].Ref)
	if parent == nil {
		out := map[string]any{"ok": false, "error": "toolbar parent not found"}
		enc, _ := json.MarshalIndent(out, "", "  ")
		fmt.Println(string(enc))
		return 1
	}
	children, _ := rpc.Children(ctx, parent.Ref, nil, true)
	enc, _ := json.MarshalIndent(map[string]any{
		"ok":       true,
		"app":      apps[0],
		"window":   mw,
		"toolbar":  parent,
		"children": children,
	}, "", "  ")
	fmt.Println(string(enc))
	return 0
}

func runDebugProbeFolderPicker(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("debug probe-folder-picker", flag.ContinueOnError)
	dir := fs.String("dir", "", "target folder path to attach")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	driver, rpc := newGeminiDriver()
	defer rpc.Close()

	probe, err := driver.ProbeFolderPicker(ctx, *dir)
	if err != nil {
		out := map[string]any{"ok": false, "error": err.Error()}
		enc, _ := json.MarshalIndent(out, "", "  ")
		fmt.Println(string(enc))
		return 1
	}
	enc, _ := json.MarshalIndent(map[string]any{"ok": true, "probe": probe}, "", "  ")
	fmt.Println(string(enc))
	return 0
}
