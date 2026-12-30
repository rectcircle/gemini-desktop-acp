//go:build !unix

package updater

type FileLock struct{}

func AcquireLock(_ string) (*FileLock, error) {
	return &FileLock{}, nil
}

func (l *FileLock) Release() {}
