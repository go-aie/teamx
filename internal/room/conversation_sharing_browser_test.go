//go:build e2e

package room

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

// The two browser contexts use separate accounts. Only the identity provider,
// model and member backend are fixtures. Both pages use the deployment router.
func TestConversationSharingBrowser(t *testing.T) {
	if os.Getenv("TEAMX_SPACE_IDENTITY_BROWSER") != "1" {
		t.Skip("optional Chromium acceptance of hosted conversation sharing")
	}
	local, admin := localAccountServer(t, t.TempDir())
	reader := issueAccount(t, local, admin, userManagementInput{Action: "create", Name: "reader"})
	remote := renewableHost(t, t.TempDir(), newRenewableProviderFixture(), "")
	gateway := &oauthModelGatewayFixture{}
	var sites []map[string]string
	for _, s := range []*spaceServer{local, remote} {
		s.access.config.Deployment.ConversationSharing = "authenticated"
		var cookie *http.Cookie
		var space, owner string
		if s == local {
			author := issueAccount(t, local, admin, userManagementInput{Action: "create", Name: "author"})
			cookie, space = loginAccount(t, local, author)
			owner = author.ID
		} else {
			var subject userSubject
			cookie, subject, space = hostedLogin(t, remote, "author")
			owner = subject.UserID
		}
		m := hostedGitLabReady(t, s, space, cookie)
		m.mu.Lock()
		room, err := m.create(roomSelection{CreateID: "review", IsDirect: true, AgentRoleID: assistantRoleID, Name: "复核讨论", Avatar: assistantAvatar{Icon: "flower", Color: "sky"}})
		m.mu.Unlock()
		if err != nil {
			t.Fatal(err)
		}
		// Seed a closed conversation once, crossing the default page boundary.
		count := 1
		if s == local {
			count = 51
		}
		messages := make([]RoomMessage, count)
		for i := range messages {
			messages[i].Text = fmt.Sprintf("讨论记录 %d", i+1)
		}
		root, first := shareDeliveryFixture(t, m, room)
		writeFileFixture(t, filepath.Join(root, "private", "图表.png"), attachmentTestPNG(t, false))
		latest := first
		latest.Text = "修订 " + first.Text + " [Word](private/月度任务单.docx) [图表](private/图表.png)"
		messages = append([]RoomMessage{first}, messages...)
		messages = append(messages[:len(messages)-1], latest, messages[len(messages)-1])
		if s == local {
			messages[3].ReplyTo = 3
		}
		appendSharedDiscussion(t, m, room, owner, messages...)
		m.mu.Lock()
		group, err := m.create(roomSelection{CreateID: "updates", TeamID: "sample", Name: "项目进展"})
		m.mu.Unlock()
		if err != nil {
			t.Fatal(err)
		}
		messages = make([]RoomMessage, 24)
		for i := range messages {
			messages[i].Text = fmt.Sprintf("进展记录 %d", i+1)
		}
		appendSharedDiscussion(t, m, group, owner, messages...)
		collab := sharedCollaborationRoom(t, m, group.RoomIdentity)
		if s == local {
			_, delivery := shareDeliveryFixture(t, m, collab)
			delivery.Text = "请核对导出结果\n\n" + delivery.Text
			appendSharedDiscussion(t, m, collab, owner, delivery)
		}
		publishSharedTasks(m, collab.RoomIdentity, nil)
		// Separate fixture control for the test driver. Neither browser has an
		// endpoint that can change the observation through the deployment router.
		control := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			publishSharedTasks(m, collab.RoomIdentity, func(o *taskapi.Observation) {
				o.Tasks[1].AwaitingIndependentReview = r.URL.Path == "/review"
			})
			w.WriteHeader(http.StatusNoContent)
		}))
		t.Cleanup(control.Close)
		server := httptest.NewTLSServer(s)
		t.Cleanup(server.Close)
		s.access.public = server.URL
		if login := s.access.login; login != nil {
			login.origin = server.URL
			login.callback = server.URL + externalCallbackPath
			s.access.config.Deployment.Model = gatewayDefaultsForTest()
			s.access.gateway = gateway
		}
		sites = append(sites, map[string]string{"control": control.URL, "url": server.URL, "space": space, "name": cookie.Name, "value": cookie.Value})
	}
	payload, err := json.Marshal(sites)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", "testdata/conversation_sharing_browser.cjs")
	cmd.Env = append(os.Environ(), "TEAMX_TEST_ACCOUNT="+reader.Token, "TEAMX_TEST_SITES="+string(payload))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("Chromium sharing: %v\n%s", err, out)
	} else {
		t.Log(string(out))
	}
	if gateway.calls.Load() != 1 {
		t.Fatal("expected one Hub request on explicit personal entry", gateway.calls.Load())
	}
}
