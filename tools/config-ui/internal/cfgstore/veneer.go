package cfgstore

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const geminiBundleID = "com.google.GeminiMacOS"

type veneerRegistryEntry struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	InstalledPath string `json:"installed_path"`
	UpdatedAt     string `json:"updated_at"`
	Config        struct {
		Kind      string `json:"kind"`
		TargetApp struct {
			Path     string `json:"path"`
			Name     string `json:"name"`
			BundleID string `json:"bundle_id"`
		} `json:"target_app"`
	} `json:"config"`
}

// VeneerRegistryPath returns Veneer's standard macOS shortcut registry path.
func VeneerRegistryPath() string {
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return ""
	}
	return filepath.Join(home, "Library", "Application Support", "Veneer", "registry.json")
}

func defaultGeminiAppCandidates() []string {
	home, _ := os.UserHomeDir()
	candidates := []string{
		"/Applications/Gemini-Proxy.app",
		"/Applications/Gemini.app",
	}
	if home != "" {
		candidates = append(candidates, filepath.Join(home, "Applications", "Gemini.app"))
	}
	return candidates
}

// ResolveGeminiLaunchApp returns the preferred macOS .app bundle path to launch Gemini.
// Priority is hardcoded:
//  1. Veneer-created desktop shortcut targeting Gemini (from Veneer registry.json, newest existing)
//  2. Legacy Veneer default path (/Applications/Gemini-Proxy.app)
//  3. System default (/Applications/Gemini.app, then ~/Applications/Gemini.app)
func ResolveGeminiLaunchApp() string {
	return resolveGeminiLaunchAppFrom(VeneerRegistryPath(), defaultGeminiAppCandidates(), os.Stat)
}

// IsGeminiAppInstalled reports whether a launchable Gemini.app bundle exists locally
// (via Veneer shortcut registry or standard macOS Applications paths).
func IsGeminiAppInstalled() bool {
	return isGeminiAppInstalledFrom(VeneerRegistryPath(), defaultGeminiAppCandidates(), os.Stat)
}

func isGeminiAppInstalledFrom(registryPath string, fallbackCandidates []string, statFn func(string) (os.FileInfo, error)) bool {
	if p := findVeneerGeminiApp(registryPath, statFn); p != "" {
		return true
	}
	for _, c := range fallbackCandidates {
		if c == "" {
			continue
		}
		if _, err := statFn(c); err == nil {
			return true
		}
	}
	return false
}

func resolveGeminiLaunchAppFrom(registryPath string, fallbackCandidates []string, statFn func(string) (os.FileInfo, error)) string {
	if p := findVeneerGeminiApp(registryPath, statFn); p != "" {
		return p
	}
	for _, c := range fallbackCandidates {
		if c == "" {
			continue
		}
		if _, err := statFn(c); err == nil {
			return c
		}
	}
	return "/Applications/Gemini.app"
}

func findVeneerGeminiApp(registryPath string, statFn func(string) (os.FileInfo, error)) string {
	if strings.TrimSpace(registryPath) == "" {
		return ""
	}
	data, err := os.ReadFile(registryPath)
	if err != nil || len(data) == 0 {
		return ""
	}
	var entries []veneerRegistryEntry
	if err := json.Unmarshal(data, &entries); err != nil {
		var wrapped struct {
			Shortcuts []veneerRegistryEntry `json:"shortcuts"`
		}
		if err2 := json.Unmarshal(data, &wrapped); err2 != nil {
			return ""
		}
		entries = wrapped.Shortcuts
	}

	var bestPath string
	var bestTime time.Time
	hasBest := false

	for _, e := range entries {
		kind := strings.TrimSpace(e.Config.Kind)
		if kind != "" && !strings.EqualFold(kind, "desktop") {
			continue
		}
		if !isGeminiTargetApp(e.Config.TargetApp.BundleID, e.Config.TargetApp.Path) {
			continue
		}
		installed := ExpandHome(strings.TrimSpace(e.InstalledPath))
		if installed == "" {
			continue
		}
		if _, err := statFn(installed); err != nil {
			continue
		}
		ts := parseVeneerTimestamp(e.UpdatedAt)
		if !hasBest || ts.After(bestTime) {
			bestPath = installed
			bestTime = ts
			hasBest = true
		}
	}
	return bestPath
}

func isGeminiTargetApp(bundleID, targetPath string) bool {
	if strings.EqualFold(strings.TrimSpace(bundleID), geminiBundleID) {
		return true
	}
	clean := strings.ToLower(strings.TrimRight(strings.TrimSpace(targetPath), "/"))
	return strings.HasSuffix(clean, "/gemini.app")
}

func parseVeneerTimestamp(raw string) time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}
	}
	if t, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		return t
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t
	}
	return time.Time{}
}
