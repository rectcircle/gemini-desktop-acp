package updater

import (
	"bytes"
	"encoding/xml"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const defaultApplicationsAppPath = "/Applications/Gemini ACP.app"

// ReadBundleShortVersion parses CFBundleShortVersionString from <appBundlePath>/Contents/Info.plist
// using pure Go XML decoding (zero CGO, zero subprocess overhead).
func ReadBundleShortVersion(appBundlePath string) string {
	clean := filepath.Clean(strings.TrimSpace(appBundlePath))
	if clean == "" || clean == "." {
		return ""
	}
	data, err := os.ReadFile(filepath.Join(clean, "Contents", "Info.plist"))
	if err != nil || len(data) == 0 {
		return ""
	}
	return parsePlistShortVersion(data)
}

func parsePlistShortVersion(data []byte) string {
	dec := xml.NewDecoder(bytes.NewReader(data))
	expectValue := false
	for {
		tok, err := dec.Token()
		if err == io.EOF || err != nil {
			return ""
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch se.Name.Local {
		case "key":
			var keyName string
			if err := dec.DecodeElement(&keyName, &se); err != nil {
				return ""
			}
			expectValue = strings.TrimSpace(keyName) == "CFBundleShortVersionString"
		case "string":
			if expectValue {
				var val string
				if err := dec.DecodeElement(&val, &se); err != nil {
					return ""
				}
				return strings.TrimSpace(val)
			}
		default:
			if expectValue {
				expectValue = false
			}
		}
	}
}

// ReadInstalledVersionOnDisk returns the currently installed CFBundleShortVersionString on disk.
// For Homebrew Cask installations launched from inside a versioned Caskroom path,
// /Applications/Gemini ACP.app is checked first because `brew upgrade --cask` replaces
// the /Applications bundle atomically.
func ReadInstalledVersionOnDisk(appBundlePath string, caskroomDirs []string) string {
	return readInstalledVersionOnDisk(appBundlePath, caskroomDirs, defaultApplicationsAppPath)
}

func readInstalledVersionOnDisk(appBundlePath string, caskroomDirs []string, applicationsAppPath string) string {
	if len(caskroomDirs) == 0 {
		caskroomDirs = DefaultCaskroomDirs
	}
	clean := filepath.Clean(strings.TrimSpace(appBundlePath))
	inCaskroom := false
	if clean != "" && clean != "." {
		for _, dir := range caskroomDirs {
			cleanDir := filepath.Clean(strings.TrimSpace(dir))
			if cleanDir != "" && (clean == cleanDir || strings.HasPrefix(clean, cleanDir+string(filepath.Separator))) {
				inCaskroom = true
				break
			}
		}
	}
	if inCaskroom || clean == "" || clean == "." {
		if v := ReadBundleShortVersion(applicationsAppPath); v != "" {
			return v
		}
	}
	if clean != "" && clean != "." {
		return ReadBundleShortVersion(clean)
	}
	return ""
}

// ShouldAutoCloseAfterBrewUpgrade reports whether the installed version on disk
// already matches the target online latest version, meaning a brew upgrade has
// completed and the update dialog should close automatically.
func ShouldAutoCloseAfterBrewUpgrade(installedVersion, latestVersion string) bool {
	inst := normalizeVersionTag(installedVersion)
	lat := normalizeVersionTag(latestVersion)
	return inst != "" && lat != "" && inst == lat
}

// InstalledVersionOnDisk reads the current bundle version on disk for this Manager.
func (m *Manager) InstalledVersionOnDisk() string {
	if m == nil {
		return ""
	}
	return ReadInstalledVersionOnDisk(m.AppBundlePath, m.CaskroomDirs)
}
