package runner

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"
)

var (
	sysLangOnce    sync.Once
	sysLangChinese bool
)

func isChineseLocale(s string) bool {
	v := strings.ToLower(strings.Trim(strings.TrimSpace(s), `"'`))
	return strings.HasPrefix(v, "zh") || v == "chinese"
}

// parseFirstAppleLanguage extracts the top-ranked language code from
// `defaults read -g AppleLanguages` output, e.g.:
//
//	(
//	    "zh-Hans-CN",
//	    "en-US"
//	)
func parseFirstAppleLanguage(output string) string {
	for _, line := range strings.Split(output, "\n") {
		for _, part := range strings.Split(line, ",") {
			tok := strings.Trim(strings.TrimSpace(part), "()\"' ")
			if tok != "" {
				return tok
			}
		}
	}
	return ""
}

func detectLocaleFromEnv(getenv func(string) string) (string, bool) {
	for _, key := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		v := strings.TrimSpace(getenv(key))
		if v == "" || strings.EqualFold(v, "C") || strings.EqualFold(v, "POSIX") {
			continue
		}
		return v, true
	}
	return "", false
}

func detectSystemIsChinese() bool {
	sysLangOnce.Do(func() {
		if runtime.GOOS == "darwin" {
			ctx, cancel := context.WithTimeout(context.Background(), 1*time.Second)
			defer cancel()
			if out, err := exec.CommandContext(ctx, "defaults", "read", "-g", "AppleLanguages").Output(); err == nil {
				if first := parseFirstAppleLanguage(string(out)); first != "" {
					sysLangChinese = isChineseLocale(first)
					return
				}
			}
		}
		if loc, ok := detectLocaleFromEnv(os.Getenv); ok {
			sysLangChinese = isChineseLocale(loc)
			return
		}
		sysLangChinese = false
	})
	return sysLangChinese
}

// useChinesePrompt decides whether assembled prompt-engineering instructions
// should be emitted in Chinese (true) or English (false).
func useChinesePrompt(cfgLang string) bool {
	v := strings.ToLower(strings.TrimSpace(cfgLang))
	if v == "" || v == "auto" {
		return detectSystemIsChinese()
	}
	return isChineseLocale(v)
}
