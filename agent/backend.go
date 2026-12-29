// Package agent defines the operations used by the selected member backend.
// Factories acquire session resources only in Open.
package agent

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"

	"github.com/go-aie/teamx/internal/identity"
)

type RoomIdentity = identity.RoomIdentity
type MemberIdentity = identity.MemberIdentity

// Input is a wake snapshot, never a message body or a consumption receipt.
type Input struct {
	MemberIdentity
	Inbox           *InboxInput `json:"inbox,omitempty"`
	Revision        uint64      `json:"revision"`
	LatestSeq       uint64      `json:"latest_seq"`
	NewestUnreadSeq uint64      `json:"newest_unread_seq"`
	UnreadCount     int         `json:"unread_count"`
}

type InboxInput struct {
	Recovery    bool   `json:"recovery,omitempty"`
	Through     uint64 `json:"through"`
	SnapshotSeq uint64 `json:"snapshot_seq"`
}

// Launch contains only the effective, per-session execution binding. It is
// ephemeral: credentials, tokens and MCP headers must never be persisted.
type Launch struct {
	Execution                                     ExecutionFactory `json:"-"`
	ExecutionBinding                              ExecutionBinding `json:"-"`
	BinaryPath, Workspace, StateDir, Instructions string
	BinaryArgs                                    []string
	Artifact                                      Artifact
	Model                                         ModelConfig
	Credential                                    *Credential `json:"-"`
	Environment                                   []string    `json:"-"` // immutable process environment; nil inherits the host
	ToolEnv                                       map[string]string
	ExecutionToken                                string          `json:"-"`
	MCPServers                                    []MCPHTTPServer `json:"-"`
	CapabilityDigest                              string
	DisableSubagents                              bool
	InputBridge                                   bool
	// ResumeFrozenInstructions selects the saved generation's Instructions only
	// for original-session recovery; all other compatibility checks still apply.
	ResumeFrozenInstructions bool
	ObserveActivity          func() `json:"-"`
	TurnTimeout              time.Duration
	TextBytes                int
}

type Credential struct {
	Ref   string `json:"-"`
	Value string `json:"-"`
}
type MCPHTTPServer struct {
	Type    string      `json:"type"`
	Name    string      `json:"name"`
	URL     string      `json:"url"`
	Headers []MCPHeader `json:"headers"`
}
type MCPHeader struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type RuntimeIdentity struct {
	Execution    *ExecutionIdentity `json:"execution,omitempty"`
	BinaryPath   string             `json:"binary_path"`
	BinarySHA256 string             `json:"binary_sha256"`
	BinaryArgs   []string           `json:"binary_args,omitempty"`
	ScriptSHA256 []string           `json:"script_sha256,omitempty"`
	Version      string             `json:"version"`
	Agent        Artifact           `json:"agent,omitzero"`
}

// ActivityReader provides an immutable snapshot during an active turn.
type ActivityReader interface {
	Activity() (TurnResult, bool)
}

// ErrExitPending means the original execution may still own resources.
// If Close reports it, retry Close on that component. A resume check may return
// this error alone when only the original exit receipt is outstanding.
var ErrExitPending = errors.New("exit unconfirmed")

type Component interface {
	RunPrompt(context.Context, []ContentBlock) (TurnResult, error)
	SupportsImages() bool
	Close(context.Context) error
}

type Reference struct {
	Version int `json:"version"`
	MemberIdentity
	Directory    string `json:"directory"`
	Pending      bool   `json:"pending,omitempty"`
	ManagedModel bool   `json:"managed_model,omitempty"`
}

// Checkpoints stays with the directory/Store owner. Implementations validate
// the caller identity and retain the original lock and snapshot writer.
type Checkpoints interface {
	LoadReference() (Reference, error)
	StateExists(directory string) (bool, error)
}

// Factory opens native components and checks saved sessions and runtimes.
// Hosts use [SessionReference] and [OpenSession] for the shared lifecycle.
// Check operations must not launch execution or change data.
type Factory interface {
	Open(context.Context, Launch, bool) (Component, error)
	CheckResume(string) error
	CheckReset(string) error
	CheckResumeConfig(Launch) error
	InspectRuntime(context.Context, Launch) (RuntimeIdentity, error)
}

// Host supplies one complete session's application operations. Input and
// material preparation, proof confirmation and revocation retain their owners.
// No service, Store, actor address or general resource lookup crosses this API.
type Host interface {
	PrepareOpen(context.Context) (Launch, error)
	Opened(*Artifact) error
	PrepareTurn(context.Context, Input, TurnCapabilities) (*PreparedTurn, error)
	Release()
}

// CredentialProvider exposes only backend-approved references. An empty
// value checks availability. A nonempty value may fill an unconfigured ref.
// Implementations must never return a credential in a result or error.
type CredentialProvider interface {
	Credential(context.Context, string, string) (CredentialInfo, error)
}

