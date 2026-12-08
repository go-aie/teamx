package room

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestWorkContinuationCLIStopTargets(t *testing.T) {
	for _, target := range []string{"work", "execution", "ambiguous", "missing_revision"} {
		t.Run(target, func(t *testing.T) {
			var calls atomic.Int32
			var received apiRequest
			info := ServiceInfo{RoomIdentity: RoomIdentity{RoomID: "room", RoomInstance: "instance"}, ServiceEpoch: "epoch"}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				switch r.URL.Path {
				case "/v1/info":
					_ = json.NewEncoder(w).Encode(info)
				case "/v1/access/session":
					_ = json.NewEncoder(w).Encode(map[string]any{"operator": "operator", "login_enabled": false})
				case "/v1/member/list":
					_ = json.NewEncoder(w).Encode(serviceMembers{ServiceInfo: info, Members: []serviceMember{{MemberInfo: MemberInfo{MemberState: MemberState{AgentID: "A", MembershipID: "membership"}}}}})
				case "/v1/member/cancel":
					if err := json.NewDecoder(r.Body).Decode(&received); err != nil {
						t.Error(err)
					}
					_ = json.NewEncoder(w).Encode(MemberStatus{Paused: true})
				default:
					t.Error("unexpected route", r.URL.Path)
					w.WriteHeader(404)
				}
			}))
			defer server.Close()
			args := []string{"member", "cancel", "--agent", "A", "--endpoint", server.URL}
			switch target {
			case "work":
				args = append(args, "--work-id", "work", "--expected-revision", "7")
			case "execution":
				args = append(args, "--execution-id", "9")
			case "ambiguous":
				args = append(args, "--work-id", "work", "--expected-revision", "7", "--execution-id", "9")
			case "missing_revision":
				args = append(args, "--work-id", "work")
			}
			var output bytes.Buffer
			err := runCLIWithCatalog(t.Context(), args, nil, &output, io.Discard, func(string) string { return "" }, nil)
			if target == "ambiguous" || target == "missing_revision" {
				if err == nil || calls.Load() != 0 {
					t.Fatal("invalid target accessed service", err, calls.Load())
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if received.MembershipID != "membership" || received.Caller.Kind != "human" {
				t.Fatal(received)
			}
			if target == "work" && (received.WorkID != "work" || received.ExpectedRevision != 7 || received.ExecutionID != 0) {
				t.Fatal(received)
			}
			if target == "execution" && (received.ExecutionID != 9 || received.WorkID != "" || received.ExpectedRevision != 0) {
				t.Fatal(received)
			}
		})
	}
}
