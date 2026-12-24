//go:build e2e

package claude

import (
	"context"
	"time"

	"github.com/go-aie/teamx/agent"
)

// NativeDialogue is the comparison arm only. It uses the same private
// directory, model, permission flags and MCP tools without Room delivery.
func (f Factory) NativeDialogue(ctx context.Context, l agent.Launch, questions []string, finish func(int, time.Duration) error) error {
	c, err := f.Open(ctx, l, false)
	if err != nil {
		return err
	}
	s := c.(*session)
	for i, q := range questions {
		start := time.Now()
		use, stop := context.WithTimeout(ctx, l.TurnTimeout)
		err = s.run(use, uuid(), q, questions[:i+1], i != 0)
		stop()
		if err != nil {
			return err
		}
		if err = finish(i, time.Since(start)); err != nil {
			return err
		}
	}
	return nil
}
