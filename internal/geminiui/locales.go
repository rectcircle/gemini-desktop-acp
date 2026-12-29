package geminiui

import (
	"embed"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/rectcircle/gemini-desktop-acp/internal/ax"
)

//go:embed locales/*.json
var embeddedLocalesFS embed.FS

// UILocalePack defines all locale-specific UI text matchers for macOS Gemini.app.
// Built-in packs (locales/*.json) are embedded into the binary and merged automatically.
// Users can drop additional or override *.json packs into ~/.local/share/gemini-desktop-acp/ui-locales/
// (or GEMINI_DESKTOP_UI_LOCALES_DIR) to support new languages or Gemini.app copy changes without rebuilding.
type UILocalePack struct {
	Locale                     string              `json:"locale"`
	AuxWindowTitles            []string            `json:"aux_window_titles,omitempty"`
	SidebarBusySuffixes        []string            `json:"sidebar_busy_suffixes,omitempty"`
	SidebarPinnedSuffixes      []string            `json:"sidebar_pinned_suffixes,omitempty"`
	NewChatLabels              []string            `json:"new_chat_labels,omitempty"`
	CopyResponseLabels         []string            `json:"copy_response_labels,omitempty"`
	StopRespondingLabels       []string            `json:"stop_responding_labels,omitempty"`
	ContinueButtonIDs          []string            `json:"continue_button_ids,omitempty"`
	AllowKeywords              []string            `json:"allow_keywords,omitempty"`
	AllowOnceKeywords          []string            `json:"allow_once_keywords,omitempty"`
	AllowAlwaysKeywords        []string            `json:"allow_always_keywords,omitempty"`
	DenyKeywords               []string            `json:"deny_keywords,omitempty"`
	FolderPickerKeywords       []string            `json:"folder_picker_keywords,omitempty"`
	AddNewFolderKeywords       []string            `json:"add_new_folder_keywords,omitempty"`
	ModelLabelKeywords         []string            `json:"model_label_keywords,omitempty"`
	LockedModelKeywords        []string            `json:"locked_model_keywords,omitempty"`
	ModelElementAliases        map[string][]string `json:"model_element_aliases,omitempty"`
	IgnoredProgressExact       []string            `json:"ignored_progress_exact,omitempty"`
	IgnoredProgressContains    []string            `json:"ignored_progress_contains,omitempty"`
	BackupRowKeywords          []string            `json:"backup_row_keywords,omitempty"`
	TimestampPrefixes          []string            `json:"timestamp_prefixes,omitempty"`
	TimestampContainsWithColon []string            `json:"timestamp_contains_with_colon,omitempty"`
	TimestampAtAMPM            bool                `json:"timestamp_at_am_pm,omitempty"`
}

// UIMatcher holds the merged, normalized locale matchers used by Driver.
type UIMatcher struct {
	auxWindowTitles            []string
	sidebarBusySuffixes        []string
	sidebarPinnedSuffixes      []string
	newChatLabels              map[string]bool
	copyResponseLabels         map[string]bool
	stopRespondingLabels       map[string]bool
	continueButtonIDs          map[string]bool
	allowKeywords              []string
	allowOnceKeywords          []string
	allowAlwaysKeywords        []string
	denyKeywords               []string
	folderPickerKeywords       []string
	addNewFolderKeywords       []string
	modelLabelKeywords         []string
	lockedModelKeywords        []string
	elementAliases             map[string][]string // canonical element (e.g. "neon") -> lowercase aliases (e.g. ["neon", "氖"])
	elementOrder               []string            // deterministic iteration order
	ignoredProgressExact       map[string]bool
	ignoredProgressContains    []string
	backupRowKeywords          []string
	timestampPrefixes          []string
	timestampContainsWithColon []string
	timestampAtAMPM            bool
}

var defaultUI = LoadDefaultUIMatcher()

// DefaultUserLocalesDir returns ~/.local/share/gemini-desktop-acp/ui-locales
// (or GEMINI_DESKTOP_UI_LOCALES_DIR if explicitly set).
func DefaultUserLocalesDir() string {
	if env := strings.TrimSpace(os.Getenv("GEMINI_DESKTOP_UI_LOCALES_DIR")); env != "" {
		return env
	}
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return ""
	}
	return filepath.Join(home, ".local", "share", "gemini-desktop-acp", "ui-locales")
}

// LoadDefaultUIMatcher loads all embedded locale packs and merges any external *.json
// packs found in DefaultUserLocalesDir().
func LoadDefaultUIMatcher() *UIMatcher {
	return LoadUIMatcherWithOverrideDir(DefaultUserLocalesDir())
}

