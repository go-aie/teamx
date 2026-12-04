package gmail

import (
	"context"
	"encoding/json"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/app/platformtools"
	native "github.com/go-aie/teamx/internal/platform/gmail"
	"strings"
	"testing"
)

type mockHost struct {
	q     native.ReadRequest
	reads int
}

func (h *mockHost) Messages(_ context.Context, q platformtools.MessageReadRequest) (json.RawMessage, error) {
	h.reads++
	_ = json.Unmarshal(*q.Messages, &h.q)
	return json.RawMessage(`{"complete":true}`), nil
}
func (h *mockHost) Read(context.Context, platformtools.ReadRequest) (json.RawMessage, error) {
	h.reads++
	return json.RawMessage(`{"complete":true}`), nil
}
func TestGmailToolCommandsStrictlyUseTheAdmittedReader(t *testing.T) {
	for _, args := range [][]string{{"search", "--query", "in:inbox", "--limit", "1", "--json"}, {"message", "read", "--id", "ab", "--json"}, {"thread", "read", "--id", "cd", "--cursor", "opaque", "--limit", "1"}, {"inbox", "metadata"}} {
		h := new(mockHost)
		b, e := (reader{h}).Run(t.Context(), "exact-entry", args)
		if e != nil || h.reads != 1 || string(b) != "{\"complete\":true}\n" {
			t.Fatal(args, e, h.reads)
		}
	}
	for _, args := range [][]string{{"send"}, {"message", "read", "--id", "ab", "--limit", "1"}, {"search", "--query", "x", "--query", "y"}, {"search", "--query", "x", "--endpoint", "evil"}, {"thread", "read", "--id", "../profile"}, {"search", "--query", "x", "--limit", "0"}, {"search", "--query", "x", "--json", "--json"}, {"message", "read", "--id", "ab", "--cursor", "old"}, {"inbox", "metadata", "--limit", "4"}} {
		h := new(mockHost)
		if _, e := (reader{h}).Run(t.Context(), "entry", args); e == nil || h.reads != 0 {
			t.Fatal(args, e, h.reads)
		}
	}
	h := new(mockHost)
	b, e := (reader{h}).Run(t.Context(), "exact-entry", []string{"thread", "read", "--help"})
	if e != nil || h.reads != 0 || !strings.Contains(string(b), "exact-entry") {
		t.Fatal(e)
	}
}
func TestGmailReadOnlyContributionIsCompleteWithoutNotifications(t *testing.T) {
	c, e := platforms.NewCatalog(Definition)
	if e != nil {
		t.Fatal(e)
	}
	refs, ok := c.ReferenceCapabilities("gmail")
	if !ok || refs.Resolve == nil || refs.Read == nil || len(refs.Actions) != 0 {
		t.Fatal("missing read-only references")
	}
	d := Declaration()
	if d.References == nil || d.Connection.Bind().AccountTarget == nil || d.Input != nil || len(d.Sources) != 0 {
		t.Fatal("incorrect selected capability")
	}
}

func TestGmailAuthorizationRejectsAmbiguousConnectionCapabilities(t *testing.T) {
	for _, change := range []func(*platforms.Definition){
		func(d *platforms.Definition) { d.Connection.Authentication = &platforms.Authentication{} },
		func(d *platforms.Definition) { d.Connection.BrowserAuthorization = &platforms.BrowserAuthorization{} },
		func(d *platforms.Definition) { d.ProfileAuthorization = &platforms.ProfileAuthorization{} },
	} {
		_, err := platforms.NewCatalog(func() platforms.Definition {
			d := Definition()
			change(&d)
			return d
		})
		if err == nil {
			t.Fatal("ambiguous OAuth/native/profile connection accepted")
		}
	}
}
