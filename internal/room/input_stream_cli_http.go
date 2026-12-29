package room

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
)

type inputCLIEnvelope struct {
	ServiceInfo
	Caller    Caller          `json:"caller"`
	Tool      string          `json:"tool"`
	Arguments json.RawMessage `json:"arguments"`
	Execution string          `json:"execution"`
	Call      string          `json:"call"`
}

func runInputHTTPCLI(ctx context.Context, args []string, out io.Writer, env func(string) string) error {
	return runInputCLI(ctx, append([]string{"inbox"}, args...), out, func(ctx context.Context, name string, data []byte) error {
		client := cliClient{endpoint: strings.TrimRight(env("TEAMX_ENDPOINT"), "/"), http: &http.Client{Timeout: time.Minute}}
		id, err := client.identity(ctx, env("TEAMX_ROOM_ID"), env)
		if err != nil {
			return err
		}
		var binding struct {
			Token string `json:"token"`
			Call  string `json:"call"`
		}
		if json.Unmarshal([]byte(env("DSH_TEAMX_INPUT_BINDING")), &binding) != nil || binding.Token == "" || binding.Call == "" {
			return ErrIdentity
		}
		suffix, err := randomAccessToken()
		if err != nil {
			return err
		}
		flush := func() error {
			if f, ok := out.(interface{ Flush() error }); ok {
				return f.Flush()
			}
			return nil
		}
		req := inputCLIEnvelope{ServiceInfo: id.ServiceInfo, Caller: id.Caller, Tool: name, Arguments: data, Execution: binding.Token, Call: binding.Call + "/" + suffix}
		var result json.RawMessage
		if err := client.request(ctx, "/v1/inputs", &req, &result); err != nil {
			return err
		}
		if err := writeOutput(out, append(result, '\n')); err != nil {
			return err
		}
		return flush()
	})
}
func (s *service) serveInputCLI(w http.ResponseWriter, r *http.Request) {
	var req inputCLIEnvelope
	if r.Method != http.MethodPost {
		w.WriteHeader(405)
		return
	}
	if !decodeToolRequest(w, r, &req) {
		return
	}
	if !s.unifiedInputs || (s.inboxMode != "cli" && req.Tool != "file" && req.Tool != "ask") || s.access == nil || req.ServiceInfo != s.info || req.Caller.Kind != "agent" {
		writeAPIError(w, ErrIdentity)
		return
	}
	s.access.mu.Lock()
	input := s.access.inputBindings[sha256.Sum256([]byte(req.Execution))]
	if input != nil && (req.Tool == "file" || req.Tool == "ask") {
		input.active.Add(1)
		defer input.active.Done()
	}
	s.access.mu.Unlock()
	if input == nil || input.service != s || agentCallerIdentity(input.storage.id) != req.Caller || input.check(r.Context()) != nil {
		writeAPIError(w, ErrIdentity)
		return
	}
	if req.Tool == "ask" {
		s.serveAsk(w, r, input, req.Arguments)
		return
	}
	if req.Tool == "file" {
		var file roomFileRequest
		if !input.unified || input.ctx.Err() != nil || decodeRequestJSON(string(req.Arguments), &file) != nil || !file.valid() {
			writeAPIError(w, ErrRequest)
			return
		}
		s.serveAttachmentContent(w, r, req.Caller, file.ID, file.Seq, input)
		return
	}
	if req.Tool == "list" {
		v, err := input.listInputStreams(r.Context(), req.Arguments)
		if err != nil {
			writeAPIError(w, err)
			return
		}
		_ = json.NewEncoder(w).Encode(v)
		return
	}
	if req.Tool != "read" {
		writeAPIError(w, ErrRequest)
		return
	}
	result, _, release, err := input.readStream(r.Context(), req.Call, req.Arguments)
	if release != nil {
		defer release()
	}
	if err != nil {
		writeAPIError(w, err)
		return
	}
	block, ok := result.Content[0].(mcp.TextContent)
	if !ok {
		writeAPIError(w, ErrInvalid)
		return
	}
	// A text page is already final JSON. Preserve its exact cached encoding.
	if len(result.Content) == 1 {
		_, _ = io.WriteString(w, block.Text+"\n")
		return
	}
	// Keep the original field values, including escapes on older pages,
	// when attaching native image blocks to the CLI response.
	var view map[string]json.RawMessage
	if json.Unmarshal([]byte(block.Text), &view) != nil || view == nil {
		writeAPIError(w, ErrInvalid)
		return
	}
	view["content"], err = json.Marshal(result.Content[1:])
	if err != nil {
		writeAPIError(w, err)
		return
	}
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(view)
}
