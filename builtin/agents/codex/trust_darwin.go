package codex

import (
	"context"
	"os/exec"
)

// Validate both Apple Developer ID signatures before executing even --version.
func trustedExecutable(ctx context.Context, path, name string) bool {
	requirement := `anchor apple generic and certificate leaf[subject.OU] = "2DC432GLL2" and identifier "` + name + `"`
	cmd := exec.CommandContext(ctx, "/usr/bin/codesign", "--verify", "--strict", "-R="+requirement, path)
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	return cmd.Run() == nil
}
