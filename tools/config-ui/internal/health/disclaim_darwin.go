//go:build darwin

package health

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"github.com/ebitengine/purego"
)

type darwinSpawnAPIs struct {
	ready bool

	fileActionsInit    func(actions *uintptr) int32
	fileActionsDestroy func(actions *uintptr) int32
	fileActionsClose   func(actions *uintptr, fd int32) int32
	fileActionsDup2    func(actions *uintptr, fd int32, newfd int32) int32
	attrInit           func(attr *uintptr) int32
	attrDestroy        func(attr *uintptr) int32
	setDisclaim        func(attr *uintptr, disclaim int32) int32
	posixSpawn         func(pid *int32, path *byte, actions *uintptr, attr *uintptr, argv **byte, envp **byte) int32
}

var (
	spawnAPIsOnce sync.Once
	spawnAPIs     darwinSpawnAPIs
)

func loadDarwinSpawnAPIs() *darwinSpawnAPIs {
	spawnAPIsOnce.Do(func() {
		lib, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_LAZY)
		if err != nil {
			return
		}
		if _, err := purego.Dlsym(lib, "responsibility_spawnattrs_setdisclaim"); err != nil {
			return
		}
		purego.RegisterLibFunc(&spawnAPIs.fileActionsInit, lib, "posix_spawn_file_actions_init")
		purego.RegisterLibFunc(&spawnAPIs.fileActionsDestroy, lib, "posix_spawn_file_actions_destroy")
		purego.RegisterLibFunc(&spawnAPIs.fileActionsClose, lib, "posix_spawn_file_actions_addclose")
		purego.RegisterLibFunc(&spawnAPIs.fileActionsDup2, lib, "posix_spawn_file_actions_adddup2")
		purego.RegisterLibFunc(&spawnAPIs.attrInit, lib, "posix_spawnattr_init")
		purego.RegisterLibFunc(&spawnAPIs.attrDestroy, lib, "posix_spawnattr_destroy")
		purego.RegisterLibFunc(&spawnAPIs.setDisclaim, lib, "responsibility_spawnattrs_setdisclaim")
		purego.RegisterLibFunc(&spawnAPIs.posixSpawn, lib, "posix_spawn")
		spawnAPIs.ready = true
	})
	return &spawnAPIs
}

func cStringSlice(items []string) (backing [][]byte, ptrs []*byte) {
	backing = make([][]byte, len(items))
	ptrs = make([]*byte, len(items)+1)
	for i, s := range items {
		b := append([]byte(s), 0)
		backing[i] = b
		ptrs[i] = &b[0]
	}
	ptrs[len(items)] = nil
	return backing, ptrs
}

func mergeEnv(base, overrides []string) []string {
	if len(overrides) == 0 {
		return base
	}
	overrideKeys := make(map[string]string, len(overrides))
	for _, kv := range overrides {
		if idx := strings.IndexByte(kv, '='); idx > 0 {
			overrideKeys[kv[:idx]] = kv
		}
	}
	out := make([]string, 0, len(base)+len(overrideKeys))
	seen := make(map[string]bool, len(overrideKeys))
	for _, kv := range base {
		if idx := strings.IndexByte(kv, '='); idx > 0 {
			k := kv[:idx]
			if repl, ok := overrideKeys[k]; ok {
				if !seen[k] {
					out = append(out, repl)
					seen[k] = true
				}
				continue
			}
		}
		out = append(out, kv)
	}
	for _, kv := range overrides {
		if idx := strings.IndexByte(kv, '='); idx > 0 {
			k := kv[:idx]
			if !seen[k] {
				out = append(out, kv)
				seen[k] = true
			}
		}
	}
	return out
}

// runDisclaimedCmd spawns `name args...` with macOS TCC responsibility disclaimed.
func runDisclaimedCmd(ctx context.Context, name string, args ...string) ([]byte, error) {
	return runDisclaimedCmdWithEnv(ctx, nil, name, args...)
}

