//go:build e2e && darwin

package room

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/agent/dsh"
)

// TestLocalComputerC6Vision reads a synthetic window through a separate ACP
// session. The optional fixture endpoint only accepts a fixed set of test programs.
func TestLocalComputerC6Vision(t *testing.T) {
	dir := os.Getenv("TEAMX_C6_VISION")
	if dir == "" {
		t.Skip("opt-in C6 fixture image")
	}
	cfg, entry, credential := inputAcceptanceModel(t)
	endpoint := os.Getenv("TEAMX_C6_ENDPOINT")
	var blocks []dsh.ContentBlock
	if endpoint == "" {
		img, err := os.ReadFile(filepath.Join(dir, "window"))
		if err != nil {
			t.Fatal(err)
		}
		mime := http.DetectContentType(img)
		if !strings.HasPrefix(mime, "image/") {
			t.Fatal("invalid fixture image")
		}
		blocks = []dsh.ContentBlock{{Type: "text", Text: "Read the eight hexadecimal characters after the arrow next to Copy title. Return only those uppercase characters."}, {Type: "image", MIMEType: mime, Data: img}}
	} else {
		u, err := url.Parse(endpoint)
		if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.User != nil {
			t.Fatal("invalid fixture endpoint")
		}
		blocks = []dsh.ContentBlock{{Type: "text", Text: `Use only the provided CUA tools to set the test window title to the eight uppercase hexadecimal characters shown after the arrow next to Copy title. Read the CUA reference first. The fixture has already bound c6Window and c6App. Only the following exact programs are approved (no Markdown or additional code). Supply a short description in each tool call.
Observe the window: inspect(await c6Window.getScreenshot())
Save once, substituting the eight characters for XXXXXXXX: await c6App.typeText("XXXXXXXX"); await c6App.pressKey("Return")
Confirm by reading the window again using the observation program. Never retry the input. Return only the eight characters if verified.`}}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	opts := dsh.Options{
		BinaryPath: cfg.Runtime.DSH.BinaryPath, BinaryArgs: cfg.Runtime.DSH.BinaryArgs, Artifact: cfg.Runtime.DSH.Artifact,
		Workspace: t.TempDir(), StateDir: filepath.Join(t.TempDir(), "state"), Model: entry.materialize(), Credential: credential,
		Environment:  []string{"PATH=/usr/bin:/bin", "HOME=" + t.TempDir(), "TMPDIR=" + t.TempDir()},
		Instructions: "Transcribe only the supplied image. Do not use tools or read files.",
		Permission: func(context.Context, dsh.PermissionRequest) (string, error) {
			return "", errors.New("no tools in C6 vision turn")
		},
	}
	var images atomic.Int64
	if endpoint != "" {
		opts.Instructions = "Operate only the synthetic C6 fixture via its approved CUA tools. Do not access any other resource."
		opts.MCPServers = []dsh.MCPHTTPServer{{Name: "c6", Type: "http", URL: endpoint}}
	}
	// Observe only usage in the configured chat completion stream.
	var tokens atomic.Int64
	upstream, err := url.Parse(opts.Model.BaseURL)
	if err != nil || upstream.Host == "" {
		t.Fatal("invalid upstream")
	}
	proxy := &httputil.ReverseProxy{Rewrite: func(p *httputil.ProxyRequest) {
		p.Out.URL.Scheme, p.Out.URL.Host, p.Out.Host = upstream.Scheme, upstream.Host, upstream.Host
		p.Out.Header.Del("Accept-Encoding")
	}, ModifyResponse: func(r *http.Response) error {
		if !strings.HasPrefix(r.Header.Get("Content-Type"), "text/event-stream") {
			return nil
		}
		body := r.Body
		reader, writer := io.Pipe()
		r.Body = reader
		go func() {
			defer body.Close()
			scanner := bufio.NewScanner(io.TeeReader(body, writer))
			scanner.Buffer(nil, 8<<20)
			for scanner.Scan() {
				var row struct {
					Usage struct {
						Prompt int64 `json:"prompt_tokens"`
					} `json:"usage"`
				}
				if json.Unmarshal(bytes.TrimSpace(bytes.TrimPrefix(scanner.Bytes(), []byte("data:"))), &row) == nil && row.Usage.Prompt > 0 {
					tokens.Add(row.Usage.Prompt)
				}
			}
			writer.CloseWithError(scanner.Err())
		}()
		return nil
	}}
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if endpoint != "" {
			var body map[string]json.RawMessage
			var tools []json.RawMessage
			if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<20)).Decode(&body) != nil || json.Unmarshal(body["tools"], &tools) != nil {
				http.Error(w, "expected tools", 400)
				return
			}
			var keep []json.RawMessage
			for _, raw := range tools {
				var d struct{ Function struct{ Name string } }
				if json.Unmarshal(raw, &d) == nil && regexp.MustCompile(`(^|[_.-])cua_(run_code|get_api_reference|reset)$`).MatchString(d.Function.Name) {
					keep = append(keep, raw)
				}
			}
			if len(keep) != 3 {
				http.Error(w, "expected CUA catalog", 400)
				return
			}
			var messages any
			if json.Unmarshal(body["messages"], &messages) == nil {
				images.Store(int64(computerImageParts(messages)))
			}
			body["tools"], _ = json.Marshal(keep)
			data, err := json.Marshal(body)
			if err != nil {
				http.Error(w, "invalid model request", 400)
				return
			}
			r.Body.Close()
			r.Body = io.NopCloser(bytes.NewReader(data))
			r.ContentLength = int64(len(data))
			r.Header.Set("Content-Length", fmt.Sprint(len(data)))
		}
		proxy.ServeHTTP(w, r)
	}))
	defer gateway.Close()
	opts.Model.BaseURL = gateway.URL + upstream.Path
	session, err := dsh.Open(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := session.Close(context.Background()); err != nil {
			t.Error(err)
		}
	}()
	result, err := session.RunPrompt(ctx, blocks)
	if err != nil {
		t.Fatal(err)
	}
	title := strings.TrimSpace(result.Text)
	if endpoint == "" && (len(result.Tools) != 0 || !regexp.MustCompile("^[0-9A-F]{8}$").MatchString(title)) {
		t.Fatal("unexpected transcription or tool use")
	}
	if !regexp.MustCompile("^[0-9A-F]{8}$").MatchString(title) {
		title = ""
	}
	raw, err := json.Marshal(map[string]any{"title": title, "model": entry.ModelID, "inputTokens": tokens.Load(), "imageParts": images.Load(), "toolEvents": len(result.Tools)})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "prediction"), raw, 0600); err != nil {
		t.Fatal(err)
	}
}
