package platforms

import (
	"context"
	"net/http"
	"time"

	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/attachment"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/registry"
)

// AttachmentApplication interprets saved native references and downloads through
// the already selected account runtime. Discovery is pure, never read authority.
// The host retains saved-source admission, Calls, budgets and late-result checks.
type AttachmentApplication struct {
	Discover func(string, platform.SourceRef) ImageReferences
	Match    func(string, platform.SourceRef, string, bool) bool
	Account  func(notification.State, platform.SourceRef, AttachmentAccountHost) (registry.Account, error)
	Download func(context.Context, AttachmentHost, platform.SourceRef, string, attachment.ImageLimits) ([]byte, string, error)
}

type SavedImage struct {
	Path, Identity string
	Supported      bool
	Positions      []int
}

type ImageReferences struct {
	Images              []SavedImage
	References, Omitted int
}

// Lookup resolves only this operation's provider, under the original Room gate.
// Native states and credentials remain owned by their existing stores.
type AttachmentAccountHost struct {
	Lookup             func(string) (registry.Account, error)
	Identity, Conflict error
}

type AttachmentHost struct {
	Runtime   ConnectionRuntime
	Account   registry.Account
	Transport http.RoundTripper
	Acquire   func(context.Context, time.Duration) (context.Context, platform.AccessCredential, func() error, error)
}

func (c *Catalog) Attachments(provider string) (AttachmentApplication, bool) {
	if c != nil {
		for _, d := range c.definitions {
			if d.Type.Provider == provider && d.Attachments != nil {
				return *d.Attachments, true
			}
		}
	}
	return AttachmentApplication{}, false
}

func (c *Catalog) FindImages(saved string, source platform.SourceRef) ImageReferences {
	if a, ok := c.Attachments(source.Provider); ok {
		return a.Discover(saved, source)
	}
	return ImageReferences{}
}
