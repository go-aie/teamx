//go:build e2e

package codex

import (
	"bufio"
	"io"
	"strings"
	"testing"
)

// On resume the thread totals already include earlier work. Duplicate
// notifications and updates for another turn must not inflate this sample.
func TestMemberTurnUsage(t *testing.T) {
	const update = `{"method":"thread/tokenUsage/updated","params":{"threadId":"th","turnId":"current","tokenUsage":{"total":{"inputTokens":116,"cachedInputTokens":80,"outputTokens":23},"last":{"inputTokens":16,"cachedInputTokens":10,"outputTokens":3}}}}`
	input := strings.Join([]string{
		`{"id":1,"result":{"turn":{"id":"current"}}}`,
		strings.NewReplacer("current", "past", "116", "100").Replace(update),
		update, update,
		`{"method":"thread/tokenUsage/updated","params":{"threadId":"th","turnId":"current","tokenUsage":{"total":{"inputTokens":136,"cachedInputTokens":95,"outputTokens":28},"last":{"inputTokens":20,"cachedInputTokens":15,"outputTokens":5}}}}`,
		`{"method":"turn/completed","params":{"threadId":"th","turn":{"id":"current","status":"completed"}}}`,
	}, "\n")
	var stats SendStats
	s := server{in: io.Discard, lines: bufio.NewScanner(strings.NewReader(input)), observeTurn: stats.observe}
	if _, _, err := s.run(t.Context(), "th", "worker", "call", "test", nil); err != nil {
		t.Fatal(err)
	}
	if stats.Updates != 2 || stats.Input != 36 || stats.MaxInput != 20 || stats.Cached != 25 || stats.Output != 8 {
		t.Fatalf("usage updates=%d input=%d cached=%d output=%d", stats.Updates, stats.Input, stats.Cached, stats.Output)
	}
}
