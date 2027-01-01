//go:build darwin

package updater

import (
	"os"
	"os/exec"
	"sync"
	"syscall"
	"unsafe"

	"github.com/ebitengine/purego"
)

const darwinPosixSpawnSetSID = 0x0400

type swapSpawnAPIs struct {
	ready            bool
	attrInit         func(attr *uintptr) int32
	attrDestroy      func(attr *uintptr) int32
	attrSetFlags     func(attr *uintptr, flags int16) int32
	setDisclaim      func(attr *uintptr, disclaim int32) int32
	posixSpawn       func(pid *int32, path string, fileActions uintptr, attr *uintptr, argv **byte, envp **byte) int32
}

var (
	swapSpawnOnce sync.Once
	swapSpawn     swapSpawnAPIs
)

func loadSwapSpawnAPIs() *swapSpawnAPIs {
	swapSpawnOnce.Do(func() {
		lib, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_LAZY)
		if err != nil {
			return
		}
		if _, err := purego.Dlsym(lib, "responsibility_spawnattrs_setdisclaim"); err != nil {
			return
		}
		purego.RegisterLibFunc(&swapSpawn.attrInit, lib, "posix_spawnattr_init")
		purego.RegisterLibFunc(&swapSpawn.attrDestroy, lib, "posix_spawnattr_destroy")
		purego.RegisterLibFunc(&swapSpawn.attrSetFlags, lib, "posix_spawnattr_setflags")
		purego.RegisterLibFunc(&swapSpawn.setDisclaim, lib, "responsibility_spawnattrs_setdisclaim")
		purego.RegisterLibFunc(&swapSpawn.posixSpawn, lib, "posix_spawn")
		swapSpawn.ready = true
	})
	return &swapSpawn
}

func makeSwapCStringArray(items []string) ([]*byte, [][]byte) {
	backing := make([][]byte, len(items))
	ptrs := make([]*byte, len(items)+1)
	for i, s := range items {
		b := append([]byte(s), 0)
		backing[i] = b
		ptrs[i] = &b[0]
	}
	ptrs[len(items)] = nil
	return ptrs, backing
}

// launchDetachedSwapScript spawns /bin/sh <scriptPath> in a new session (SETSID)
// and disclaimed from Gemini ACP.app's TCC responsibility chain so it survives
// the app's graceful exit and avoids cross-bundle App Management attribution.
func launchDetachedSwapScript(scriptPath string) error {
	apis := loadSwapSpawnAPIs()
	if apis.ready {
		var attr uintptr
		if apis.attrInit(&attr) == 0 {
			defer apis.attrDestroy(&attr)
			_ = apis.attrSetFlags(&attr, darwinPosixSpawnSetSID)
			_ = apis.setDisclaim(&attr, 1)

			argvPtrs, argvBack := makeSwapCStringArray([]string{"/bin/sh", scriptPath})
			envPtrs, envBack := makeSwapCStringArray(os.Environ())
			var pid int32
			rc := apis.posixSpawn(&pid, "/bin/sh", 0, &attr, &argvPtrs[0], &envPtrs[0])
			_ = argvBack
			_ = envBack
			_ = unsafe.Pointer(&argvPtrs[0])
			if rc == 0 {
				return nil
			}
		}
	}

	cmd := exec.Command("/bin/sh", scriptPath)
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd.Start()
}
