//go:build !darwin

package installer

func activateProcessByPID(int) bool {
	return false
}
