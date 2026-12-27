//go:build darwin && cgo

package ax

/*
#include <spawn.h>
#include <stdlib.h>
#include <unistd.h>

extern int responsibility_spawnattrs_setdisclaim(posix_spawnattr_t *attrs, int disclaim) __attribute__((weak_import));

static int spawn_disclaimed_helper(
    pid_t *out_pid,
    const char *path,
    char *const argv[],
    char *const envp[],
    int stdin_r, int stdin_w,
    int stdout_r, int stdout_w,
    int devnull
) {
    posix_spawn_file_actions_t actions;
    int rc = posix_spawn_file_actions_init(&actions);
    if (rc != 0) return rc;

    posix_spawn_file_actions_addclose(&actions, stdin_w);
    posix_spawn_file_actions_addclose(&actions, stdout_r);
    posix_spawn_file_actions_adddup2(&actions, stdin_r, 0);
    posix_spawn_file_actions_adddup2(&actions, stdout_w, 1);
    posix_spawn_file_actions_adddup2(&actions, devnull, 2);
    if (stdin_r > 2) posix_spawn_file_actions_addclose(&actions, stdin_r);
    if (stdout_w > 2) posix_spawn_file_actions_addclose(&actions, stdout_w);
    if (devnull > 2) posix_spawn_file_actions_addclose(&actions, devnull);

    posix_spawnattr_t attr;
    rc = posix_spawnattr_init(&attr);
    if (rc != 0) {
        posix_spawn_file_actions_destroy(&actions);
        return rc;
    }
    if (responsibility_spawnattrs_setdisclaim != NULL) {
        responsibility_spawnattrs_setdisclaim(&attr, 1);
    }

    rc = posix_spawn(out_pid, path, &actions, &attr, argv, envp);
    posix_spawnattr_destroy(&attr);
    posix_spawn_file_actions_destroy(&actions);
    return rc;
}
*/
import "C"

import (
	"fmt"
	"io"
	"os"
	"sync/atomic"
	"syscall"
	"unsafe"
)

type helperProc interface {
	Stdin() io.WriteCloser
	Stdout() io.ReadCloser
	Wait() error
	Kill() error
}

type disclaimedHelperProc struct {
	pid    int
	stdin  *os.File
	stdout *os.File
	exited atomic.Bool
}

func (p *disclaimedHelperProc) Stdin() io.WriteCloser { return p.stdin }
func (p *disclaimedHelperProc) Stdout() io.ReadCloser { return p.stdout }

func (p *disclaimedHelperProc) Wait() error {
	var ws syscall.WaitStatus
	for {
		_, err := syscall.Wait4(p.pid, &ws, 0, nil)
		if err == syscall.EINTR {
			continue
		}
		p.exited.Store(true)
		return err
	}
}

func (p *disclaimedHelperProc) Kill() error {
	if p.exited.Load() {
		return nil
	}
	return syscall.Kill(p.pid, syscall.SIGKILL)
}

func makeCStringArray(items []string) ([]*C.char, func()) {
	arr := make([]*C.char, len(items)+1)
	for i, s := range items {
		arr[i] = C.CString(s)
	}
	arr[len(items)] = nil
	cleanup := func() {
		for i := 0; i < len(items); i++ {
			C.free(unsafe.Pointer(arr[i]))
		}
	}
	return arr, cleanup
}

// startHelperProcess spawns gemini-ax-helper with macOS TCC responsibility disclaimed
// (responsibility_spawnattrs_setdisclaim) so macOS evaluates gemini-ax-helper's own
// Accessibility grant rather than inheriting gemini-desktop-acp or a parent GUI app.
func startHelperProcess(binPath string, args ...string) (helperProc, error) {
	stdinR, stdinW, err := os.Pipe()
	if err != nil {
		return nil, fmt.Errorf("ax helper stdin pipe: %w", err)
	}
	stdoutR, stdoutW, err := os.Pipe()
	if err != nil {
		_ = stdinR.Close()
		_ = stdinW.Close()
		return nil, fmt.Errorf("ax helper stdout pipe: %w", err)
	}
	devNull, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		_ = stdinR.Close()
		_ = stdinW.Close()
		_ = stdoutR.Close()
		_ = stdoutW.Close()
		return nil, fmt.Errorf("ax helper devnull: %w", err)
	}

	cPath := C.CString(binPath)
	defer C.free(unsafe.Pointer(cPath))

	argv, freeArgv := makeCStringArray(append([]string{binPath}, args...))
	defer freeArgv()

	envp, freeEnvp := makeCStringArray(os.Environ())
	defer freeEnvp()

	var pid C.pid_t
	rc := C.spawn_disclaimed_helper(
		&pid,
		cPath,
		&argv[0],
		&envp[0],
		C.int(stdinR.Fd()),
		C.int(stdinW.Fd()),
		C.int(stdoutR.Fd()),
		C.int(stdoutW.Fd()),
		C.int(devNull.Fd()),
	)

	_ = stdinR.Close()
	_ = stdoutW.Close()
	_ = devNull.Close()

	if rc != 0 {
		_ = stdinW.Close()
		_ = stdoutR.Close()
		return nil, fmt.Errorf("posix_spawn(%s): errno %d", binPath, int(rc))
	}

	return &disclaimedHelperProc{
		pid:    int(pid),
		stdin:  stdinW,
		stdout: stdoutR,
	}, nil
}
