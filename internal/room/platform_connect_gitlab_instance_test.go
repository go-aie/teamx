package room

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"
)

func TestGitLabConnectPersonalInstanceConfigurationAndAuthorization(t *testing.T) {
	for _, initial := range []string{"", "https://gitlab.com"} {
		t.Run(initial, func(t *testing.T) {
			g, svc, _, req := gitlabConnectFixture(t)
			m := g.h.m
			appID, origin := req.Input.ApplicationID, req.Input.Origin
			req.Input.ApplicationID, req.Input.Origin = "", initial
			op := connectHTTP(t, m, "start", req)
			targetID := op.PlatformID
			if op.Setup == nil || op.Setup.Origin != initial || initial == "" && op.Setup.ApplicationsURL != "" {
				t.Fatal("instance was invented", op.Setup)
			}
			control := interactionRequest(svc, op)
			control.Origin = origin + "/"
			w := managerHTTP(m, "/v1/platforms/interactions/configure", control)
			var view platformConnectInteractionView
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &view) != nil || view.Origin != origin || view.Setup == nil || view.Setup.ApplicationsURL != origin+"/-/user_settings/applications" || view.Version <= op.Version {
				t.Fatal(w.Code, w.Body.String())
			}
			if w := managerHTTP(m, "/v1/platforms/interactions/configure", control); w.Code != 409 {
				t.Fatal("stale instance edit admitted", w.Code)
			}
			// Replays keep the original Agent input while status exposes the human choice.
			op = connectHTTP(t, m, "start", req)
			if op.Input != *req.Input || op.ConfiguredOrigin != origin || op.PlatformID != targetID {
				t.Fatal("human edit changed original request", op)
			}
			m.mu.Lock()
			err := m.recoverPlatformConnectLocked()
			m.mu.Unlock()
			if err != nil {
				t.Fatal(err)
			}
			op = connectHTTP(t, m, "status", connectObservation(req))
			if op.Setup == nil || op.Setup.Origin != origin || op.Status != "waiting" {
				t.Fatal("instance choice did not survive recovery", op)
			}
			w = gitlabSetupConnectControl(m, req, op.Version, appID, "", nil)
			if w.Code != 200 || len(w.Result().Cookies()) != 1 {
				t.Fatal(w.Code, w.Body.String())
			}
			var authorized struct {
				URL string `json:"authorization_url"`
			}
			if json.Unmarshal(w.Body.Bytes(), &authorized) != nil {
				t.Fatal(w.Body.String())
			}
			u, err := url.Parse(authorized.URL)
			if err != nil || u.Scheme+"://"+u.Host != origin {
				t.Fatal("authorization used the initial instance", authorized)
			}
			bound := connectHTTP(t, m, "status", connectObservation(req))
			control.Version, control.Origin = bound.Version, "https://other.example"
			if w := managerHTTP(m, "/v1/platforms/interactions/configure", control); w.Code != 409 {
				t.Fatal("bound instance changed", w.Code)
			}
			m.mu.Lock()
			session := m.gitlabConnectSessionLocked(op.ID).gitlabAuthView
			m.mu.Unlock()
			if result := g.callback(session, w.Result().Cookies()[0], nil); result.Code != 303 {
				t.Fatal(result.Code, result.Body.String())
			}
			done := connectHTTP(t, m, "status", connectObservation(req))
			file, err := m.platforms.Load()
			if err != nil || done.Status != "completed" || done.Account.Instance != origin || len(file.Platforms) != 1 || file.Platforms[0].URL != origin || done.Input != *req.Input {
				t.Fatal("connection did not retain the chosen instance", err, done)
			}
		})
	}
}

func TestGitLabConnectInstanceConfigurationBoundaries(t *testing.T) {
	g, svc, _, req := gitlabConnectFixture(t)
	m := g.h.m
	req.Input.ApplicationID = ""
	op := connectHTTP(t, m, "start", req)
	control := interactionRequest(svc, op)
	for _, origin := range []string{"", "http://gitlab.example", "https://user:secret@gitlab.example", "https://gitlab.example/path", "https://gitlab.example?query=1", "https://gitlab.example#fragment"} {
		control.Origin = origin
		if w := managerHTTP(m, "/v1/platforms/interactions/configure", control); w.Code != 400 {
			t.Fatal("invalid instance accepted", origin, w.Code, w.Body.String())
		}
	}
	control.Origin = "https://other.example"
	for _, change := range []func(*platformConnectInteractionRequest){
		func(r *platformConnectInteractionRequest) { r.Caller.ID = "another-human" },
		func(r *platformConnectInteractionRequest) { r.Caller = req.Caller },
		func(r *platformConnectInteractionRequest) { r.ServiceEpoch = "old" },
		func(r *platformConnectInteractionRequest) { r.RoomInstance = "other-room" },
	} {
		foreign := control
		change(&foreign)
		if w := managerHTTP(m, "/v1/platforms/interactions/configure", foreign); w.Code != 403 {
			t.Fatal("foreign configuration accepted", w.Code, w.Body.String())
		}
	}
	// Managed deployment must reject user instance edits even for an unbound card.
	f := managedGitLabFixture(t)
	m.config.setApplicationSource("gitlab", f.catalog.ForSpace("user", strings.Repeat("a", 32)))
	if w := managerHTTP(m, "/v1/platforms/interactions/configure", control); w.Code != 409 {
		t.Fatal("managed instance changed", w.Code, w.Body.String())
	}
}
