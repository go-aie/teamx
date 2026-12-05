package room

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"testing"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform/registry"
)

func nativeProxyAccess() *serverAccess {
	return &serverAccess{public: "https://teamx.example", internal: "http://127.0.0.1:8088", activeMode: accessProxy, proxies: map[netip.Addr]bool{netip.MustParseAddr("127.0.0.1"): true}}
}
func nativeProxyRequest(body []byte) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "http://teamx.example/v1/platforms/interactions/native-authorize", bytes.NewReader(body))
	r.RemoteAddr = "127.0.0.1:12345"
	r.Header.Set("Origin", "https://teamx.example")
	r.Header.Set("X-Forwarded-Proto", "https")
	return r.WithContext(context.WithValue(r.Context(), accessContextKey{}, nativeProxyAccess()))
}

func TestNativeAuthorizationReturnOrigin(t *testing.T) {
	endpoint, _ := url.Parse("http://127.0.0.1:8088")
	for _, name := range []string{"proxy", "local", "internal", "no-context", "wrong-host", "untrusted-proxy", "forwarded-host", "userinfo", "wrong-port", "path", "query"} {
		t.Run(name, func(t *testing.T) {
			r := nativeProxyRequest(nil)
			want := ""
			switch name {
			case "proxy":
				want = "https://teamx.example/"
			case "local":
				r.Header.Set("Origin", "http://localhost:8088")
				want = "http://localhost:8088/"
			case "internal":
				r.Header.Del("Origin")
				want = endpoint.String()
			case "no-context":
				r = r.WithContext(context.Background())
			case "wrong-host":
				r.Header.Set("Origin", "https://other.example")
			case "untrusted-proxy":
				r.RemoteAddr = "192.0.2.1:12345"
			case "forwarded-host":
				r.Header.Set("X-Forwarded-Host", "teamx.example")
			case "userinfo":
				r.Header.Set("Origin", "http://user@localhost:8088")
			case "wrong-port":
				r.Header.Set("Origin", "http://localhost:9999")
			case "path":
				r.Header.Set("Origin", "http://localhost:8088/path")
			case "query":
				r.Header.Set("Origin", "http://localhost:8088?")
			}
			got, err := nativeAuthorizationReturnURL(r, endpoint)
			if want != "" {
				if err != nil || got != want {
					t.Fatal(got, err)
				}
			} else if !errors.Is(err, ErrIdentity) || got != "" {
				t.Fatal("untrusted return origin accepted", got, err)
			}
		})
	}
}

func TestNativeAuthorizationFromTrustedHTTPSPage(t *testing.T) {
	m, _, agent, _ := nativeFixture(t)
	op := connectHTTP(t, m, "start", agent)
	view := nativeControl(t, m, agent, op, "native-application", json.RawMessage(nativeTestClient))
	op.Version = view.Version
	var returned string
	auth := m.connectionProviders["gmail"].Authorization
	begin := auth.Begin
	auth.Begin = func(ctx context.Context, a registry.OAuthApplication, transport http.RoundTripper, returnURL string) (platforms.AuthorizationSession, error) {
		returned = returnURL
		return begin(ctx, a, transport, returnURL)
	}
	body, _ := json.Marshal(platformConnectInteractionRequest{ServiceInfo: agent.ServiceInfo, Caller: humanCaller, OperationID: op.ID, Version: op.Version})
	w := httptest.NewRecorder()
	m.servePlatformConnectInteraction(w, nativeProxyRequest(body))
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &view) != nil || view.Interaction.URL == "" || returned != "https://teamx.example/" {
		t.Fatal(w.Code, returned, w.Body.String())
	}
	op.Version = view.Version
	nativeControl(t, m, agent, op, "cancel", nil)
	if done := nativeWait(t, m, op.ID); done.Status != "cancelled" {
		t.Fatal(done.Status)
	}
}