type CredentialInfo struct {
	Label      string
	Purpose    string
	Configured bool
}

// TurnCapabilities supplies only the features needed for input preparation.
type TurnCapabilities struct {
	Credentials        CredentialProvider
	Images             bool
	AddRedactionSecret func(string)
}

// PreparedTurn retains its material/input leases until Finish has recorded the
// actual prompt outcome and Close has joined any revocation work.
type PreparedTurn struct {
	RoomPage *RoomPage
	Prompt   []ContentBlock
	Finish   func(TurnResult, error) error
	Close    func()
}

// ClosedPage identifies the last confirmed page of a previous work item.
// Its receipt allows a new page after cancellation before native work began.
// It never authorizes running the previous work.
type ClosedPage struct {
	Call, BodySHA256 string
}

// RoomUpdate offers a restricted receive at a work step boundary.
// It carries no input body or permission to continue working.
type RoomUpdate struct {
	Page    *RoomPage
	Stream  string
	Through uint64
}

type CheckRoomUpdate func(context.Context) (*RoomUpdate, error)

// RoomPage binds a single receipt. For direct delivery, call Read once just
// before handing the body to the native session. Active delivery binds the
// body through Inbox.Call instead. Both require independent native evidence
// before Confirm. An unconfirmed page never authorizes work.
type RoomPage struct {
	// Authorize rechecks a live grant after receipt, immediately before work.
	Authorize func(context.Context) error
	// The host can offer another restricted receive after Confirm. More
	// describes only the current stream and cannot end selection.
	Next     *RoomPage
	Inbox    *RoomInbox
	Previous *ClosedPage
	Call     string
	Read     func(context.Context) (PageContent, error)
	Confirm  func(context.Context, string, string) error
}

// RoomInbox offers restricted input access during receipt only. The host
// chooses the delivery method before handoff and owns the visible directory.
type RoomInbox struct {
	// Advance uses the ordinary native page receipt before active selection.
	Advance bool
	// End is available only when the member may finish without another read.
	End       func(context.Context) error
	Directory string
	Call      func(ctx context.Context, name, arguments string) (PageContent, error)
}

type PageContent struct {
	Body string
	More bool
	// PNG is the base64 content of the single image on an authorized Room page.
	PNG string `json:",omitempty"`
}

// ReceiptBody binds the native text and image without returning image bytes
// over the proof channel. A JSON page cannot contain a literal NUL.
func (p PageContent) ReceiptBody() string {
	if p.PNG == "" {
		return p.Body
	}
	return fmt.Sprintf("%s\x00png:%x", p.Body, sha256.Sum256([]byte(p.PNG)))
}

type PageComponent interface {
	Component
	RunPage(context.Context, []ContentBlock, *RoomPage) (TurnResult, error)
}

type Session struct {
	component Component
	host      Host
}

// OpenSession preserves ownership of a partially opened component on failure.
// The caller must close a non-nil Session even when err is non-nil.
func OpenSession(ctx context.Context, factory Factory, host Host, resume bool) (*Session, error) {
	launch, err := host.PrepareOpen(ctx)
	if err != nil {
		host.Release()
		return nil, err
	}
	component, err := factory.Open(ctx, launch, resume)
	if component == nil {
		host.Release()
		if err == nil {
			err = errors.New("agent factory returned no session")
		}
		return nil, err
	}
	if err == nil {
		var artifact *Artifact
		if runtime, ok := component.(interface{ RuntimeAgent() Artifact }); ok {
			value := runtime.RuntimeAgent()
			artifact = &value
		}
		err = host.Opened(artifact)
	}
	return &Session{component: component, host: host}, err
}

func (s *Session) Run(ctx context.Context, input Input) error {
	turn, err := s.host.PrepareTurn(ctx, input, capabilities(s.component))
	if err != nil {
		return err
	}
	if turn.Close != nil {
		defer turn.Close()
	}
	var result TurnResult
	if turn.RoomPage != nil {
		if c, ok := s.component.(PageComponent); ok {
			result, err = c.RunPage(ctx, turn.Prompt, turn.RoomPage)
		} else {
			err = errors.New("backend cannot confirm formal input")
		}
	} else {
		result, err = s.component.RunPrompt(ctx, turn.Prompt)
	}
	return turn.Finish(result, err)
}

func (s *Session) Close(ctx context.Context) error {
	s.host.Release()
	return s.component.Close(ctx)
}

func (s *Session) Activity() (TurnResult, bool) {
	if reader, ok := s.component.(ActivityReader); ok {
		return reader.Activity()
	}
	return TurnResult{}, false
}

func capabilities(component Component) TurnCapabilities {
	result := TurnCapabilities{Images: component.SupportsImages()}
	result.Credentials, _ = component.(CredentialProvider)
	if private, ok := component.(interface{ AddRedactionSecret(string) }); ok {
		result.AddRedactionSecret = private.AddRedactionSecret
	}
	return result
}
