package room

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/registry"
)

func TestNativeAuthorizationChildLinkPreservesResultNotification(t *testing.T) {
	m, _, _, op, _ := connectNative(t)
	subscribeConnect(t, m, op, "inbox")
	m.deliverConnectNotifications(t.Context())
	before, err := os.ReadFile(m.connectNotificationPath(op.ID))
	if err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	op, err = m.readPlatformConnectLocked(op.ID)
	if err == nil {
		op.Native.ChildOperationID, err = newOpaqueID()
	}
	if err == nil {
		err = m.savePlatformConnectLocked(&op)
	}
	if err == nil {
		_, err = m.platformConnectInteractionLocked(op, true)
	}
	m.mu.Unlock()
	if err != nil {
		t.Fatal("linking a later authorization invalidated the original result", err)
	}
	after, err := os.ReadFile(m.connectNotificationPath(op.ID))
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("observation rewrote the original notification", err)
	}
	// Metadata updates must not weaken result identity or timestamp bounds.
	var n platformOperationNotification
	if err = json.Unmarshal(before, &n); err != nil {
		t.Fatal(err)
	}
	for _, change := range []string{"identity", "future"} {
		t.Run(change, func(t *testing.T) {
			copy := n
			event := *n.Event
			copy.Event = &event
			if change == "identity" {
				copy.Event.SourceSeq++
			} else {
				copy.Event.CreatedAt = op.UpdatedAt.Add(time.Second)
			}
			m.mu.Lock()
			err := m.saveConnectNotificationLocked(copy)
			if err == nil {
				_, err = m.readConnectNotificationLocked(op)
			}
			m.mu.Unlock()
			if err == nil {
				t.Fatal("corrupt notification accepted")
			}
		})
	}
}

func TestNativeAuthorizationRetryInheritsContinuationPolicy(t *testing.T) {
	for _, mode := range []string{"inbox", "none"} {
		t.Run(mode, func(t *testing.T) {
			m, _, req, approved := nativeFixtureWithInputs(t, true)
			req.Notify = &mode
			op := connectHTTP(t, m, "start", req)
			view := nativeControl(t, m, req, op, "native-application", json.RawMessage(nativeTestClient))
			op.Version = view.Version
			auth := m.connectionProviders["gmail"].Authorization
			begin := auth.Begin
			auth.Begin = func(context.Context, registry.OAuthApplication, http.RoundTripper, string) (platforms.AuthorizationSession, error) {
				return platforms.AuthorizationSession{URL: "https://accounts.google.com/o/oauth2/v2/auth?state=fixture", Wait: func() (platform.Validation, platform.OAuthTokens, error) {
					return platform.Validation{}, platform.OAuthTokens{}, errors.New("fixture network failure")
				}}, nil
			}
			nativeControl(t, m, req, op, "native-authorize", nil)
			op = nativeWait(t, m, op.ID)
			if op.Status != "failed" {
				t.Fatal(op.Status)
			}
			m.deliverConnectNotifications(t.Context())
			auth.Begin = begin
			view = nativeControl(t, m, req, op, "native-authorize", nil)
			// Recover a crash between saving the child and its inherited policy.
			if err := os.Remove(m.connectNotificationPath(view.OperationID)); err != nil {
				t.Fatal(err)
			}
			parent := nativeWait(t, m, op.ID)
			restored := nativeControl(t, m, req, parent, "native-authorize", nil)
			if restored.OperationID != view.OperationID {
				t.Fatal("policy recovery created another authorization")
			}
			approved <- true
			child := nativeWait(t, m, view.OperationID)
			if child.Status != "completed" || child.ParentOperationID != op.ID {
				t.Fatal("retry did not preserve the original operation")
			}
			m.deliverConnectNotifications(t.Context())
			n := connectNotification(t, m, child.ID)
			if n.Mode != mode {
				t.Fatalf("continuation policy = %s, want %s", n.Mode, mode)
			}
			if mode == "inbox" && n.Receipt == nil && (n.RoomEvent == nil || len(n.RoomEvent.Targets) != 1 || n.RoomEvent.Targets[0] != child.MembershipID) {
				t.Fatal("successful retry did not notify the original member")
			}
			w := managerHTTP(m, "/v1/platforms/interactions/list", platformConnectInteractionRequest{ServiceInfo: req.ServiceInfo, Caller: humanCaller})
			if w.Code != http.StatusOK {
				t.Fatal("parent and retry progress unavailable", w.Code, w.Body.String())
			}
			// An explicit later policy belongs to the child, not the parent.
			other := "none"
			if mode == "none" {
				other = "inbox"
			}
			subscribeConnect(t, m, child, other)
			parent = nativeWait(t, m, op.ID)
			nativeControl(t, m, req, parent, "native-authorize", nil)
			if got := connectNotification(t, m, child.ID); got.Mode != other {
				t.Fatal("restoring a retry replaced its explicit continuation policy")
			}
		})
	}
}
