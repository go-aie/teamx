//go:build e2e && darwin

package room

import (
	"context"
	"crypto/rand"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/go-aie/teamx/builtin/agents/codex"
)

func TestRemoteCodexNative(t *testing.T) {
	mode := os.Getenv("TEAMX_R0C_NATIVE")
	if mode != "text" && mode != "echo" {
		t.Skip("use the R0c baseline driver")
	}
	compareNativeCodex(t, mode, baselineDialogue(t))
}
func compareNativeCodex(t *testing.T, mode string, steps []memberExchange) {
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Minute)
	defer cancel()
	dir := t.TempDir()
	start := time.Now()
	err := codex.NativeDialogue(ctx, dir, func(p *codex.SendProbe) error {
		fmt.Println("runtime darwin", p.Version, codex.Model)
		for i, step := range steps {
			if i > 0 {
				start = time.Now()
			}
			fmt.Printf("sample %d native=%s\n", i+1, mode)
			var answer string
			var ready time.Duration
			calls := 0
			var send func(context.Context, string, string) (string, error)
			if mode == "echo" {
				send = func(_ context.Context, _ string, text string) (string, error) {
					calls++
					ready = time.Since(start)
					answer = text
					return fmt.Sprintf("Published at seq %d.", 2*(i+1)), nil
				}
			}
			text, err := p.NativeTurn(ctx, step.question, send)
			if err != nil {
				return err
			}
			if mode == "text" {
				answer = text
				ready = time.Since(start)
			}
			fmt.Printf("result turn=%d answer_ms=%d completed_ms=%d calls=%d\n", i+1, ready.Milliseconds(), time.Since(start).Milliseconds(), calls)
			want := 1
			if step.answer == "" {
				want = 0
			}
			if answer != step.answer || mode == "echo" && calls != want {
				return fmt.Errorf("turn %d: incorrect answer or send count", i+1)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	fmt.Printf("closed_ms=%d\n", time.Since(start).Milliseconds())
}

func TestRoomInboxComparisons(t *testing.T) {
	mode := os.Getenv("TEAMX_REMOTE_MEMBER_REAL")
	if mode != "d4a-pairs" && mode != "d5a-pairs" {
		t.Skip("isolated real model comparison")
	}
	paths := []string{"native", "page", "inbox"}
	for i := range 3 {
		code := rand.Text()[:7]
		t.Setenv("TEAMX_R0C_CODE", code)
		var batches []memberExchange
		steps := d4aDialogue(t)
		if mode == "d5a-pairs" {
			batches = batchDialogue(code)
			steps = batches
		}
		for j := range paths {
			path := paths[(i+j)%len(paths)]
			for _, backend := range []string{"claude", "codex"} {
				t.Run(backend+"-"+path, func(t *testing.T) {
					switch path {
					case "native":
						if backend == "claude" {
							compareNativeClaude(t, steps)
						} else {
							compareNativeCodex(t, "echo", steps)
						}
					case "page":
						runRemoteDialogue(t, "d4a-"+backend+"-page", nil, batches)
					case "inbox":
						runRemoteDialogue(t, "d4a-"+backend, nil, batches)
					}
				})
			}
		}
	}
}
