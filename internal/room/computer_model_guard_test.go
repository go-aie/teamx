package room

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

// Acceptance-only guard: advertise the original catalog unchanged, but inspect
// a complete upstream response before any selected tool can reach DSH. Never
// evaluate shell text or provide fabricated successful tool results.
func computerAcceptanceModelCalls(data []byte, eventStream bool) ([]computerAcceptanceToolCall, error) {
	var calls []computerAcceptanceToolCall
	if !eventStream {
		var body struct {
			Choices []struct {
				Message struct {
					ToolCalls []computerAcceptanceToolCall `json:"tool_calls"`
				}
			}
		}
		if err := json.Unmarshal(data, &body); err != nil {
			return nil, err
		}
		for _, choice := range body.Choices {
			calls = append(calls, choice.Message.ToolCalls...)
		}
		return calls, nil
	}
	partial := map[[2]int]*computerAcceptanceToolCall{}
	order := [][2]int{}
	done := false
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(nil, 8<<20)
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		line = strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if line == "" {
			continue
		}
		if line == "[DONE]" {
			done = true
			continue
		}
		var frame struct {
			Choices []struct {
				Index int
				Delta struct {
					ToolCalls []struct {
						Index    int
						Type     string
						Function struct{ Name, Arguments string }
					} `json:"tool_calls"`
				}
			}
		}
		if err := json.Unmarshal([]byte(line), &frame); err != nil {
			return nil, err
		}
		for _, choice := range frame.Choices {
			for _, piece := range choice.Delta.ToolCalls {
				key := [2]int{choice.Index, piece.Index}
				call := partial[key]
				if call == nil {
					call = &computerAcceptanceToolCall{}
					partial[key] = call
					order = append(order, key)
				}
				if piece.Type != "" {
					call.Type = piece.Type
				}
				call.Function.Name += piece.Function.Name
				call.Function.Arguments += piece.Function.Arguments
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if !done {
		return nil, errors.New("incomplete model stream")
	}
	for _, key := range order {
		calls = append(calls, *partial[key])
	}
	return calls, nil
}

type computerAcceptanceCatalogKey struct{}

type computerAcceptanceToolCall struct {
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

func computerAcceptanceAllowCall(call computerAcceptanceToolCall, workspace string) error {
	deny := func() error { return fmt.Errorf("acceptance guard blocked tool %q", call.Function.Name) }
	if call.Type != "function" {
		return deny()
	}
	var args map[string]json.RawMessage
	if json.Unmarshal([]byte(call.Function.Arguments), &args) != nil || args == nil {
		return deny()
	}
	// MCP dispatch and argument restrictions remain at the real TeamX adapter.
	for _, name := range []string{"inbox_list", "inbox_read", "history_list", "history_read", "computer_status", "browser_open", "browser_read", "browser_input", "browser_click", "browser_download", "cua_get_api_reference", "cua_run_code", "cua_reset"} {
		if call.Function.Name == "mcp__teamx__"+name {
			return nil
		}
	}
	if call.Function.Name != "bash" {
		return deny()
	}
	for key := range args {
		switch key {
		case "command", "description", "timeoutMs", "workdir", "run_in_background", "sandbox_permissions":
		default:
			return deny()
		}
	}
	var command, dir, permissions string
	var background bool
	if json.Unmarshal(args["command"], &command) != nil {
		return deny()
	}
	if raw := args["workdir"]; raw != nil {
		if json.Unmarshal(raw, &dir) != nil {
			return deny()
		}
	}
	if dir != "" && dir != "." && filepath.Clean(dir) != workspace {
		return deny()
	}
	if raw := args["run_in_background"]; raw != nil {
		if json.Unmarshal(raw, &background) != nil || background {
			return deny()
		}
	}
	if raw := args["sandbox_permissions"]; raw != nil {
		if json.Unmarshal(raw, &permissions) != nil || permissions != "use_default" {
			return deny()
		}
	}
	if computerAcceptanceRoomSend(command) {
		return nil
	}
	switch command {
	case "pwd", "ls", "ls -a", "ls -la", "ls -1", "ls -la .", "echo ok", `echo "$TEAMX_CLI"`:
		return nil
	}
	return deny()
}

func TestComputerAcceptanceModelGuard(t *testing.T) {
	workspace := filepath.Join(t.TempDir(), "workspace")
	for _, args := range []string{`{"command":"ls"}`, `{"command":"pwd","workdir":"."}`, `{"command":"echo \"$TEAMX_CLI\""}`, `{"command":"ls -la","run_in_background":false}`} {
		var call computerAcceptanceToolCall
		call.Type = "function"
		call.Function.Name = "bash"
		call.Function.Arguments = args
		if err := computerAcceptanceAllowCall(call, workspace); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range []string{`{"command":"ls; touch bad"}`, `{"command":"echo \"$SECRET\""}`, `{"command":"echo \"$TEAMX_CLI\"; touch bad"}`, `{"command":"ls","workdir":"/"}`, `{"command":"ls","run_in_background":true}`, `{"command":"ls","sandbox_permissions":"require_escalated"}`, `{"command":"ls","environment":{"BASH_ENV":"bad"}}`, `{"command":"ls\n"}`, `null`} {
		var call computerAcceptanceToolCall
		call.Type = "function"
		call.Function.Name = "bash"
		call.Function.Arguments = args
		if err := computerAcceptanceAllowCall(call, workspace); err == nil {
			t.Fatal("unsafe tool allowed", args)
		}
	}
	stream := `data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"type":"function","function":{"name":"bash","arguments":"{\"command\":"}}]}}]}

data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"ls\"}"}}]}}]}

data: [DONE]
`
	calls, err := computerAcceptanceModelCalls([]byte(stream), true)
	if err != nil || len(calls) != 1 || calls[0].Function.Arguments != `{"command":"ls"}` {
		t.Fatal(calls, err)
	}
	if err = computerAcceptanceAllowCall(calls[0], workspace); err != nil {
		t.Fatal(err)
	}
	if _, err = computerAcceptanceModelCalls([]byte(strings.TrimSuffix(stream, "data: [DONE]\n")), true); err == nil {
		t.Fatal("incomplete stream accepted")
	}
}

// Parse only literal shell words. Substitutions, control operators, expansion
// and redirection are rejected; this is not an interpreter for model programs.
func computerAcceptanceLiteralWords(source string) ([]string, bool) {
	var words []string
	for i := 0; i < len(source); {
		for i < len(source) && (source[i] == ' ' || source[i] == '\t') {
			i++
		}
		if i == len(source) {
			break
		}
		var word strings.Builder
		for i < len(source) && source[i] != ' ' && source[i] != '\t' {
			switch source[i] {
			case '\'':
				i++
				closed := false
				for i < len(source) {
					if source[i] == '\'' {
						i++
						closed = true
						break
					}
					if source[i] == 0 {
						return nil, false
					}
					word.WriteByte(source[i])
					i++
				}
				if !closed {
					return nil, false
				}
			case '"':
				i++
				closed := false
				for i < len(source) {
					c := source[i]
					i++
					if c == '"' {
						closed = true
						break
					}
					if c == '$' || c == '`' || c == 0 {
						return nil, false
					}
					if c == '\\' {
						if i == len(source) || !strings.ContainsRune("\\\"$`", rune(source[i])) {
							return nil, false
						}
						c = source[i]
						i++
					}
					word.WriteByte(c)
				}
				if !closed {
					return nil, false
				}
			case '\\':
				i++
				if i == len(source) || source[i] == '\n' || source[i] == 0 {
					return nil, false
				}
				word.WriteByte(source[i])
				i++
			default:
				c := source[i]
				if c == 0 || strings.ContainsRune("\r\n;$`|&()<>{}*?[]~!#", rune(c)) {
					return nil, false
				}
				word.WriteByte(c)
				i++
			}
		}
		words = append(words, word.String())
	}
	return words, true
}

func computerAcceptanceRoomSend(command string) bool {
	source := ""
	for _, prefix := range []string{`"$TEAMX_CLI" `, `"${TEAMX_CLI}" `} {
		if strings.HasPrefix(command, prefix) {
			source = strings.TrimPrefix(command, prefix)
			break
		}
	}
	if source == "" {
		return false
	}
	words, ok := computerAcceptanceLiteralWords(source)
	if !ok || len(words) == 0 || words[0] != "send" {
		return false
	}
	if len(words) == 2 && words[1] == "--help" {
		return true
	}
	seen := map[string]bool{}
	for i := 1; i < len(words); i++ {
		flag := words[i]
		if seen[flag] {
			return false
		}
		seen[flag] = true
		if flag == "--json" {
			continue
		}
		if i+1 == len(words) {
			return false
		}
		i++
		value := words[i]
		switch flag {
		case "--text":
			if value == "" || len(value) > 4000 {
				return false
			}
		case "--id":
			if len(value) == 0 || len(value) > 128 {
				return false
			}
			for _, c := range value {
				if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
					return false
				}
			}
		case "--reply-to":
			if value != "1" {
				return false
			}
		default:
			return false
		}
	}
	return seen["--text"] && seen["--id"] && seen["--json"]
}

func TestComputerAcceptanceRoomSendGuard(t *testing.T) {
	good := []string{
		`"$TEAMX_CLI" send --text 'Synthetic result' --id result-1 --json`,
		`"${TEAMX_CLI}" send --text "Result \` + "`" + `code\` + "`" + `" --json --id result-1`,
		`"$TEAMX_CLI" send --reply-to 1 --text 'it'"'"'s a result' --id result-1 --json`,
		`"$TEAMX_CLI" send --help`,
	}
	for _, command := range good {
		if !computerAcceptanceRoomSend(command) {
			t.Fatal("safe send denied", command)
		}
	}
	bad := []string{
		`"$TEAMX_CLI" send --text "$(touch bad)" --id result-1 --json`,
		`"$TEAMX_CLI" send --text "` + "`touch bad`" + `" --id result-1 --json`,
		`"$TEAMX_CLI" send --text ok --id result-1 --json; touch bad`,
		`"$TEAMX_CLI" send --text ok --id result-1 --json > bad`,
		`"$TEAMX_CLI" send --text ok --id result-1 --json --room other`,
		`"$TEAMX_CLI" send --text ok --id result-1 --json --text again`,
		`"$TEAMX_CLI" send --text ok --id result-1 --json` + "\n" + `touch bad`,
		`"$TEAMX_CLI" send --text ok --id result-1 --json # comment`,
	}
	for _, command := range bad {
		if computerAcceptanceRoomSend(command) {
			t.Fatal("unsafe send allowed", command)
		}
	}
}

func computerAcceptanceAPI(access *serverAccess, current func() *service) http.Handler {
	return access.wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/send", "/v1/info":
			current().ServeHTTP(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
}

func TestComputerAcceptancePrivatePublication(t *testing.T) {
	f, _ := localComputerFixture(t)
	svc := f.input.service
	svc.access = f.access
	svc.requests = make(chan struct{}, 1)
	binding := executionBinding{ServiceInfo: svc.info, Caller: Caller{Author: Author{Kind: "agent", ID: f.opts.AgentID}, MembershipID: f.opts.MembershipID}}
	token, revoke, err := f.access.issueExecution(binding)
	if err != nil {
		t.Fatal(err)
	}
	defer revoke()
	req := apiRequest{ServiceInfo: svc.info, Caller: binding.Caller, ClientMessageID: "publication-fixture", Text: "Synthetic private result"}
	raw, _ := json.Marshal(req)
	request := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8088/v1/send", bytes.NewReader(raw))
	request.RemoteAddr = "127.0.0.1:45000"
	request.Header.Set("Authorization", "Bearer "+token)
	out := httptest.NewRecorder()
	computerAcceptanceAPI(f.access, func() *service { return svc }).ServeHTTP(out, request)
	if out.Code != http.StatusOK {
		t.Fatal("private API publication", out.Code, out.Body.String())
	}
	var receipt PostReceipt
	if json.Unmarshal(out.Body.Bytes(), &receipt) != nil || receipt.Seq == 0 {
		t.Fatal(out.Body.String())
	}
	state, err := f.h.store.LoadRoom()
	if err != nil || state.Messages[len(state.Messages)-1].Text != req.Text {
		t.Fatal("message was not persisted", err)
	}
	// Execution credentials cannot accidentally be reused at the MCP endpoint.
	request = httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8088/mcp", bytes.NewReader(raw))
	request.RemoteAddr = "127.0.0.1:45000"
	request.Header.Set("Authorization", "Bearer "+token)
	out = httptest.NewRecorder()
	f.access.serveMCP(out, request)
	if out.Code != http.StatusUnauthorized {
		t.Fatal("credential namespaces were weakened", out.Code)
	}
}
