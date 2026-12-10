//go:build e2e && collaboration_real && (darwin || linux)

package room

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/http2"
)

// The same official disposable Core/Hub as P3.8a, with a fixture-only HTTPS
// frontend. After connection bootstrap, only the extracted archive process,
// public APIs, real MemberAgent/DSH and Chromium perform the workflow.
func TestCodeWorkflowArchiveRealHub(t *testing.T) {
	if os.Getenv("TEAMX_SCION_TEST_CODE_ARCHIVE") != "1" {
		t.Skip("explicit disposable Hub, extracted candidate and real model opt-in required")
	}
	var q struct{ Core, Hub, Credentials, Subject, Root string }
	b, err := os.ReadFile(os.Getenv("TEAMX_SCION_TEST_ISOLATED_CONFIG"))
	if err != nil || json.Unmarshal(b, &q) != nil || q.Subject != "probe-author" {
		t.Fatal("isolated official fixture required")
	}
	for _, address := range []string{q.Core, q.Hub} {
		u, e := url.Parse(address)
		if e != nil || u.Scheme != "http" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || net.ParseIP(u.Hostname()) == nil || !net.ParseIP(u.Hostname()).IsLoopback() || u.Port() == "" {
			t.Fatal("disposable loopback backend required")
		}
	}
	core, _ := url.Parse(q.Core)
	hub, _ := url.Parse(q.Hub)
	backend := &http2.Transport{AllowHTTP: true, DialTLSContext: func(ctx context.Context, network, addr string, _ *tls.Config) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}}
	defer backend.CloseIdleConnections()
	proxy := httputil.NewSingleHostReverseProxy(core)
	proxy.Transport = backend
	proxy.Director = func(r *http.Request) {
		target := core
		if strings.HasPrefix(r.URL.Path, "/api/v1/") || strings.HasPrefix(r.URL.Path, "/scion.hub.") {
			target = hub
		}
		r.URL.Scheme, r.URL.Host, r.Host = target.Scheme, target.Host, target.Host
	}
	certificate, pem := codeEntryFixtureTLS(t)
	server := httptest.NewUnstartedServer(proxy)
	server.TLS = &tls.Config{Certificates: []tls.Certificate{certificate}, MinVersion: tls.VersionTLS12}
	server.EnableHTTP2 = true
	server.StartTLS()
	defer server.Close()
	private := filepath.Join(q.Root, "archive-transport-"+strconv.FormatInt(time.Now().UnixNano(), 10))
	if err = os.Mkdir(private, 0700); err != nil {
		t.Fatal(err)
	}
	ca, credential := filepath.Join(private, "ca.pem"), filepath.Join(private, "credentials.json")
	if err = os.WriteFile(ca, pem, 0600); err != nil {
		t.Fatal(err)
	}
	var secrets map[string]string
	b, err = os.ReadFile(q.Credentials)
	if err != nil || json.Unmarshal(b, &secrets) != nil || secrets[q.Core] == "" {
		t.Fatal("isolated credential missing")
	}
	b, _ = json.Marshal(map[string]string{server.URL: secrets[q.Core]})
	if err = os.WriteFile(credential, b, 0600); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(credential)
	t.Setenv("TEAMX_SCION_TEST_CREDENTIALS", credential)
	repo := "probe/p4-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	runCollaborationArchiveReal(t, server.URL, repo, q.Subject, ca, true)
}