// LoadUIMatcherWithOverrideDir loads all embedded locale packs plus any *.json packs in extraDir.
func LoadUIMatcherWithOverrideDir(extraDir string) *UIMatcher {
	var packs []UILocalePack

	entries, err := fs.ReadDir(embeddedLocalesFS, "locales")
	if err == nil {
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".json") {
				continue
			}
			raw, rerr := embeddedLocalesFS.ReadFile("locales/" + e.Name())
			if rerr != nil {
				continue
			}
			var p UILocalePack
			if json.Unmarshal(raw, &p) == nil {
				packs = append(packs, p)
			}
		}
	}

	if strings.TrimSpace(extraDir) != "" {
		if userEntries, uerr := os.ReadDir(extraDir); uerr == nil {
			for _, e := range userEntries {
				if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".json") {
					continue
				}
				raw, rerr := os.ReadFile(filepath.Join(extraDir, e.Name()))
				if rerr != nil {
					continue
				}
				var p UILocalePack
				if json.Unmarshal(raw, &p) == nil {
					packs = append(packs, p)
				}
			}
		}
	}

	return NewUIMatcher(packs...)
}

// NewUIMatcher compiles one or more UILocalePacks into a normalized UIMatcher.
func NewUIMatcher(packs ...UILocalePack) *UIMatcher {
	m := &UIMatcher{
		newChatLabels:        map[string]bool{},
		copyResponseLabels:   map[string]bool{},
		stopRespondingLabels: map[string]bool{},
		continueButtonIDs:    map[string]bool{},
		elementAliases:       map[string][]string{},
		ignoredProgressExact: map[string]bool{},
	}

	addSlice := func(dst *[]string, seen map[string]bool, items []string) {
		for _, it := range items {
			low := strings.ToLower(strings.TrimSpace(it))
			if low == "" || seen[low] {
				continue
			}
			seen[low] = true
			*dst = append(*dst, low)
		}
	}
	addRawSlice := func(dst *[]string, seen map[string]bool, items []string) {
		for _, it := range items {
			low := strings.ToLower(it)
			if low == "" || seen[low] {
				continue
			}
			seen[low] = true
			*dst = append(*dst, low)
		}
	}

	seenAux := map[string]bool{}
	seenBusy := map[string]bool{}
	seenPinned := map[string]bool{}
	seenAllow := map[string]bool{}
	seenAllowOnce := map[string]bool{}
	seenAllowAlways := map[string]bool{}
	seenDeny := map[string]bool{}
	seenFolder := map[string]bool{}
	seenAddFolder := map[string]bool{}
	seenModelKw := map[string]bool{}
	seenLocked := map[string]bool{}
	seenIgnoredContains := map[string]bool{}
	seenBackup := map[string]bool{}
	seenTsPrefix := map[string]bool{}
	seenTsColon := map[string]bool{}
	seenAlias := map[string]map[string]bool{}

	for _, p := range packs {
		addSlice(&m.auxWindowTitles, seenAux, p.AuxWindowTitles)
		addRawSlice(&m.sidebarBusySuffixes, seenBusy, p.SidebarBusySuffixes)
		addRawSlice(&m.sidebarPinnedSuffixes, seenPinned, p.SidebarPinnedSuffixes)
		for _, it := range p.NewChatLabels {
			if low := strings.ToLower(strings.TrimSpace(it)); low != "" {
				m.newChatLabels[low] = true
			}
		}
		for _, it := range p.CopyResponseLabels {
			if low := strings.ToLower(strings.TrimSpace(it)); low != "" {
				m.copyResponseLabels[low] = true
			}
		}
		for _, it := range p.StopRespondingLabels {
			if low := strings.ToLower(strings.TrimSpace(it)); low != "" {
				m.stopRespondingLabels[low] = true
			}
		}
		for _, it := range p.ContinueButtonIDs {
			if trimmed := strings.TrimSpace(it); trimmed != "" {
				m.continueButtonIDs[trimmed] = true
			}
		}
		addSlice(&m.allowKeywords, seenAllow, p.AllowKeywords)
		addSlice(&m.allowOnceKeywords, seenAllowOnce, p.AllowOnceKeywords)
		addSlice(&m.allowAlwaysKeywords, seenAllowAlways, p.AllowAlwaysKeywords)
		addSlice(&m.denyKeywords, seenDeny, p.DenyKeywords)
		addSlice(&m.folderPickerKeywords, seenFolder, p.FolderPickerKeywords)
		addSlice(&m.addNewFolderKeywords, seenAddFolder, p.AddNewFolderKeywords)
		addSlice(&m.modelLabelKeywords, seenModelKw, p.ModelLabelKeywords)
		addSlice(&m.lockedModelKeywords, seenLocked, p.LockedModelKeywords)
		for _, it := range p.IgnoredProgressExact {
			if low := strings.ToLower(strings.TrimSpace(it)); low != "" {
				m.ignoredProgressExact[low] = true
			}
		}
		addSlice(&m.ignoredProgressContains, seenIgnoredContains, p.IgnoredProgressContains)
		addSlice(&m.backupRowKeywords, seenBackup, p.BackupRowKeywords)
		addRawSlice(&m.timestampPrefixes, seenTsPrefix, p.TimestampPrefixes)
		addSlice(&m.timestampContainsWithColon, seenTsColon, p.TimestampContainsWithColon)
		if p.TimestampAtAMPM {
			m.timestampAtAMPM = true
		}

		for canon, aliases := range p.ModelElementAliases {
			c := strings.ToLower(strings.TrimSpace(canon))
			if c == "" {
				continue
			}
			if seenAlias[c] == nil {
				seenAlias[c] = map[string]bool{}
				m.elementOrder = append(m.elementOrder, c)
			}
			// Always include canonical English element name as an alias of itself.
			if !seenAlias[c][c] {
				seenAlias[c][c] = true
				m.elementAliases[c] = append(m.elementAliases[c], c)
			}
			for _, a := range aliases {
				al := strings.ToLower(strings.TrimSpace(a))
				if al != "" && !seenAlias[c][al] {
					seenAlias[c][al] = true
					m.elementAliases[c] = append(m.elementAliases[c], al)
				}
			}
		}
	}

	sort.Strings(m.elementOrder)
	return m
}

