package room

import (
	"context"
	"encoding/json"
	"errors"
	"unicode/utf8"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/app/platformtools"
	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
	"github.com/go-aie/teamx/internal/inputstream"
	"github.com/go-aie/teamx/internal/membertools"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/registry"
)

// Pin the public binding before preparing a runtime. Even a disable/enable
// cycle on the same account invalidates the result and its continuations.
type memberReadGrant struct {
	sends                         bool
	action                        uint64
	id, generation, fingerprint   string
	revision, version, credential uint64
	account                       platform.AccountIdentity
	authorization                 platform.AuthorizationEvidence
}

func (g *memberReadGrant) check(m *roomManager, f toolBindingsFile, e platforms.ToolEntry, file registry.Snapshot, name string) error {
	b := e.Binding
	if m.platformCatalog.MemberRead(e.Definition.Provider) == nil || !validMemberActions(b.ActionAuthorization, g.sends && m.memberSendProvider(e.Definition.Provider)) || len(b.CapabilityEvidence) != 0 {
		return ErrIdentity
	}
	for _, p := range file.Platforms {
		if e.MatchesConnection(p) && p.ToolEntryID == name {
			current := memberReadGrant{
				sends: g.sends, id: p.ID, generation: p.Generation, revision: f.TargetRevisions[toolBindingKey(b)],
				version: p.Version, credential: p.CredentialVersion, account: p.Validation.Account,
				// Admission pins the verified profile or OAuth grant on use.
				// Help never asks for credentials.
				fingerprint:   g.fingerprint,
				authorization: g.authorization,
			}
			if b.ActionAuthorization != nil {
				current.action = b.ActionAuthorization.Revision
			}
			if current.revision == 0 || g.revision != 0 && *g != current {
				return ErrConflict
			}
			if g.revision == 0 {
				*g = current
			}
			return nil
		}
	}
	return ErrIdentity
}

// Never embed the full host. Adding a method to Host must require an explicit
// decision here. Only native account message reads may leave the server.
type memberReadHost struct{ host builtinToolHost }

func (h memberReadHost) Admit(ctx context.Context, help bool) (context.Context, func(), error) {
	return h.host.Admit(ctx, help)
}
func (h memberReadHost) Messages(ctx context.Context, q platformtools.MessageReadRequest) (json.RawMessage, error) {
	return h.host.Messages(ctx, q)
}
func (memberReadHost) ActionHelp(string, string) string { return "" }
func (memberReadHost) Read(context.Context, platformtools.ReadRequest) (json.RawMessage, error) {
	return nil, ErrIdentity
}
func (memberReadHost) FetchDocument(context.Context, platformtools.DocumentRequest) (json.RawMessage, error) {
	return nil, ErrIdentity
}
func (memberReadHost) Resolve(context.Context, json.RawMessage) (json.RawMessage, error) {
	return nil, ErrIdentity
}
func (memberReadHost) Execute(context.Context, json.RawMessage) (json.RawMessage, error) {
	return nil, ErrIdentity
}

func (m *roomManager) prepareMemberRead(ctx context.Context, req toolsRequest) (platformtools.Prepared, error) {
	if req.memberRead == nil || len(req.Args) > 4096 {
		return platformtools.Prepared{}, ErrRequest
	}
	ctx, err := m.withToolEntry(ctx, req)
	if err != nil {
		return platformtools.Prepared{}, err
	}
	entry := ctx.Value(toolEntryContextKey{}).(toolEntryContext)
	bind := m.platformCatalog.MemberRead(entry.provider)
	if bind == nil {
		return platformtools.Prepared{}, ErrIdentity
	}
	host := memberReadHost{builtinToolHost{manager: m, request: req, toolName: entry.toolType}}
	return platformtools.Prepare(ctx, req.Tool, req.Args, bind, host)
}

func memberReadFailure(err error) string {
	var d *platformtools.Diagnostic
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return "Read interrupted. No result delivered."
	case errors.As(err, &d):
		return d.Error() + " " + d.Hint
	case errors.Is(err, ErrBusy), errors.Is(err, ErrCapacity):
		return "Read unavailable while busy. Try again later."
	default:
		return "Read denied or binding changed. Check tools_list for the exact authorized entry. Do not switch accounts."
	}
}

// Keep only the exact request identity and grant, never search arguments,
// credentials, an execution context or a prepared runtime in a replay check.
func (m *roomManager) readDelivery(req toolsRequest, help bool) *link.Delivery {
	req.Args = nil
	return &link.Delivery{Check: func(ctx context.Context) (context.Context, func(), error) {
		return (builtinToolHost{manager: m, request: req}).Admit(ctx, help)
	}}
}

func (m *roomManager) memberPlatformCall(ctx context.Context, req toolsRequest, name string, input []byte) link.Reply {
	bad := link.Reply{Failure: "Invalid read request. Use the exact entry from tools_list and the arguments from tools_skill."}
	if inputstream.ValidateRequest(input) != nil {
		return bad
	}
	switch name {
	case membertools.ToolsList:
		if inputstream.StrictDecode(input, &struct{}{}) != nil {
			return bad
		}
		m.mu.Lock()
		entries, revision, err := m.toolListLocked(ctx, req)
		m.mu.Unlock()
		if err != nil {
			return link.Reply{Failure: memberReadFailure(err)}
		}
		body, _ := json.Marshal(entries)
		digest := link.Digest(entries)
		return link.Reply{Output: string(body), Delivery: &link.Delivery{Check: func(ctx context.Context) (context.Context, func(), error) {
			m.mu.Lock()
			defer m.mu.Unlock()
			current, rev, err := m.toolListLocked(ctx, req)
			if err != nil || rev != revision || link.Digest(current) != digest {
				return nil, nil, ErrConflict
			}
			use, cancel := context.WithCancel(ctx)
			call := &platformCall{owner: req.RoomIdentity, agentID: req.Caller.ID, membershipID: req.Caller.MembershipID, tool: membertools.ToolsList}
			call.Call = m.platformCalls.Register(call, cancel)
			return use, func() { m.finishPlatformCall(call) }, nil
		}}}
	case membertools.ToolsSkill:
		var q struct {
			Entry string `json:"entry"`
			Topic string `json:"topic"`
		}
		if inputstream.StrictDecode(input, &q) != nil || q.Entry == "" {
			return bad
		}
		if q.Topic != "" {
			return link.Reply{Failure: "No separate topics are available. Omit topic."}
		}
		req.Tool, req.Args = q.Entry, []string{"--help"}
	case membertools.ToolsRun:
		var q struct {
			Entry string   `json:"entry"`
			Args  []string `json:"args"`
		}
		if inputstream.StrictDecode(input, &q) != nil || q.Entry == "" || q.Args == nil || len(q.Args) > 4096 {
			return bad
		}
		req.Tool, req.Args = q.Entry, q.Args
	default:
		return bad
	}
	p, err := m.prepareMemberRead(ctx, req)
	if err != nil {
		return link.Reply{Failure: memberReadFailure(err)}
	}
	delivery := m.readDelivery(req, p.Help)
	delivery.Finish = p.Close
	data, err := p.Run()
	if err == nil {
		err = p.Context.Err()
	}
	if err != nil {
		return link.Reply{Failure: memberReadFailure(err), Delivery: delivery}
	}
	if len(data) > 128<<10 || !utf8.Valid(data) {
		return link.Reply{Failure: "Result not delivered in full. Narrow the request or use a smaller page.", Delivery: delivery}
	}
	return link.Reply{Output: string(data), Delivery: delivery}
}
