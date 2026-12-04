package platforms

import (
	"errors"
	"github.com/go-aie/teamx/internal/platform/registry"
	"io"
)

// ApplicationCommand is a local admin invocation, before trusted config/token I/O.
type ApplicationCommand struct {
	Action, ConfigPath, InputPath, ApplicationID string
	Help                                         bool
}
type ApplicationUpdate struct {
	Application registry.Application `json:"application"`
	Version     uint64               `json:"version"`
	Settle      bool                 `json:"settle,omitempty"`
}

// OAuthApplications supplies the existing hosted application control plane.
// Catalog construction only copies these callbacks; Open runs at service startup.
type OAuthApplications struct {
	Provider, Path, Command, Help, StorageFile, CallbackPath string
	GrantProvider                                            func(string) bool
	ParseCommand                                             func([]string, io.Writer) (ApplicationCommand, error)
	PrepareCommand                                           func(ApplicationCommand, []byte, string, func() (string, error)) ([]byte, error)
	Decode                                                   func([]byte, string) (ApplicationUpdate, error)
	Open                                                     func(registry.ApplicationStore) (registry.OAuthApplicationCatalog, error)
	Prepare                                                  func(registry.Application, string) registry.Application
}

func (c *Catalog) OAuthApplications(provider string) *OAuthApplications {
	if c == nil {
		return nil
	}
	for _, d := range c.definitions {
		if d.Type.Provider == provider && d.OAuthApplications != nil {
			v := *d.OAuthApplications
			return &v
		}
	}
	return nil
}

func (c *Catalog) ApplicationRoute(path string) (string, *OAuthApplications) {
	for _, d := range c.Definitions() {
		if a := d.OAuthApplications; a != nil && a.Path == path {
			return d.Type.Provider, a
		}
	}
	return "", nil
}
func (c *Catalog) ApplicationCommand(command string) *OAuthApplications {
	for _, d := range c.Definitions() {
		if a := d.OAuthApplications; a != nil && a.Command == command {
			return a
		}
	}
	return nil
}

var ErrApplicationRequest = errors.New("invalid application request")
