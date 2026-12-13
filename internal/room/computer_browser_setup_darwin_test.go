package room

import (
	"context"
	"os/exec"
	"reflect"
	"testing"
)

func TestPrepareBrowser(t *testing.T) {
	const dir = "/tmp/TeamX Test/extension"
	want := [][]string{{"/usr/bin/open", "-a", "Google Chrome", "chrome://extensions/"}, {"/usr/bin/open", "-R", dir}}
	for _, failAt := range []int{0, 1, 2} {
		var calls [][]string
		run := func(ctx context.Context, path string, args ...string) *exec.Cmd {
			calls = append(calls, append([]string{path}, args...))
			if len(calls) == failAt {
				return exec.CommandContext(ctx, "/usr/bin/false")
			}
			return exec.CommandContext(ctx, "/usr/bin/true")
		}
		err := prepareBrowser(t.Context(), dir, run)
		count := len(want)
		if failAt != 0 {
			count = failAt
		}
		if (err != nil) != (failAt != 0) || !reflect.DeepEqual(calls, want[:count]) {
			t.Fatalf("failAt %d calls %q err %v", failAt, calls, err)
		}
	}
}
