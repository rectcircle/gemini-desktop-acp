//go:build !darwin

package health

import "context"

func runDisclaimedCmd(ctx context.Context, name string, args ...string) ([]byte, error) {
	return defaultRunCmdWithEnv(ctx, nil, name, args...)
}

func runDisclaimedCmdWithEnv(ctx context.Context, extraEnv []string, name string, args ...string) ([]byte, error) {
	return defaultRunCmdWithEnv(ctx, extraEnv, name, args...)
}
