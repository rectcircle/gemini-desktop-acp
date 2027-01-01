//go:build !darwin

package updater

import "errors"

func launchDetachedSwapScript(_ string) error {
	return errors.New("automatic in-place app replacement is only supported on macOS")
}
