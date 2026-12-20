package scion

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func issuerMessage(subject, principal string, scoped bool, expires int64) []byte {
	var b []byte
	str := func(field byte, v string) {
		b = append(b, field<<3|2)
		b = binary.AppendUvarint(b, uint64(len(v)))
		b = append(b, v...)
	}
	str(1, subject)
	b = append(b, 3<<3, 1)
	if expires != 0 {
		b = append(b, 4<<3)
		b = binary.AppendUvarint(b, uint64(expires))
	}
	if scoped {
		b = append(b, 5<<3, 1)
	}
	str(8, principal)
	str(10, "original-credential")
	return b
}
func issuerFrames(message []byte, status string) []byte {
	b := []byte{0}
	b = binary.BigEndian.AppendUint32(b, uint32(len(message)))
	b = append(b, message...)
	trailer := []byte("grpc-status: " + status + "\r\n")
	b = append(b, 128)
	b = binary.BigEndian.AppendUint32(b, uint32(len(trailer)))
	return append(b, trailer...)
}
func TestInspectTokenIssuerRequiresOriginalUnscopedHuman(t *testing.T) {
	origin := "https://scion.invalid"
	file := filepath.Join(t.TempDir(), "credentials.json")
	if err := os.WriteFile(file, []byte(`{"https://scion.invalid":"original-secret"}`), 0600); err != nil {
		t.Fatal(err)
	}
	valid := issuerFrames(issuerMessage("alice", "human", false, time.Now().Add(time.Hour).UnixMilli()), "0")
	for _, tc := range []struct {
		name string
		body []byte
		ok   bool
	}{
		{"original", valid, true},
		{"scoped", issuerFrames(issuerMessage("alice", "human", true, 0), "0"), false},
		{"agent", issuerFrames(issuerMessage("alice", "agent", false, 0), "0"), false},
		{"other-subject", issuerFrames(issuerMessage("bob", "human", false, 0), "0"), false},
		{"expired", issuerFrames(issuerMessage("alice", "human", false, time.Now().Add(-time.Second).UnixMilli()), "0"), false},
		{"permission", issuerFrames(issuerMessage("alice", "human", false, 0), "7"), false},
		{"truncated", valid[:len(valid)-1], false},
		{"no-trailer", valid[:5+int(binary.BigEndian.Uint32(valid[1:5]))], false},
		{"duplicate-message", append(append([]byte{}, valid...), valid...), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			transport := taskRoundTrip(func(r *http.Request) (*http.Response, error) {
				calls++
				body, _ := io.ReadAll(r.Body)
				if r.Method != "POST" || r.URL.String() != origin+"/scion.v1.AuthService/WhoAmI" || r.Header.Get("Authorization") != "Bearer original-secret" || !bytes.Equal(body, make([]byte, 5)) {
					t.Fatal("incorrect original credential/RPC")
				}
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/grpc-web+proto"}}, Body: io.NopCloser(bytes.NewReader(tc.body))}, nil
			})
			err := InspectTokenIssuer(t.Context(), origin, "alice", Values(origin, file), transport)
			if (err == nil) != tc.ok || calls != 1 {
				t.Fatalf("issuer accepted=%v, expected=%v calls=%d", err == nil, tc.ok, calls)
			}
		})
	}
}

func TestRestrictedReviewLandUsesOnlyExactScopedCredential(t *testing.T) {
	q := RestrictedReviewLand{Number: 2, RequestID: "merge-original", Head: "c1" + string(bytes.Repeat([]byte("a"), 64)), Revision: 3,
		Lease: TaskLease{Repo: "org/repo", Number: 4, RunID: "original-run", FencingToken: 7}}
	calls := 0
	transport := taskRoundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "POST" || r.URL.String() != "https://scion.invalid/api/v1/repos/org/repo/-/reviews/2/land" || r.Header.Get("Authorization") != "Bearer exact-target-secret" {
			t.Fatal("wrong target or credential")
		}
		var body struct {
			RequestID    string `json:"requestId"`
			Strategy     string
			DeleteBranch bool
			Guard        struct{ Number, Run, Fence string } `json:"issueGuard"`
		}
		data, _ := io.ReadAll(r.Body)
		if json.Unmarshal(data, &body) != nil || body.RequestID != q.RequestID || body.Strategy != "MERGE_STRATEGY_MERGE_COMMIT" || body.DeleteBranch || !bytes.Contains(data, []byte(`"runId":"original-run"`)) || !bytes.Contains(data, []byte(`"fencingToken":"7"`)) {
			t.Fatal("missing original fence or fixed merge strategy")
		}
		return &http.Response{StatusCode: 307, Header: http.Header{"Location": {"https://other.invalid/steal"}}, Body: io.NopCloser(bytes.NewReader(nil))}, nil
	})
	got, err := RestrictedReviewLandHTTP(t.Context(), "https://scion.invalid", "org/repo", "exact-target-secret", q, transport)
	if err != nil || got.Status != 307 || calls != 1 {
		t.Fatalf("redirect followed or request rejected: %v %d %d", err, got.Status, calls)
	}
	q.RequestID = "bad\nrequest"
	if _, err := RestrictedReviewLandHTTP(t.Context(), "https://scion.invalid", "org/repo", "exact-target-secret", q, transport); err == nil || calls != 1 {
		t.Fatal("invalid input crossed native boundary")
	}
}

func TestCodeAccessRequiresCredentialAndBranchActor(t *testing.T) {
	origin := "https://scion.invalid"
	file := filepath.Join(t.TempDir(), "credentials.json")
	if err := os.WriteFile(file, []byte(`{"https://scion.invalid":"original-secret"}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, deny := range []int{0, 1, 2} {
		calls := 0
		transport := taskRoundTrip(func(r *http.Request) (*http.Response, error) {
			calls++
			body, _ := io.ReadAll(r.Body)
			want := "CheckAccess"
			if calls == 2 {
				want = "CheckSubjectAccess"
			}
			if r.URL.Path != "/scion.v1.AuthService/"+want || !bytes.Contains(body, []byte("org/repo")) || !bytes.HasSuffix(body, []byte("epics/target")) || calls == 2 && !bytes.Contains(body, []byte("alice")) {
				t.Fatal("wrong branch access request")
			}
			grant := []byte{8, 1}
			if calls == deny {
				grant = nil
			}
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/grpc-web+proto"}}, Body: io.NopCloser(bytes.NewReader(issuerFrames(grant, "0")))}, nil
		})
		err := CheckCodeAccess(t.Context(), origin, "alice", "org/repo", "epics/target", Values(origin, file), transport)
		if (err == nil) != (deny == 0) || calls != 2 && !(deny == 1 && calls == 1) {
			t.Fatal(deny, calls, err)
		}
	}
}
