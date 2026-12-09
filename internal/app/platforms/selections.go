package platforms

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/registry"
)

const MaxSelectionContextBytes = 8 << 10
const MaxSelectionNativeBytes = 16 << 10

type SelectionResultReference struct {
	OperationID   string `json:"operation_id"`
	ResultVersion uint64 `json:"result_version"`
}

type SelectionInput struct {
	Context         *json.RawMessage `json:"context,omitempty"`
	Kind            string           `json:"kind"`
	Provider        string           `json:"provider,omitempty"`
	Origin          string           `json:"origin,omitempty"`
	PlatformID      string           `json:"platform_id,omitempty"`
	PlatformVersion uint64           `json:"platform_version,omitempty"`
	Query           string           `json:"query,omitempty"`
}

// These are the existing wire fields, not common native object models. Native
// values MUST be decoded strictly by the selected codec before use or storage.
// Keeping their JSON representation avoids a storage migration or dual format.
type SelectionDraft struct {
	Native           *json.RawMessage          `json:"native,omitempty"`
	Workspace        *SelectionWorkspaceChoice `json:"workspace,omitempty"`
	Repository       *json.RawMessage          `json:"repository,omitempty"`
	PlatformID       string                    `json:"platform_id,omitempty"`
	PlatformVersion  uint64                    `json:"platform_version,omitempty"`
	Name             string                    `json:"name,omitempty"`
	ChatIDs          []string                  `json:"chat_ids,omitempty"`
	GroupMessageMode string                    `json:"group_message_mode,omitempty"`
	ProjectID        int64                     `json:"project_id,omitempty"`
	ProjectPath      string                    `json:"project_path,omitempty"`
	EventsFilter     *json.RawMessage          `json:"events_filter,omitempty"`
}

type SelectionWorkspaceChoice struct {
	Enabled bool   `json:"enabled"`
	Version uint64 `json:"workspace_version"`
}

type SelectionEvidence struct {
	Input   SelectionInput
	Draft   SelectionDraft
	Status  string
	Account platform.AccountIdentity
	Project *json.RawMessage
	Chats   []json.RawMessage
}

// Selection declares pure validation and a query bound to the same selected
// account runtime. The host retains admission, Calls, leases and final commit.
type Selection struct {
	// ResultOperation names an existing receipt family; it never applies a result.
	ResultOperation       string
	LegacyDefault         bool
	ConfigureDraftFlags   func(*flag.FlagSet) func() *json.RawMessage
	ValidInput            func(SelectionInput) bool
	ValidDraft            func(SelectionInput, SelectionDraft) bool
	ValidResult           func(SelectionEvidence) bool
	Summary               func(SelectionEvidence) string
	Bind                  func(ConnectionRuntime) SelectionQueryFunc
	Timeout               time.Duration
	MemberContext, Target bool
}

type SelectionHTTPResponse struct {
	Data   []byte
	Header http.Header
	Status int
	Bytes  int64
}

// Access functions are scoped to one admitted immutable account. They cannot
// select another account, mutate a draft or commit a result.
type SelectionAccess struct {
	Owner   platform.RoomIdentity
	Target  notification.Target
	Account registry.Account
	Read    func(context.Context, string, url.Values, http.Header, int64) (SelectionHTTPResponse, error)
	Execute func(context.Context, ...string) ([]byte, error)
	// WithPrepared keeps a provider's supplementary native API request inside
	// the admitted Call and the same verified private account preparation.
	// The callback must finish all I/O before returning; values cannot escape.
	WithPrepared func(context.Context, func(context.Context, PreparedAccount) error) error
}

type PreparedAccount struct {
	Values    map[string]string
	Transport http.RoundTripper
}
type SelectionQuery struct {
	Input            SelectionInput
	Draft            SelectionDraft
	Query, PageToken string
	Submit           bool
}
type SelectionQueryResult struct {
	Candidates any
	Project    *json.RawMessage
	Chats      []json.RawMessage
}
type SelectionQueryFunc func(context.Context, SelectionAccess, SelectionQuery) (SelectionQueryResult, error)

// BindSelectionQuery reuses the native object already selected for this Space.
// A missing native implementation is an unavailable capability, never fallback.
func BindSelectionQuery(runtime ConnectionRuntime) SelectionQueryFunc {
	native, ok := runtime.Native.(interface {
		SelectionQuery(context.Context, SelectionAccess, SelectionQuery) (SelectionQueryResult, error)
	})
	if !ok || missingImplementation(native) {
		return nil
	}
	return native.SelectionQuery
}

func DecodeSelectionValue(data json.RawMessage, value any) bool {
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	return d.Decode(value) == nil && d.Decode(new(any)) == io.EOF
}

// SelectionValue is used only for locally typed values, never untrusted bytes.
func SelectionValue(value any) *json.RawMessage {
	b, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	v := json.RawMessage(b)
	return &v
}

func SelectionOutcome(s SelectionEvidence, label, object string) string {
	if s.Status == "completed" {
		return "已选择 " + label + object
	}
	result := map[string]string{"cancelled": "已取消", "expired": "已过期"}[s.Status]
	if result == "" {
		result = "结果待确认"
	}
	return label + object + "选择" + result
}

func (c *Catalog) Selection(provider string) (Selection, bool) {
	if c != nil {
		for _, d := range c.definitions {
			if d.Type.Provider == provider && d.Selection != nil {
				return *d.Selection, true
			}
		}
	}
	return Selection{}, false
}

func (c *Catalog) SelectionProvider(in SelectionInput) string {
	if in.Provider != "" {
		return in.Provider
	}
	if c != nil {
		for _, d := range c.definitions {
			if d.Selection != nil && d.Selection.LegacyDefault {
				return d.Type.Provider
			}
		}
	}
	return ""
}
