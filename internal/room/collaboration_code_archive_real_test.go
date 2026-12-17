//go:build e2e && collaboration_real && (darwin || linux)

package room

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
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
	var q struct {
		Core, Hub, Credentials, Subject, Root string
		ReviewerCredentials                   string `json:"reviewer_credentials"`
		ReviewerSubject                       string `json:"reviewer_subject"`
	}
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
	var transportMu sync.Mutex
	var mergeResponses [][]byte
	mergeWrites := map[string]int{}
	dropped := false
	exerciseMergeLoss := os.Getenv("TEAMX_COLLABORATION_M4_MODE") == "auto" && os.Getenv("TEAMX_COLLABORATION_M4_RECOVERY") != "normal"
	if exerciseMergeLoss {
		// Lose exactly one successful native merge response, after the Hub has
		// committed it. No business response or recovered receipt is fabricated.
		proxy.ModifyResponse = func(r *http.Response) error {
			if r.Request.Method != http.MethodPost || !strings.HasSuffix(r.Request.URL.Path, "/land") || r.StatusCode < 200 || r.StatusCode >= 300 {
				return nil
			}
			transportMu.Lock()
			defer transportMu.Unlock()
			if dropped {
				return nil
			}
			raw, err := io.ReadAll(r.Body)
			if err != nil {
				return err
			}
			_ = r.Body.Close()
			mergeResponses = append(mergeResponses, raw)
			dropped = true
			return errors.New("M4 disposable transport lost the original applied merge response")
		}
	}
	proxy.Director = func(r *http.Request) {
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/land") {
			raw, err := io.ReadAll(r.Body)
			if err == nil {
				r.Body = io.NopCloser(bytes.NewReader(raw))
				var request struct {
					RequestID string `json:"requestId"`
				}
				if json.Unmarshal(raw, &request) == nil && request.RequestID != "" {
					transportMu.Lock()
					mergeWrites[request.RequestID]++
					transportMu.Unlock()
				}
			}
		}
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
	transportEvidence := filepath.Join(private, "transport-evidence.json")
	defer func() {
		transportMu.Lock()
		defer transportMu.Unlock()
		raw, _ := json.MarshalIndent(map[string]any{"merge_response_dropped": dropped, "original_successful_responses": mergeResponses, "merge_writes_by_request": mergeWrites}, "", "  ")
		if err := os.WriteFile(transportEvidence, raw, 0600); err != nil {
			t.Error(err)
		}
		if os.Getenv("TEAMX_COLLABORATION_M4_MODE") != "" || os.Getenv("TEAMX_COLLABORATION_W2C") != "" {
			if scenario := os.Getenv("TEAMX_COLLABORATION_W2C"); scenario != "" && !t.Failed() && os.Getenv("TEAMX_SCION_TEST_ARCHIVE_PREFLIGHT") != "1" {
				want := 3
				if scenario == "isolated-diamond" || os.Getenv("TEAMX_W3E") == "1" {
					want = 4
				} else if os.Getenv("TEAMX_COLLABORATION_M4_RECOVERY") == "worker-crash" {
					want = 0 // Stop before delivery. Any native merge is a failure.
				}
				if len(mergeWrites) != want {
					t.Errorf("expected %d distinct native merges, observed %d", want, len(mergeWrites))
				}
			}
			for requestID, count := range mergeWrites {
				if count != 1 {
					t.Errorf("repeated original native merge %s: %d writes", requestID, count)
				}
			}
			if exerciseMergeLoss && !dropped {
				t.Error("M4 did not exercise an applied native merge response loss")
			}
		}
	}()
	t.Setenv("TEAMX_COLLABORATION_M4_TRANSPORT_EVIDENCE", transportEvidence)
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
	if os.Getenv("TEAMX_COLLABORATION_M4_MODE") != "" {
		if q.ReviewerSubject == "" || q.ReviewerSubject == q.Subject || strings.HasPrefix(q.ReviewerSubject, "agent:") {
			t.Fatal("M4 requires a distinct disposable human platform reviewer")
		}
		var reviewer map[string]string
		raw, err := os.ReadFile(q.ReviewerCredentials)
		if err != nil || json.Unmarshal(raw, &reviewer) != nil || reviewer[q.Core] == "" {
			t.Fatal("isolated reviewer credential missing")
		}
		reviewerPath := filepath.Join(private, "reviewer-credentials.json")
		raw, _ = json.Marshal(map[string]string{server.URL: reviewer[q.Core]})
		if err := os.WriteFile(reviewerPath, raw, 0600); err != nil {
			t.Fatal(err)
		}
		defer os.Remove(reviewerPath)
		t.Setenv("TEAMX_COLLABORATION_M4_REVIEWER_CREDENTIALS", reviewerPath)
		t.Setenv("TEAMX_COLLABORATION_M4_REVIEWER", q.ReviewerSubject)
	}
	t.Setenv("TEAMX_SCION_TEST_CREDENTIALS", credential)
	repo := "probe/p4-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	runCollaborationArchiveReal(t, server.URL, repo, q.Subject, ca, true)
}
