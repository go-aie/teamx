package room

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/app/collaboration"
)

func TestCollaborationScopeCapacityRejectsWithoutPartialCreation(t *testing.T) {
	for _, size := range []int{256, 257} {
		t.Run(strconv.Itoa(size), func(t *testing.T) {
			m, req, dir := collaborationMembersFixture(t)
			var page struct {
				Issues []map[string]any `json:"issues"`
				Total  string           `json:"totalCount"`
			}
			b, err := os.ReadFile(filepath.Join(dir, "ls.json"))
			if err != nil || json.Unmarshal(b, &page) != nil {
				t.Fatal(err)
			}
			original := page.Issues[0]
			page.Issues = nil
			for i := 2; i <= size; i++ {
				item := map[string]any{}
				for k, v := range original {
					item[k] = v
				}
				item["number"] = strconv.Itoa(i)
				item["relations"] = []any{}
				page.Issues = append(page.Issues, item)
			}
			page.Total = strconv.Itoa(len(page.Issues))
			b, _ = json.Marshal(page)
			if err = os.WriteFile(filepath.Join(dir, "ls.json"), b, 0600); err != nil {
				t.Fatal(err)
			}
			originalHTTP := m.platformHTTP
			m.platformHTTP = workspaceHTTPFunc(func(req *http.Request) (*http.Response, error) {
				if !strings.HasSuffix(req.URL.Path, "/issues") {
					return originalHTTP.RoundTrip(req)
				}
				start, _ := strconv.Atoi(req.URL.Query().Get("pageToken"))
				limit, _ := strconv.Atoi(req.URL.Query().Get("pageSize"))
				if limit < 1 {
					limit = 100
				}
				end := min(start+limit, len(page.Issues))
				out := map[string]any{"issues": page.Issues[start:end], "totalCount": page.Total}
				if end < len(page.Issues) {
					out["nextPageToken"] = strconv.Itoa(end)
				}
				data, _ := json.Marshal(out)
				return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(data))}, nil
			})
			before := len(m.index.Rooms)
			first := managerHTTP(m, "/v1/collaboration/create", req)
			if size == 256 {
				if first.Code != 200 || len(m.index.Rooms) != before+1 {
					t.Fatal(first.Code, first.Body.String())
				}
				var r roomSummary
				_ = json.Unmarshal(first.Body.Bytes(), &r)
				c, _ := readManagedRoom(t, m, r)
				if len(c.Collaboration.Definition.Tasks) != 256 {
					t.Fatal("boundary scope lost tasks")
				}
				again := managerHTTP(m, "/v1/collaboration/create", req)
				if again.Code != 200 || !bytes.Equal(first.Body.Bytes(), again.Body.Bytes()) || len(m.index.Rooms) != before+1 {
					t.Fatal("boundary creation replay changed")
				}
			} else if first.Code != 409 || len(m.index.Rooms) != before {
				t.Fatal("oversized scope partially created", first.Code, first.Body.String())
			}
		})
	}
}

func TestCollaborationHistoryCapacityRetainsArchiveAndRetry(t *testing.T) {
	m, create, _ := collaborationMembersFixture(t)
	r := createCollaborationRoom(t, m, create)
	c, _ := readManagedRoom(t, m, r)
	m.mu.Lock()
	j, err := m.loadCollaborationJournal(r.RoomIdentity)
	if err == nil {
		// Seed only validated archived metadata; exercise the final real member
		// transaction and overflow through HTTP without 255 native clones.
		for i := 0; i < 255; i++ {
			member := c.Collaboration.WorkerPresets[0]
			member.AgentID = fmt.Sprintf("history-agent-%03d", i)
			member.MembershipID = fmt.Sprintf("history-member-%03d", i)
			member.Runner = managedRunner(c, member.AgentID)
			member.Workspace = workspaceMemberPath(*c.Workspace, member.MembershipID)
			id := MemberIdentity{RoomIdentity: r.RoomIdentity, AgentID: member.AgentID, MembershipID: member.MembershipID}
			retired := MemberState{AgentID: id.AgentID, MembershipID: id.MembershipID, Participation: ParticipationWorker, Runner: member.Runner}
			j.Assignments = append(j.Assignments, collaborationMemberRecord{Assignment: collaboration.Assignment{ID: fmt.Sprintf("history-%03d", i), Task: create.Integration, Worker: id, Preset: "developer", PrepareID: fmt.Sprintf("prepare-%03d", i), RetireID: fmt.Sprintf("retire-%03d", i), Phase: "archived"}, Member: member, RetiredMember: &retired})
		}
		err = m.saveCollaborationJournal(j)
	}
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	p := collaborationMemberTestRequest(m, r, "last-available-member")
	p.ExpectedRevision = j.Revision
	p.Task = create.Integration
	p.Preset = "developer"
	last := collaborationMemberOperation(t, m, "prepare", p)
	if len(last.Assignments) != 256 {
		t.Fatal("final available slot rejected")
	}
	retire := collaborationMemberTestRequest(m, r, "retire-last-available")
	retire.ExpectedRevision = last.Revision
	retire.AssignmentID = last.Assignments[255].ID
	archived := collaborationMemberOperation(t, m, "retire", retire)
	root, catalog := m.store.dir, m.platformCatalog
	if err = m.close(); err != nil {
		t.Fatal(err)
	}
	m = testManagerWithCatalog(t, root, managerTestProfiles(t), catalog)
	p.ServiceEpoch = m.epoch
	replay := collaborationMemberOperation(t, m, "prepare", p)
	if !reflect.DeepEqual(replay.Assignments, archived.Assignments) {
		t.Fatal("restart lost historical prepare identity")
	}
	before, _ := os.ReadFile(m.collaborationJournalPath(r.RoomIdentity))
	configBefore, stateBefore := readManagedRoom(t, m, r)
	p.OperationID = "over-history-limit"
	p.ExpectedRevision = replay.Revision
	for range 2 {
		if w := managerHTTP(m, "/v1/collaboration/prepare", p); w.Code != 409 {
			t.Fatal("history limit admitted", w.Code, w.Body.String())
		}
	}
	after, _ := os.ReadFile(m.collaborationJournalPath(r.RoomIdentity))
	configAfter, stateAfter := readManagedRoom(t, m, r)
	if !bytes.Equal(before, after) || !reflect.DeepEqual(configBefore, configAfter) || !reflect.DeepEqual(stateBefore, stateAfter) {
		t.Fatal("capacity rejection changed history, roster or pending intent")
	}
}
