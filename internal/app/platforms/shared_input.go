package platforms

import "github.com/go-aie/teamx/internal/platform/notification"

type SharedProjectInput struct{ Label string }

// The existing project Inbox has one codec and one source. Its durable shape
// stays fixed; this declaration selects the application that may feed it.
func (c *Catalog) SharedProjectInput() (notification.SourceID, SharedProjectInput, bool) {
	if c != nil {
		for _, d := range c.definitions {
			for _, s := range d.Sources {
				if s.SharedProjectInput != nil {
					return s.ID, *s.SharedProjectInput, true
				}
			}
		}
	}
	return notification.SourceID{}, SharedProjectInput{}, false
}
