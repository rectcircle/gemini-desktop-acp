//go:build darwin

package acpclient

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
)

type acpProcess interface {
	Stdin() io.WriteCloser
	Stdout() io.ReadCloser
	Wait() error
	Kill() error
}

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

type disclaimedProc struct {
	pid    int
	stdin  *os.File
	stdout *os.File
	exited atomic.Bool
}

func (p *disclaimedProc) Stdin() io.WriteCloser { return p.stdin }
func (p *disclaimedProc) Stdout() io.ReadCloser { return p.stdout }

func (p *disclaimedProc) Wait() error {
	var ws syscall.WaitStatus
	for {
		_, err := syscall.Wait4(p.pid, &ws, 0, nil)
		if err == syscall.EINTR {
			continue
		}
		p.exited.Store(true)
		if err != nil {
			return err
		}
		if !ws.Exited() || ws.ExitStatus() != 0 {
			return fmt.Errorf("exit status %d", ws.ExitStatus())
		}
		return nil
	}
}

func (p *disclaimedProc) Kill() error {
	if p.exited.Load() {
		return nil
	}
	// Send SIGTERM first so gemini-desktop-acp can cleanly terminate background MCP shell tasks.
	_ = syscall.Kill(p.pid, syscall.SIGTERM)
	deadline := time.Now().Add(600 * time.Millisecond)
	for time.Now().Before(deadline) {
		if p.exited.Load() || syscall.Kill(p.pid, 0) != nil {
			return nil
		}
		time.Sleep(30 * time.Millisecond)
	}
	if p.exited.Load() {
		return nil
	}
	return syscall.Kill(p.pid, syscall.SIGKILL)
}

type execProc struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout io.ReadCloser
}

func (p *execProc) Stdin() io.WriteCloser { return p.stdin }
func (p *execProc) Stdout() io.ReadCloser { return p.stdout }
func (p *execProc) Wait() error           { return p.cmd.Wait() }
func (p *execProc) Kill() error {
	if p.cmd != nil && p.cmd.Process != nil {
		_ = p.cmd.Process.Signal(syscall.SIGTERM)
		deadline := time.Now().Add(600 * time.Millisecond)
		for time.Now().Before(deadline) {
			if p.cmd.Process.Signal(syscall.Signal(0)) != nil {
				return nil
			}
			time.Sleep(30 * time.Millisecond)
		}
		return p.cmd.Process.Kill()
	}
	return nil
}

func startExecProcess(bin string, extraEnv []string) (acpProcess, error) {
	cmd := exec.Command(bin)
	cmd.Env = mergeEnv(os.Environ(), extraEnv)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, err
	}
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		return nil, err
	}
	return &execProc{cmd: cmd, stdin: stdin, stdout: stdout}, nil
}

// startACPProcess launches gemini-desktop-acp with macOS TCC responsibility disclaimed
// (responsibility_spawnattrs_setdisclaim). Without disclaiming, gemini-desktop-acp and
// its child gemini-ax-helper inherit GeminiACPConfig.app as their TCC responsible process,
// causing Accessibility checks to fail even when gemini-ax-helper itself is authorized.
func startACPProcess(bin string, extraEnv []string) (acpProcess, error) {
	apis := loadDarwinSpawnAPIs()
	if !apis.ready {
		return startExecProcess(bin, extraEnv)
	}

	stdinR, stdinW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	stdoutR, stdoutW, err := os.Pipe()
	if err != nil {
		_ = stdinR.Close()
		_ = stdinW.Close()
		return nil, err
	}
	devNull, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		_ = stdinR.Close()
		_ = stdinW.Close()
		_ = stdoutR.Close()
		_ = stdoutW.Close()
		return nil, err
	}

	var actions uintptr
	if rc := apis.fileActionsInit(&actions); rc != 0 {
		_ = stdinR.Close()
		_ = stdinW.Close()
		_ = stdoutR.Close()
		_ = stdoutW.Close()
		_ = devNull.Close()
		return nil, fmt.Errorf("posix_spawn_file_actions_init: %d", rc)
	}
	defer apis.fileActionsDestroy(&actions)

	_ = apis.fileActionsClose(&actions, int32(stdinW.Fd()))
	_ = apis.fileActionsClose(&actions, int32(stdoutR.Fd()))
	_ = apis.fileActionsDup2(&actions, int32(stdinR.Fd()), 0)
	_ = apis.fileActionsDup2(&actions, int32(stdoutW.Fd()), 1)
	_ = apis.fileActionsDup2(&actions, int32(devNull.Fd()), 2)
	if stdinR.Fd() > 2 {
		_ = apis.fileActionsClose(&actions, int32(stdinR.Fd()))
	}
	if stdoutW.Fd() > 2 {
		_ = apis.fileActionsClose(&actions, int32(stdoutW.Fd()))
	}
	if devNull.Fd() > 2 {
		_ = apis.fileActionsClose(&actions, int32(devNull.Fd()))
	}

	var attr uintptr
	if rc := apis.attrInit(&attr); rc != 0 {
		_ = stdinR.Close()
		_ = stdinW.Close()
		_ = stdoutR.Close()
		_ = stdoutW.Close()
		_ = devNull.Close()
		return nil, fmt.Errorf("posix_spawnattr_init: %d", rc)
	}
	defer apis.attrDestroy(&attr)

	_ = apis.setDisclaim(&attr, 1)

	pathBytes := append([]byte(bin), 0)
	argvBack, argvPtrs := cStringSlice([]string{bin})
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

	_ = stdinR.Close()
	_ = stdoutW.Close()
	_ = devNull.Close()
	if rc != 0 {
		_ = stdinW.Close()
		_ = stdoutR.Close()
		return nil, fmt.Errorf("posix_spawn(%s): errno %d", bin, rc)
	}

	return &disclaimedProc{
		pid:    int(pid),
		stdin:  stdinW,
		stdout: stdoutR,
	}, nil
}
