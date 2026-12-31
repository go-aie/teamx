package opencsg

import (
	"context"
	"os"
	"os/exec"
	"testing"
	"time"
)

// No installed DSH or model account is needed for the transport state machine.
func TestRoutingLifecycle(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node.js required for the routing contract")
	}
	// Include both Node inputs in the Go test cache key.
	for _, file := range []string{"provider.mjs", "provider.test.mjs"} {
		if _, err := os.ReadFile(file); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(ctx, node, "--test", "provider.test.mjs").CombinedOutput(); err != nil {
		t.Fatalf("routing contract: %v\n%s", err, out)
	}
}
