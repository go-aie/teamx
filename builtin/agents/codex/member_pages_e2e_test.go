//go:build e2e && (darwin || linux)

package codex

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/membertools"
	"github.com/go-aie/teamx/internal/testutil"
	"github.com/klauspost/compress/zstd"
)

func TestCodexMemberPages(t *testing.T) {
	binary, id := inboxProbeBinary(t)
	// The native account reader requires both claims and a workspace
	// directory. Only the synthetic account and loopback endpoints are used.
	auth := filepath.Join(t.TempDir(), "auth.json")
	claims := base64.RawURLEncoding.EncodeToString([]byte(`{"email":"fixture@example.invalid","https://api.openai.com/auth":{"chatgpt_account_id":"fixture","chatgpt_plan_type":"pro"}}`))
	login := fmt.Sprintf(`{"auth_mode":"chatgpt","last_refresh":%q,"tokens":{"account_id":"fixture","access_token":"fixture","id_token":"e30.%s.fixture"}}`, time.Now().UTC().Format(time.RFC3339), claims)
	if err := os.WriteFile(auth, []byte(login), 0600); err != nil {
		t.Fatal(err)
	}
	runtime := CheckedRuntime{binary: binary, auth: auth, id: id}
	testutil.MemberPageSamples(t, func(t *testing.T, s testutil.MemberPageSample) {
		calls := make([]string, len(s.Bodies))
		for i := range calls {
			calls[i] = "call_" + rand.Text()
		}
		var mu sync.Mutex
		var requests [][]string
		api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/codex/accounts/check" {
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprint(w, `{"account_ordering":["fixture"],"accounts":{"fixture":{"account":{"account_id":"fixture","plan_type":"pro","account_routing_override":"NO_CONSTRAINT","workspace_backend_origin":"https://chatgpt.com"}}}}`)
				return
			}
			if r.Method != "POST" || r.URL.Path != "/v1/responses" {
				w.WriteHeader(http.StatusUpgradeRequired)
				return
			}
			var req inboxProbeRequest
			if r.Header.Get("Content-Encoding") == "zstd" {
				d, err := zstd.NewReader(r.Body)
				if err != nil {
					t.Error(err)
					w.WriteHeader(400)
					return
				}
				defer d.Close()
				r.Body = d.IOReadCloser()
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Model != Model {
				t.Error("model request", req.Model, err)
				w.WriteHeader(400)
				return
			}
			actual := make([]string, len(calls))
			for i, call := range calls {
				actual[i] = req.page(call, !s.Active, false)
			}
			mu.Lock()
			defer mu.Unlock()
			n := len(requests)
			requests = append(requests, actual)
			if s.Update() {
				if n == 0 {
					respondProbeItem(w, Model, object{"type": "custom_tool_call", "name": "exec", "id": "ctc_" + rand.Text(), "call_id": "call_" + rand.Text(), "status": "completed", "input": `text(await tools.history_list({}));`})
					return
				}
				n -= 2
			}
			if s.Active && n >= 0 && n%2 == 0 && n/2 < len(calls) {
				call := calls[n/2]
				respondProbeItem(w, Model, object{"type": "function_call", "namespace": inboxNamespace, "name": "inbox_read", "id": "fc_" + rand.Text(), "call_id": call, "status": "completed", "arguments": fmt.Sprintf(`{"stream_ref":%q}`, s.Stream)})
				return
			}
			respondInboxProbe(w, Model, "", false, false)
		}))
		defer api.Close()
		// Keep the pinned member configuration and output budget. Use only the
		// isolated Responses server, including when opening the second process.
		old := config
		defer func() { config = old }()
		for _, key := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "http_proxy", "https_proxy", "all_proxy"} {
			t.Setenv(key, "http://127.0.0.1:1")
		}
		t.Setenv("NO_PROXY", "127.0.0.1")
		t.Setenv("no_proxy", "127.0.0.1")
		config = fmt.Sprintf("openai_base_url=%q\nchatgpt_base_url=%q\n", api.URL+"/v1", api.URL) + old
		s.Replay(t, func(check agent.CheckRoomUpdate) testutil.MemberOpener {
			return runtime.RoomMemberFactory(hashText(rand.Text()), membertools.RoomTextV1(), func(_ context.Context, id, name, args string) (string, error) {
				if !s.Update() || name != "history_list" {
					t.Error("unexpected work tool", name)
					return "", errProof
				}
				return "[]", nil
			}, check)
		}, nil)
		mu.Lock()
		defer mu.Unlock()
		want := 2
		if s.Active {
			want += 2 * len(calls)
		}
		if s.Update() {
			want += 2
		}
		if len(requests) != want {
			t.Fatal("unexpected request count", len(requests), want)
		}
		for index, body := range s.Bodies {
			start := want - 2
			if s.Active {
				start -= 2*(len(calls)-index) - 1
			}
			for n := start; n < want; n++ {
				actual := requests[n][index]
				t.Logf("page=%d request=%d native_bytes=%d request_bytes=%d exact=%t withdrawal=%t", index+1, n+1, len(body), len(actual), actual == body, strings.Contains(actual, testutil.Withdrawal))
				if s.ExpectLoss {
					checkMiddleOmission(t, actual, body, testutil.Withdrawal, 24000)
				} else if actual != body {
					t.Fatal("unexpected projection", n, index)
				}
			}
		}
	})
}
