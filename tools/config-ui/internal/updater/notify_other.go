//go:build !darwin

package updater

func SendNativeNotification(_, _ string) error {
	return nil
}
