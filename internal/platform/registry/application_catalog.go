package registry

import (
	"context"
	"fmt"
)

type Application struct {
	OAuthApplication
	Name   string `json:"name"`
	Status string `json:"status"`
	Secret string `json:"secret,omitempty"`
}

func (Application) Format(s fmt.State, _ rune) { fmt.Fprint(s, "[REDACTED service application]") }

// Snapshot is private control-plane data. Only Public may be returned to users.
type ApplicationSnapshot struct {
	Version      int           `json:"version"`
	Applications []Application `json:"applications"`
}

func (ApplicationSnapshot) Format(s fmt.State, _ rune) {
	fmt.Fprint(s, "[REDACTED service application catalog]")
}

type ApplicationStore struct {
	OtherGrant func(applicationID string, nativeUserID int64, spaceID string) (bool, error)
	Load       func() (ApplicationSnapshot, error)
	Save       func(ApplicationSnapshot) error
}

// OAuthApplicationCatalog is the original control-plane owner, not a Space cache.
type OAuthApplicationCatalog interface {
	Public() []Application
	Impact(string) []map[string]string
	RequiresRestart() bool
	Update(context.Context, Application, uint64) (Application, error)
	Settle(context.Context, string) error
	ForSpace(string, string) OAuthApplicationSource
	Close(context.Context) error
}