func containsAny(low string, needles []string) bool {
	for _, n := range needles {
		if strings.Contains(low, n) {
			return true
		}
	}
	return false
}

func (m *UIMatcher) IsAuxWindow(w ax.NodeInfo) bool {
	if w.ID == "open-panel" {
		return true
	}
	t := strings.ToLower(strings.TrimSpace(w.Title))
	if t == "" {
		return false
	}
	return containsAny(t, m.auxWindowTitles)
}

func (m *UIMatcher) IsSidebarRowBusy(desc string) bool {
	trimmed := strings.ToLower(strings.TrimSpace(desc))
	for _, s := range m.sidebarBusySuffixes {
		if strings.HasSuffix(trimmed, s) {
			return true
		}
	}
	return false
}

func (m *UIMatcher) IsPinnedSidebarRow(desc string) bool {
	trimmed := strings.ToLower(strings.TrimSpace(desc))
	for _, s := range m.sidebarPinnedSuffixes {
		if strings.HasSuffix(trimmed, s) {
			return true
		}
	}
	return false
}

func (m *UIMatcher) IsNewChatNode(n ax.NodeInfo) bool {
	if n.Role != "AXButton" {
		return false
	}
	id := strings.ToLower(n.ID)
	if strings.Contains(id, "new_chat") || strings.Contains(id, "newchat") {
		return true
	}
	desc := strings.ToLower(strings.TrimSpace(n.Desc))
	title := strings.ToLower(strings.TrimSpace(n.Title))
	return m.newChatLabels[desc] || m.newChatLabels[title]
}

func (m *UIMatcher) IsNewChatMenuTitle(title string) bool {
	return m.newChatLabels[strings.ToLower(strings.TrimSpace(title))]
}

func (m *UIMatcher) IsCopyNode(n ax.NodeInfo) bool {
	if n.ID == "copy-button" {
		return true
	}
	if n.Role != "AXButton" {
		return false
	}
	return m.copyResponseLabels[strings.ToLower(strings.TrimSpace(n.Desc))]
}

func (m *UIMatcher) IsStopNode(n ax.NodeInfo) bool {
	if n.ID == "stop_button" {
		return true
	}
	if n.Role != "AXButton" {
		return false
	}
	return m.stopRespondingLabels[strings.ToLower(strings.TrimSpace(n.Desc))]
}

func (m *UIMatcher) IsDenyText(combined string) bool {
	return containsAny(strings.ToLower(combined), m.denyKeywords)
}

func (m *UIMatcher) IsAllowNode(n ax.NodeInfo) bool {
	if n.Role != "AXButton" || !n.Enabled {
		return false
	}
	if m.continueButtonIDs[n.ID] {
		return true
	}
	combined := strings.ToLower(strings.TrimSpace(n.ID + " " + n.Title + " " + n.Desc))
	if m.IsDenyText(combined) {
		return false
	}
	return containsAny(combined, m.allowKeywords)
}

