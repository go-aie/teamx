package room

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/platform/registry"
)

func TestCodeExecutionHostUsesFreshOriginalCalls(t *testing.T) {
	m, room, req, dir := collaborationExecutionFixture(t, nil, nil)
	entry, err := m.workspaceRoom(room.RoomIdentity)
	if err != nil {
		t.Fatal(err)
	}
	c, err := m.readWorkspaceRoomConfig(entry)
	if err != nil {
		t.Fatal(err)
	}
	journal, err := m.loadCollaborationJournal(room.RoomIdentity)
	if err != nil || len(journal.Assignments) != 1 {
		t.Fatal(err)
	}
	selected := journal.Assignments[0]
	d := c.Collaboration.Definition
	m.mu.Lock()
	account, _, err := m.resolvePlatformAccountLocked(room.RoomIdentity, d.PlatformID, d.Root.Provider)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	r := codeapi.RepositoryRef{Provider: "scion", Instance: d.Root.Instance, RepositoryID: d.Root.Scope}
	a := codeapi.AccessRef{SpaceID: m.config.access.space.SpaceID, PlatformID: account.PlatformID, PlatformVersion: account.PlatformVersion}
	d.CodePolicy = &collaboration.CodePolicy{Bindings: codeapi.Bindings{Task: codeapi.TaskBinding{Provider: r.Provider, Instance: r.Instance, Scope: r.RepositoryID, Access: a}, Repository: codeapi.RepositoryBinding{Repository: r, Kind: "scion", Access: a}, Review: codeapi.ReviewBinding{Provider: r.Provider, Instance: r.Instance, Scope: r.RepositoryID, Repository: r, Access: a}}}
	c.Collaboration.Definition = d
	source, _ := m.platformCatalog.TaskSource(d.Root.Provider)
	tasks := &collaborationTaskBinding{m: m, definition: d, account: account, private: collaborationPrivateClaims{m, room.RoomIdentity, req.AssignmentID}, source: source}
	previous := m.platformHTTP
	m.platformHTTP = workspaceHTTPFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/scion.v1.AuthService/WhoAmI" {
			return previous.RoundTrip(r)
		}
		// Official wire shape; account preparation/credential pinning still runs.
		var message []byte
		field := func(n byte, v string) {
			message = append(message, n<<3|2)
			message = binary.AppendUvarint(message, uint64(len(v)))
			message = append(message, v...)
		}
		field(1, account.Identity.ID.Value)
		message = append(message, 3<<3, 1)
		field(8, "human")
		field(10, "fixture-original-token")
		body := []byte{0}
		body = binary.BigEndian.AppendUint32(body, uint32(len(message)))
		body = append(body, message...)
		trailer := []byte("grpc-status: 0\r\n")
		body = append(body, 128)
		body = binary.BigEndian.AppendUint32(body, uint32(len(trailer)))
		body = append(body, trailer...)
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/grpc-web+proto"}}, Body: io.NopCloser(bytes.NewReader(body))}, nil
	})
	services, err := m.assembleCollaborationCode(t.Context(), c, selected, collaboration.Execution{}, tasks)
	if err != nil {
		t.Fatal(err)
	}
	if services.Merges != &m.codeMerges || !services.Capabilities().ManagedWrites || !services.Closure.TargetProtection || !services.Closure.SafeTaskCompletion || services.BindingID == "" || !filepath.IsAbs(services.Directory) {
		t.Fatal("incomplete original host assembly")
	}
	// Pin the original on-disk fingerprint independently of new protocols.
	original, _ := json.Marshal(struct {
		Bindings                 codeapi.Bindings
		Task, Repository, Review registry.Account
	}{d.CodePolicy.Bindings, account, account, account})
	want := fmt.Sprintf("%x", sha256.Sum256(original))
	if services.BindingID != want {
		t.Fatal("legacy fingerprint changed")
	}
	saved := collaboration.Execution{CodePreparation: &collaboration.CodePreparation{Bindings: d.CodePolicy.Bindings, BindingID: want}}
	if _, err = m.assembleCollaborationCode(t.Context(), c, selected, saved, tasks); err != nil {
		t.Fatal("legacy recovery", err)
	}
	grant, err := services.Authority.Acquire(t.Context(), taskapi.AcquireRequest{Task: selected.Task, RequestID: "code-original", AgentLabel: "worker"})
	if err != nil || !grant.Allows(taskapi.EditCode, time.Now()) {
		t.Fatal("original acquisition", err)
	}
	// Both calls happen after the acquisition's Call has settled. Retaining its
	// cancelled SelectionAccess would fail instead of renewing the same owner.
	if _, err := services.Authority.Observe(t.Context(), taskapi.InspectRequest{Task: selected.Task, ClaimRef: grant.ClaimRef}); err != nil {
		t.Fatal(err)
	}
	if _, err := services.Authority.Maintain(t.Context(), taskapi.RenewRequest{Task: selected.Task, ClaimRef: grant.ClaimRef}); err != nil {
		t.Fatal(err)
	}
	branch, err := services.Repository.ReadBranch(t.Context(), codeapi.BranchRef{Repository: r, Name: "main"})
	if err != nil || branch.Head.Version.ID != "c1"+strings.Repeat("a", 64) {
		t.Fatal("original Workspace bridge", err)
	}
	// A different frozen account generation is refused before native I/O.
	wrong := *tasks
	wrong.account.PlatformVersion++
	if _, err := (&collaborationCodeAuthority{&wrong}).Observe(t.Context(), taskapi.InspectRequest{Task: selected.Task, ClaimRef: grant.ClaimRef}); err == nil {
		t.Fatal("changed account binding accepted")
	}
	ended, err := services.Authority.Transition(t.Context(), taskapi.AuthorityTransition{Task: selected.Task, ClaimRef: grant.ClaimRef, RequestID: "release-code-original", Action: taskapi.ReleaseResponsibility})
	if err != nil || ended.Responsibility != taskapi.ResponsibilityEnded {
		t.Fatal("original release", err)
	}
	calls, _ := os.ReadFile(filepath.Join(dir, "task-calls"))
	for _, forbidden := range []string{`"submit"`, `"resume"`, `"land"`} {
		if strings.Contains(string(calls), forbidden) {
			t.Fatal("host bypassed retained claim protocol", string(calls))
		}
	}
}
