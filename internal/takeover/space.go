package takeover

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// SpaceProbeResult captures the empirical capability probe of macOS private SkyLight/CGS Space APIs.
type SpaceProbeResult struct {
	MacOSVersion       string          `json:"macos_version"`
	FrameworkLoaded    bool            `json:"framework_loaded"`
	Symbols            map[string]bool `json:"symbols,omitempty"`
	ConnectionID       int             `json:"connection_id"`
	ActiveSpaceID      uint64          `json:"active_space_id"`
	CanDetectSameSpace bool            `json:"can_detect_same_space"`
	CanCreateSpace     bool            `json:"can_create_space"`
	CanMoveWindow      bool            `json:"can_move_window"`
	Degraded           bool            `json:"degraded"`
	DegradeReason      string          `json:"degrade_reason,omitempty"`
	GuideSteps         []string        `json:"guide_steps,omitempty"`
}

// MissionControlGuideSteps returns the concise 2-step manual fallback guide when
// private Space creation/move APIs are unavailable or blocked by SIP.
func MissionControlGuideSteps() []string {
	return []string{
		"打开调度中心（三指上滑或按 Control + 上方向键），点击右上角「+」新建桌面 2，将 Gemini 窗口拖入桌面 2。",
		"在桌面 2 右键程序坞中的 Gemini 图标，依次选择「选项」→「指定到这个桌面」。之后自动化全程后台执行，不抢夺桌面 1 焦点。",
	}
}

// EvaluateDegradation normalizes a SpaceProbeResult and populates fallback guidance whenever
// programmatic Space isolation cannot be guaranteed on the current macOS version.
func EvaluateDegradation(res SpaceProbeResult) SpaceProbeResult {
	if res.MacOSVersion == "" {
		res.MacOSVersion = detectMacOSVersion()
	}
	if !res.FrameworkLoaded {
		res.Degraded = true
		if res.DegradeReason == "" {
			res.DegradeReason = "SkyLight 私有框架不可用，自动降级为手动指定桌面引导"
		}
	} else if res.ConnectionID == 0 {
		res.Degraded = true
		if res.DegradeReason == "" {
			res.DegradeReason = "当前进程无法连接窗口服务（SLSMainConnectionID=0），自动降级为手动指定桌面引导"
		}
	} else if !res.CanCreateSpace || !res.CanMoveWindow {
		res.Degraded = true
		if res.DegradeReason == "" {
			res.DegradeReason = fmt.Sprintf("macOS %s 限制私有桌面创建或迁移接口（受 SIP / 权限约束），自动降级为手动指定桌面引导", res.MacOSVersion)
		}
	}
	if res.Degraded {
		res.GuideSteps = MissionControlGuideSteps()
	}
	return res
}

func detectMacOSVersion() string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "sw_vers", "-productVersion").Output()
	if err != nil {
		return "unknown"
	}
	return strings.TrimSpace(string(out))
}

// ProbeSpaceViaHelper executes `gemini-ax-helper space-probe` and returns a normalized SpaceProbeResult.
func ProbeSpaceViaHelper(ctx context.Context, helperPath string) SpaceProbeResult {
	if strings.TrimSpace(helperPath) == "" {
		return EvaluateDegradation(SpaceProbeResult{
			Degraded:      true,
			DegradeReason: "未找到辅助程序路径，自动降级为手动指定桌面引导",
		})
	}
	pctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	out, err := exec.CommandContext(pctx, helperPath, "space-probe").Output()
	if err != nil {
		return EvaluateDegradation(SpaceProbeResult{
			Degraded:      true,
			DegradeReason: fmt.Sprintf("私有桌面探测失败（%v），自动降级为手动指定桌面引导", err),
		})
	}
	var res SpaceProbeResult
	if err := json.Unmarshal(out, &res); err != nil {
		return EvaluateDegradation(SpaceProbeResult{
			Degraded:      true,
			DegradeReason: "私有桌面探测输出解析失败，自动降级为手动指定桌面引导",
		})
	}
	return EvaluateDegradation(res)
}
