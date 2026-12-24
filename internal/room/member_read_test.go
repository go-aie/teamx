package room

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/app/platformtools"
	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
	"github.com/go-aie/teamx/internal/platform/gmail"
)

// Use the same account and controlled responses for both application paths.
func TestGmailMemberRead(t *testing.T) {
	m, svc, q, _, _ := connectNative(t)
	file, err := m.platforms.Load()
	if err != nil {
		t.Fatal(err)
	}
	entry := file.Platforms[0].ToolEntryID
	var calls atomic.Int32
	m.platformHTTP = workspaceHTTPFunc(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer test-access" {
			t.Error("unexpected method or credential")
		}
		body := `{"emailAddress":"person@example.com"}`
		switch r.URL.Path {
		case "/gmail/v1/users/me/messages":
			body = `{"messages":[{"id":"ab","threadId":"cd"}],"nextPageToken":"more"}`
		case "/gmail/v1/users/me/messages/ab":
			body = `{"id":"ab","threadId":"cd","internalDate":"123","payload":{"mimeType":"text/plain","body":{"size":5,"data":"aGVsbG8"}}}`
		case "/gmail/v1/users/me/profile":
		default:
			t.Error("unexpected route")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
	})
	req := toolsRequest{ServiceInfo: q.ServiceInfo, Caller: q.Caller, memberRead: &memberReadGrant{}}
	list := func() []agentToolEntry {
		m.mu.Lock()
		defer m.mu.Unlock()
		entries, _, err := m.toolListLocked(t.Context(), req)
		if err != nil {
			t.Fatal(err)
		}
		return entries
	}
	if l := list(); len(l) != 1 || l[0].Name != entry || !strings.Contains(l[0].Skill, "tools_skill") {
		t.Fatal("missing exact read entry")
	}
	run := func(name string, args ...string) ([]byte, error) {
		r := req
		r.Tool, r.Args, r.memberRead = name, args, &memberReadGrant{}
		p, e := m.prepareMemberRead(t.Context(), r)
		if e != nil {
			return nil, e
		}
		defer p.Close()
		return p.Run()
	}
	data, err := run(entry, "--help")
	if err != nil || !strings.Contains(string(data), "tools_run") || strings.Contains(string(data), "teamx ") || strings.Contains(string(data), "actions resolve") {
		t.Fatal("incorrect dynamic help", err)
	}
	for _, name := range []string{"gmail", "workspace-git", "other-account"} {
		if _, err = run(name, "--help"); err == nil {
			t.Fatal("unbound entry allowed")
		}
	}
	for _, args := range [][]string{{"actions", "execute"}, {"actions", "resolve"}, {"inbox", "metadata"}, {"send"}, {"read", "--object", "ref"}, {"search", "--query", "x", "--endpoint", "evil"}} {
		if _, err = run(entry, args...); err == nil {
			t.Fatal("unexpected operation allowed")
		}
	}
	if calls.Load() != 0 {
		t.Fatal("help or rejected request reached network")
	}
	data, err = run(entry, "search", "--query", "in:inbox", "--limit", "1", "--json")
	var page gmail.SearchPage
	if err != nil || json.Unmarshal(data, &page) != nil || page.Count != 1 || page.Next == "" {
		t.Fatal("missing search page", err)
	}
	data, err = run(entry, "message", "read", "--id", "ab", "--json")
	var result gmail.MessagePage
	if err != nil || json.Unmarshal(data, &result) != nil || len(result.Messages) != 1 || result.Messages[0].Body != "hello" {
		t.Fatal("body missing", err)
	}
	// Compare the complete native result, including account, target and
	// completeness, with the existing DSH CLI on this same binding.
	client, endpoint := toolPipeServer(t, m)
	member := MemberState{AgentID: q.Caller.ID, MembershipID: q.Caller.MembershipID}
	var stdout bytes.Buffer
	if err := runToolsWithClient(t.Context(), []string{"run", entry, "message", "read", "--id", "ab", "--json"}, strings.NewReader(""), &stdout, io.Discard, cliToolEnv(endpoint, svc, member), client); err != nil || !bytes.Equal(data, stdout.Bytes()) {
		t.Fatal("CLI and dynamic read diverged", err)
	}
	// Replacing the selected reader cannot grant the other Host operations.
	d := m.platformCatalog.Definitions()[0]
	other := *d.Tool
	d.Tool = &other
	d.Tool.MemberRead = func(h platformtools.Host) platformtools.Runtime { return alternativeReader{h} }
	m.platformCatalog, err = platforms.NewCatalog(func() platforms.Definition { return d })
	if err != nil {
		t.Fatal(err)
	}
	before := calls.Load()
	if b, e := run(entry, "inspect"); e != nil || string(b) != "bounded" {
		t.Fatal("replacement runtime", e)
	}
	if calls.Load() != before || m.platformCalls.Len() != 0 {
		t.Fatal("call leak")
	}
	m.platformCatalog, err = platforms.NewCatalog()
	if err != nil || len(list()) != 0 {
		t.Fatal("empty selection retained reader", err)
	}
	if _, e := run(entry, "--help"); e == nil {
		t.Fatal("unselected platform available")
	}
}

type alternativeReader struct{ host platformtools.Host }

func (alternativeReader) Help([]string) bool { return false }
func (r alternativeReader) Run(ctx context.Context, entry string, args []string) ([]byte, error) {
	_, a := r.host.Execute(ctx, nil)
	_, b := r.host.Resolve(ctx, nil)
	_, c := r.host.FetchDocument(ctx, platformtools.DocumentRequest{})
	_, d := r.host.Read(ctx, platformtools.ReadRequest{})
	for _, e := range []error{a, b, c, d} {
		if !errors.Is(e, ErrIdentity) {
			return nil, errors.New("host accepted unsupported call")
		}
	}
	return []byte("bounded"), nil
}

// A canceled network operation and its output are separate settlement
// obligations. The Room must join both even if the provider returns late.
func TestGmailMemberReadCancellation(t *testing.T) {
	m, _, q, _, _ := connectNative(t)
	file, err := m.platforms.Load()
	if err != nil {
		t.Fatal(err)
	}
	entered := make(chan struct{})
	canceled := make(chan struct{})
	m.platformHTTP = workspaceHTTPFunc(func(r *http.Request) (*http.Response, error) {
		close(entered)
		<-r.Context().Done()
		close(canceled)
		return nil, r.Context().Err()
	})
	req := toolsRequest{ServiceInfo: q.ServiceInfo, Caller: q.Caller, memberRead: &memberReadGrant{}}
	body, _ := json.Marshal(map[string]any{"entry": file.Platforms[0].ToolEntryID, "args": []string{"search", "--query", "subject:sample"}})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	result := make(chan link.Reply, 1)
	go func() { result <- m.memberPlatformCall(ctx, req, "tools_run", body) }()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("missing read")
	}
	done := make(chan error, 1)
	go func() { done <- m.waitPlatformCalls(ctx, &q.RoomIdentity) }()
	select {
	case <-canceled:
	case <-ctx.Done():
		t.Fatal("failed to cancel platform read")
	}
	var reply link.Reply
	select {
	case reply = <-result:
	case <-ctx.Done():
		t.Fatal("failed to join platform read")
	}
	if reply.Output != "" || reply.Failure == "" || reply.Delivery == nil || m.platformCalls.Len() != 1 {
		t.Fatal("call not retained through output")
	}
	select {
	case <-done:
		t.Fatal("returned before output finished")
	default:
	}
	reply.Delivery.Finish()
	if err := <-done; err != nil || m.platformCalls.Len() != 0 {
		t.Fatal("call not settled", err)
	}
}