// runDisclaimedCmdWithEnv spawns `name args...` with macOS TCC responsibility disclaimed
// (responsibility_spawnattrs_setdisclaim) and optional environment overrides.
// This matches the exact spawn mechanism used by acpclient at runtime so health checks
// exercise the real GeminiACPConfig.app -> gemini-desktop-acp -> gemini-ax-helper chain.
func runDisclaimedCmdWithEnv(ctx context.Context, extraEnv []string, name string, args ...string) ([]byte, error) {
	apis := loadDarwinSpawnAPIs()
	if !apis.ready {
		return defaultRunCmdWithEnv(ctx, extraEnv, name, args...)
	}

	rPipe, wPipe, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	devNull, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		_ = rPipe.Close()
		_ = wPipe.Close()
		return nil, err
	}

	var actions uintptr
	if rc := apis.fileActionsInit(&actions); rc != 0 {
		_ = rPipe.Close()
		_ = wPipe.Close()
		_ = devNull.Close()
		return nil, fmt.Errorf("posix_spawn_file_actions_init: %d", rc)
	}
	defer apis.fileActionsDestroy(&actions)

	_ = apis.fileActionsClose(&actions, int32(rPipe.Fd()))
	_ = apis.fileActionsDup2(&actions, int32(wPipe.Fd()), 1)
	_ = apis.fileActionsDup2(&actions, int32(devNull.Fd()), 0)
	_ = apis.fileActionsDup2(&actions, int32(devNull.Fd()), 2)
	if wPipe.Fd() > 2 {
		_ = apis.fileActionsClose(&actions, int32(wPipe.Fd()))
	}
	if devNull.Fd() > 2 {
		_ = apis.fileActionsClose(&actions, int32(devNull.Fd()))
	}

	var attr uintptr
	if rc := apis.attrInit(&attr); rc != 0 {
		_ = rPipe.Close()
		_ = wPipe.Close()
		_ = devNull.Close()
		return nil, fmt.Errorf("posix_spawnattr_init: %d", rc)
	}
	defer apis.attrDestroy(&attr)

	_ = apis.setDisclaim(&attr, 1)

	pathBytes := append([]byte(name), 0)
	argvStrs := append([]string{name}, args...)
	argvBack, argvPtrs := cStringSlice(argvStrs)
	envBack, envPtrs := cStringSlice(mergeEnv(os.Environ(), extraEnv))

	var pid int32
	rc := apis.posixSpawn(
		&pid,
		&pathBytes[0],
		&actions,
		&attr,
		(**byte)(unsafe.Pointer(&argvPtrs[0])),
		(**byte)(unsafe.Pointer(&envPtrs[0])),
	)
	runtime.KeepAlive(pathBytes)
	runtime.KeepAlive(argvBack)
	runtime.KeepAlive(argvPtrs)
	runtime.KeepAlive(envBack)
	runtime.KeepAlive(envPtrs)

	_ = wPipe.Close()
	_ = devNull.Close()
	if rc != 0 {
		_ = rPipe.Close()
		return nil, fmt.Errorf("posix_spawn(%s): errno %d", name, rc)
	}

	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = syscall.Kill(int(pid), syscall.SIGKILL)
		case <-done:
		}
	}()

	var out bytes.Buffer
	_, readErr := io.Copy(&out, rPipe)
	_ = rPipe.Close()

	var ws syscall.WaitStatus
	for {
		_, waitErr := syscall.Wait4(int(pid), &ws, 0, nil)
		if waitErr == syscall.EINTR {
			continue
		}
		break
	}
	close(done)

	if ctx.Err() != nil {
		return out.Bytes(), ctx.Err()
	}
	if readErr != nil {
		return out.Bytes(), readErr
	}
	if !ws.Exited() || ws.ExitStatus() != 0 {
		return out.Bytes(), fmt.Errorf("exit status %d", ws.ExitStatus())
	}
	return out.Bytes(), nil
}