func (m *UIMatcher) PickBestAllowButton(btns []ax.NodeInfo) (ax.NodeInfo, bool) {
	var best ax.NodeInfo
	bestRank := 0
	for _, b := range btns {
		if !m.IsAllowNode(b) {
			continue
		}
		combined := strings.ToLower(strings.TrimSpace(b.ID + " " + b.Title + " " + b.Desc))
		rank := 1
		switch {
		case containsAny(combined, m.allowOnceKeywords):
			rank = 3
		case m.continueButtonIDs[b.ID] || !containsAny(combined, m.allowAlwaysKeywords):
			rank = 2
		}
		if rank > bestRank {
			best = b
			bestRank = rank
		}
	}
	return best, bestRank > 0
}

func (m *UIMatcher) IsFolderPickerNode(n ax.NodeInfo) bool {
	if n.Role != "AXButton" && n.Role != "AXPopUpButton" && n.Role != "AXMenuButton" {
		return false
	}
	if !n.Enabled {
		return false
	}
	id := strings.ToLower(n.ID)
	switch id {
	case "tab_stop_model_selector", "send_button", "stop_button", "mic_button", "expand_button":
		return false
	}
	combined := strings.ToLower(strings.TrimSpace(id + " " + n.Title + " " + n.Desc + " " + n.Help))
	return containsAny(combined, m.folderPickerKeywords)
}

func (m *UIMatcher) IsAddNewFolderText(low string) bool {
	return containsAny(strings.ToLower(low), m.addNewFolderKeywords)
}

func (m *UIMatcher) TextMatchesKeywords(text string, keywords []string) bool {
	if len(keywords) == 0 {
		return false
	}
	low := strings.ToLower(text)
	for _, kw := range keywords {
		if strings.Contains(low, kw) {
			continue
		}
		matchedAlias := false
		for _, canon := range m.elementOrder {
			aliases := m.elementAliases[canon]
			kwInGroup := false
			for _, a := range aliases {
				if kw == a {
					kwInGroup = true
					break
				}
			}
			if !kwInGroup {
				continue
			}
			for _, a := range aliases {
				if strings.Contains(low, a) {
					matchedAlias = true
					break
				}
			}
			if matchedAlias {
				break
			}
		}
		if !matchedAlias {
			return false
		}
	}
	return true
}

func (m *UIMatcher) NormalizeModelID(label string) string {
	low := strings.ToLower(label)
	for _, canon := range m.elementOrder {
		if containsAny(low, m.elementAliases[canon]) {
			return "gemini-4-" + canon
		}
	}
	switch {
	case strings.Contains(low, "thinking"):
		return "gemini-thinking"
	case strings.Contains(low, "pro"):
		return "gemini-pro"
	case strings.Contains(low, "flash"):
		return "gemini-flash"
	}
	var b strings.Builder
	for _, ch := range low {
		if (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') {
			b.WriteRune(ch)
		} else if b.Len() > 0 && !strings.HasSuffix(b.String(), "-") {
			b.WriteByte('-')
		}
	}
	slug := strings.Trim(b.String(), "-")
	if slug == "" {
		return "gemini-custom"
	}
	return "gemini-" + slug
}

func (m *UIMatcher) LooksLikeModelLabel(label string) bool {
	low := strings.ToLower(label)
	for _, canon := range m.elementOrder {
		if containsAny(low, m.elementAliases[canon]) {
			return true
		}
	}
	return containsAny(low, m.modelLabelKeywords)
}

func (m *UIMatcher) IsLockedModelLabel(label string) bool {
	return containsAny(strings.ToLower(label), m.lockedModelKeywords)
}

func (m *UIMatcher) IsTimestampProgressLine(s string) bool {
	norm := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(s, "\u202f", " ")))
	if len(norm) > 36 {
		return false
	}
	if m.timestampAtAMPM && strings.Contains(norm, " at ") && (strings.HasSuffix(norm, " am") || strings.HasSuffix(norm, " pm")) {
		return true
	}
	if strings.Contains(norm, ":") {
		for _, pfx := range m.timestampPrefixes {
			if strings.HasPrefix(norm, pfx) {
				return true
			}
		}
		for _, tok := range m.timestampContainsWithColon {
			if strings.Contains(norm, tok) {
				return true
			}
		}
	}
	return false
}

func (m *UIMatcher) IsIgnoredProgressLine(raw string) bool {
	s := strings.TrimSpace(raw)
	if len([]rune(s)) < 2 || len([]rune(s)) > 160 {
		return true
	}
	if m.IsTimestampProgressLine(s) {
		return true
	}
	low := strings.ToLower(s)
	if m.ignoredProgressExact[low] {
		return true
	}
	return containsAny(low, m.ignoredProgressContains)
}

func (m *UIMatcher) IsBackupRowMeta(meta string) bool {
	return containsAny(strings.ToLower(meta), m.backupRowKeywords)
}
