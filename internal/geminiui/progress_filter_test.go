package geminiui

import "testing"

func TestIsIgnoredProgressLineBilingual(t *testing.T) {
	ignored := []string{
		"Gemini is AI and can make mistakes.",
		"Regenerate",
		"More actions",
		"Dec 27 at 3:42\u202fPM",
		"Today at 10:05 AM",
		"View backup",
		"Files backed up for this task",
		"查看备份",
		"已为本次任务备份 2 个文件",
		"12月27日 15:42",
	}
	for _, s := range ignored {
		if !isIgnoredProgressLine(s) {
			t.Errorf("expected %q to be ignored", s)
		}
	}

	kept := []string{
		"Wrote the confirmation result to the specified file.",
		"Running shell command",
		"正在读取文件",
	}
	for _, s := range kept {
		if isIgnoredProgressLine(s) {
			t.Errorf("expected %q to be kept as real progress step", s)
		}
	}
}
