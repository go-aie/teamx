package codex

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/membertools"
	"github.com/pelletier/go-toml/v2"
)

func TestReceiptRequiresExactNativeRecord(t *testing.T) {
	const raw = `{"id":"thread","turns":[{"id":"turn","items":[{"type":"userMessage","clientId":"call","content":[{"type":"text","text":"中文🙂\n"}]}]}]}`
	for _, key := range []string{"", "thread", "turn", "call", "中文", "userMessage", "text"} {
		var v thread
		data := raw
		if key != "" {
			data = strings.Replace(raw, key, "other", 1)
		}
		if err := json.Unmarshal([]byte(data), &v); err != nil {
			t.Fatal(err)
		}
		if (v.verify("thread", "turn", "call", "中文🙂\n") == nil) != (key == "") {
			t.Fatal(key)
		}
	}
}

func TestAttachAccountRead(t *testing.T) {
	const timeout = `{"id":1,"error":{"code":-32603,"message":"workspace routing discovery timed out"}}`
	for _, tc := range []struct {
		name, replies, want string
		reads               int
		start               bool
	}{
		{"recovered", timeout + "\n" + `{"id":2,"result":{"account":{"type":"chatgpt"}}}` + "\n" + `{"id":3,"error":{"code":-1}}`, "rejected thread/start", 2, true},
		{"interrupted read", "", "account/read response", 1, false},
		{"expired after timeout", timeout + "\n" + `{"id":2,"error":{"code":-32603,"message":"workspace routing discovery unauthorized (401)"}}`, ErrLogin.Error(), 2, false},
		{"persistent", timeout + "\n" + strings.Replace(timeout, "1", "2", 1), errRoutingTimeout.Error(), 2, false},
		{"other error", `{"id":1,"error":{"code":-32603,"message":"private","data":"private"}}`, "RPC code -32603", 1, false},
		{"wrong code", strings.Replace(timeout, "-32603", "-32602", 1), "RPC code -32602", 1, false},
		{"wrong response", `{"id":2,"result":{}}`, "ID mismatch", 1, false},
		{"request", `{"id":1,"method":"private"}`, "unexpected server request", 1, false},
		{"no login", `{"id":1,"result":{"account":null}}`, ErrLogin.Error(), 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out strings.Builder
			s := server{in: &out, lines: bufio.NewScanner(strings.NewReader(tc.replies))}
			_, err := new(worker).attach(&s, "receive")
			if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "private") || errors.Is(err, ErrLogin) != (tc.want == ErrLogin.Error()) {
				t.Fatal(err)
			}
			if strings.Count(out.String(), `"method":"account/read"`) != tc.reads || strings.Count(out.String(), `"refreshToken":false`) != tc.reads || strings.Contains(out.String(), "thread/start") != tc.start {
				t.Fatal(out.String())
			}
		})
	}
}

func TestAvailableModelAndEffort(t *testing.T) {
	const pages = `{"id":1,"result":{"data":[],"nextCursor":"more"}}
{"id":2,"result":{"data":[{"model":"gpt-6.1-terra","inputModalities":["text","image"],"supportedReasoningEfforts":[{"reasoningEffort":"high"}]}],"nextCursor":null}}`
	for _, choice := range []Selection{{"gpt-6.1-terra", "high"}, {"gpt-6.1-terra", "low"}, {"gpt-6.1-other", "high"}} {
		var out strings.Builder
		s := server{in: &out, lines: bufio.NewScanner(strings.NewReader(pages))}
		images, err := choice.checkAvailable(&s)
		want := choice == (Selection{"gpt-6.1-terra", "high"})
		if (err == nil) != want || images != want || !strings.Contains(out.String(), `"cursor":"more"`) || strings.Contains(out.String(), "turn/start") {
			t.Fatal(choice, err, out.String())
		}
	}
}

func TestModelWithoutDeclaredImageInput(t *testing.T) {
	const data = `{"id":1,"result":{"data":[{"model":"other","inputModalities":["image"]}],"nextCursor":"more"}}
{"id":2,"result":{"data":[{"model":"selected","supportedReasoningEfforts":[{"reasoningEffort":"low"}]}]}}`
	s := server{in: new(strings.Builder), lines: bufio.NewScanner(strings.NewReader(data))}
	images, err := (Selection{"selected", "low"}).checkAvailable(&s)
	if err != nil || images {
		t.Fatal("image support leaked from another model", err)
	}
}

func TestTurnNetworkFailure(t *testing.T) {
	for _, tc := range []struct {
		info  string
		retry bool
	}{
		{`{"responseStreamDisconnected":{}}`, true},
		{`{"httpConnectionFailed":{"httpStatusCode":503}}`, true},
		{`{"httpConnectionFailed":{"httpStatusCode":403}}`, false},
		{`"usageLimitExceeded"`, false},
	} {
		input := `{"id":1,"result":{"turn":{"id":"turn"}}}` + "\n" + `{"method":"turn/completed","params":{"threadId":"thread","turn":{"id":"turn","status":"failed","error":{"message":"private","codexErrorInfo":` + tc.info + `}}}}`
		s := server{in: new(strings.Builder), lines: bufio.NewScanner(strings.NewReader(input))}
		_, _, err := s.run(t.Context(), "thread", "receive", "call", "probe", nil)
		if err == nil || errors.Is(err, errModelConnection) != tc.retry || strings.Contains(err.Error(), "private") {
			t.Fatal(tc.info, err)
		}
	}
}

func TestProbeTimeout(t *testing.T) {
	for _, method := range []string{"account/read", "thread/start", "thread/resume", "turn/start"} {
		err := probeTimeout(method)
		if !errors.Is(err, ErrNetwork) || !strings.Contains(err.Error(), "https_proxy") {
			t.Fatal(method, err)
		}
	}
	if probeTimeout("command/exec") != ErrCommand || errors.Is(probeTimeout("initialize"), ErrNetwork) {
		t.Fatal("local phase marked retryable")
	}
}

func TestAccessExpiry(t *testing.T) {
	token := "header." + base64.RawURLEncoding.EncodeToString([]byte(`{"exp":123}`)) + ".signature"
	if !accessExpired(token, time.Unix(123, 0)) || accessExpired(token, time.Unix(122, 0)) {
		t.Fatal("expiration boundary")
	}
	for _, other := range []string{"opaque", "header.e30.signature", "header.invalid.signature"} {
		if accessExpired(other, time.Now()) {
			t.Fatal("Codex must verify credentials without an expiry")
		}
	}
}

func TestWorkerActivity(t *testing.T) {
	const input = `{"id":1,"result":{"turn":{"id":"t"}}}
{"method":"item/started","params":{"threadId":"thread","turnId":"other","item":{"type":"fileChange","id":"ignored"}}}
{"method":"item/agentMessage/delta","params":{"threadId":"thread","turnId":"t","itemId":"a","delta":"测试"}}
{"method":"item/completed","params":{"threadId":"thread","turnId":"t","item":{"type":"agentMessage","id":"a","text":"测试中"}}}
{"method":"item/started","params":{"threadId":"thread","turnId":"t","item":{"type":"commandExecution","id":"secret-id","command":"/bin/zsh -lc 'go test -token secret'"}}}
{"method":"item/completed","params":{"threadId":"thread","turnId":"t","item":{"type":"commandExecution","id":"secret-id","command":"go test secret","status":"failed","exitCode":1,"aggregatedOutput":"secret"}}}
{"id":22,"method":"item/tool/call","params":{"threadId":"thread","turnId":"t","callId":"secret-call","tool":"collaboration","arguments":{"args":["status"],"stdin":"secret"}}}
{"method":"item/completed","params":{"threadId":"thread","turnId":"t","item":{"type":"agentMessage","id":"b","text":"完成"}}}
{"method":"turn/completed","params":{"threadId":"thread","turn":{"id":"t","status":"completed"}}}`
	var w worker
	var updates []agent.TurnResult
	a := &turnActivity{observe: func() {
		r, ok := w.Activity()
		if !ok {
			t.Fatal("missing snapshot")
		}
		updates = append(updates, r)
	}}
	w.activity.Store(a)
	var out strings.Builder
	s := server{activity: a, in: &out, lines: bufio.NewScanner(strings.NewReader(input))}
	_, r, err := s.run(t.Context(), "thread", "worker", "call", "work", func(context.Context, []string, string, Check) (string, error) { return "secret", nil })
	if err != nil || r.Text != "完成" || len(updates) != 7 {
		t.Fatal(err, r, len(updates))
	}
	if !strings.Contains(out.String(), `"permissions":"worker"`) || strings.Contains(out.String(), `"environments"`) {
		t.Fatal("assignment lost its execution environment", out.String())
	}
	events := a.snapshot().Events
	if len(events) != 4 || updates[0].Events[0].Text != "测试" || events[0].Text != "测试中" || updates[2].Events[1].Tool.Status != "in_progress" || events[1].Tool.Title != "go test" || events[1].Tool.Status != "failed" || events[1].Tool.Output != "退出码 1" || events[2].Tool.Status != "completed" || events[3].Text != "完成" {
		t.Fatal(events)
	}
	if updates[2].Events[1].Tool.Started.IsZero() || !events[1].Tool.Started.IsZero() || events[1].Tool.ElapsedMS <= 0 || events[2].Tool.ElapsedMS <= 0 {
		t.Fatal("missing or still running tool timing")
	}
	b, _ := json.Marshal(updates)
	if strings.Contains(string(b), "secret") {
		t.Fatal("raw tool details leaked")
	}
	a.observe = nil
	for i := range maxActivityEvents {
		a.tool(strconv.Itoa(i), "执行命令", "completed", "")
	}
	if v := a.snapshot(); !v.EventsTruncated || len(v.Events) != maxActivityEvents || v.Events[0].Seq != 5 {
		t.Fatal("unbounded events")
	}
}

// Compare the actual thread/start payload with the pre-refactor declaration.
// A resumed thread retains the tools registered at creation.
func TestMemberToolsRoomTextV1(t *testing.T) {
	want, err := os.ReadFile("testdata/room-text-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	s := server{in: &out, lines: bufio.NewScanner(strings.NewReader(`{"id":1,"result":{"account":{"type":"chatgpt"}}}`))}
	defs := membertools.RoomTextV1()
	f := CheckedRuntime{}.RoomMemberFactory("request", defs, func(context.Context, string, string, string) (string, error) {
		return "", errProof
	}, nil)
	defs[0].Name = "changed"
	if membertools.AllowsRoomTextV1("changed") || membertools.RoomTextV1()[0].Name != "send" {
		t.Fatal("mutating one registration changed the protocol")
	}
	w := worker{factory: f.(factory)}
	// Only account/read needs a response to capture the next request.
	_, _ = w.attach(&s, "receive")
	var req struct {
		Method string
		Params struct{ DynamicTools json.RawMessage }
	}
	_, start, _ := bytes.Cut(out.Bytes(), []byte("\n"))
	if err := json.Unmarshal(start, &req); err != nil || req.Method != "thread/start" {
		t.Fatal("missing thread/start", err, out.String())
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, want); err != nil {
		t.Fatal(err)
	}
	// The frozen business tools must still match room-text/v1 byte for
	// byte. New text threads also register exactly one receive namespace.
	var registered []json.RawMessage
	if err := json.Unmarshal(req.Params.DynamicTools, &registered); err != nil || len(registered) != 4 {
		t.Fatal("unexpected member tool count", err)
	}
	var inbox struct {
		Type, Name string
		Tools      []struct{ Name string }
	}
	if json.Unmarshal(registered[3], &inbox) != nil || inbox.Type != "namespace" || inbox.Name != "teamx_inbox" || len(inbox.Tools) != 2 || inbox.Tools[0].Name != "inbox_list" || inbox.Tools[1].Name != "inbox_read" {
		t.Fatal("invalid Inbox registration")
	}
	business, err := json.Marshal(registered[:3])
	if err != nil || !bytes.Equal(business, compact.Bytes()) {
		t.Fatalf("room-text/v1 registration changed: %s", req.Params.DynamicTools)
	}
	read := CheckedRuntime{}.RoomMemberFactory("request", membertools.RoomReadV1(), w.tool, nil).(factory)
	original := state{RoomTools: true}
	extended := state{RoomTools: true, ToolDigest: read.toolDigest()}
	if w.checkDelivery(original) != nil || read.checkDelivery(extended) != nil || w.checkDelivery(extended) == nil || read.checkDelivery(original) == nil {
		t.Fatal("resumed with different native tools")
	}
	read.tools[3].Schema = "{}"
	if read.checkDelivery(extended) == nil {
		t.Fatal("ignored schema mismatch")
	}
	// A conflicting declaration must fail before any native request.
	for _, name := range []string{"history_read", "collaboration", ""} {
		defs[0].Name = name
		bad := CheckedRuntime{}.RoomMemberFactory("request", defs, w.tool, nil)
		invalid := worker{factory: bad.(factory)}
		out.Reset()
		if _, err := invalid.attach(&s, "receive"); err == nil || out.Len() != 0 {
			t.Fatalf("accepted invalid registration %q", name)
		}
	}
}

func TestMemberToolAdmission(t *testing.T) {
	const input = `{"id":1,"result":{"turn":{"id":"t"}}}
{"id":2,"method":"item/tool/call","params":{"threadId":"thread","turnId":"t","callId":"c","tool":"send","arguments":{"text":"消息"}}}
{"method":"turn/completed","params":{"threadId":"thread","turn":{"id":"t","status":"completed"}}}`
	t.Run("inbox", func(t *testing.T) {
		const command = `{"id":1,"result":{"turn":{"id":"t"}}}
{"method":"item/started","params":{"threadId":"thread","turnId":"t","item":{"type":"commandExecution","id":"cmd"}}}`
		inbox := agent.RoomInbox{Call: func(context.Context, string, string) (agent.PageContent, error) {
			t.Fatal("unexpected side effect during receipt")
			return agent.PageContent{}, nil
		}}
		for trace, want := range map[string]error{input: errProof, command: ErrPending} {
			s := server{in: new(strings.Builder), lines: bufio.NewScanner(strings.NewReader(trace))}
			w := worker{v: state{Thread: "thread"}}
			err := w.receiveInbox(t.Context(), &s, &inbox, &receivedPage{call: "page"})
			if !errors.Is(err, want) || s.inbox != nil {
				t.Fatal("incorrect receipt boundary", err)
			}
		}
	})
	for _, tc := range []struct {
		profile, from, to string
		worker, allowed   bool
	}{
		{"worker", "", "", false, true},
		{"receive", "", "", false, false},
		{"worker", "", "", true, false},
		{"worker", "send", "collaboration", false, false},
		{"worker", `"tool":"send"`, `"namespace":"teamx_inbox","tool":"send"`, false, false},
		{"worker", `"turnId":"t"`, `"turnId":"old"`, false, false},
		{"worker", `"text":"消息"`, `"text":"消息","room":"other"`, false, false},
	} {
		s := server{in: new(strings.Builder), lines: bufio.NewScanner(strings.NewReader(strings.Replace(input, tc.from, tc.to, 1)))}
		called := false
		var cli CLI
		if tc.worker {
			cli = func(context.Context, []string, string, Check) (string, error) {
				t.Fatal("send reached worker")
				return "", nil
			}
		} else {
			s.publish = func(_ context.Context, call, text string) (string, error) {
				if call != "c" || text != "消息" {
					t.Fatal("changed send request")
				}
				called = true
				return "ok", nil
			}
		}
		_, _, err := s.run(t.Context(), "thread", tc.profile, "call", "body", cli)
		if called != tc.allowed || (err == nil) != tc.allowed {
			t.Fatal(tc, called, err)
		}
	}
}

func TestRoomMemberNativeTools(t *testing.T) {
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	w := worker{factory: factory{binary: binary}}
	w.tool = func(context.Context, string, string, string) (string, error) { return "", errProof }
	for _, inbox := range []bool{false, true} {
		w.inbox = inbox
		settings, _, err := w.appServerSettings(t.Context(), t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		var cfg struct{ Features map[string]any }
		if err := toml.Unmarshal([]byte(settings), &cfg); err != nil {
			t.Fatal(err)
		}
		for _, feature := range []string{"shell_tool", "unified_exec", "image_generation", "view_image"} {
			if cfg.Features[feature] != false {
				t.Fatalf("inbox=%v: %s not disabled", inbox, feature)
			}
		}
	}
}

func TestUnifiedDMRegistration(t *testing.T) {
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	runtime := CheckedRuntime{binary: binary}
	tool := func(context.Context, string, string, string) (string, error) { return "", errProof }
	f := runtime.UnifiedDMFactory("request", tool, nil).(factory)
	w := worker{factory: f}
	direct, _, err := w.appServerSettings(t.Context(), t.TempDir())
	if err != nil || !strings.Contains(direct, inboxNamespace) {
		t.Fatal("missing direct namespace", err)
	}
	w.inbox = true
	active, _, err := w.appServerSettings(t.Context(), t.TempDir())
	if err != nil || direct != active {
		t.Fatal("changed registration during active read", err)
	}
	for _, defs := range [][]membertools.Definition{membertools.RoomTextV1(), membertools.RoomMaterialsV1()} {
		old := runtime.RoomMemberFactory("request", defs, tool, nil).(factory)
		saved := state{RoomTools: true, ToolDigest: old.toolDigest()}
		if old.checkDelivery(saved) != nil || f.checkDelivery(saved) == nil {
			t.Fatal("changed legacy tool binding")
		}
	}
}

func TestMemberToolCallbacks(t *testing.T) {
	// The native thread retains its registration on resume. Neither the request
	// nor a global list of known tools may select the activity title.
	const attach = `{"id":1,"result":{"account":{"type":"chatgpt"}}}
{"id":2,"result":{"thread":{"id":"thread"},"model":"` + Model + `","modelProvider":"openai","cwd":".","approvalPolicy":"never","activePermissionProfile":{"id":"receive"},"sandbox":{"type":"readOnly","networkAccess":false}}}
{"id":3,"result":{}}
{"id":4,"result":{"data":[{"name":"apps"},{"name":"plugins"},{"name":"hooks"},{"name":"remote_plugin"}]}}
{"id":5,"result":{"turn":{"id":"t"}}}
`
	for _, id := range []string{"", "thread"} {
		w := worker{v: state{Thread: id, Workspace: ".", Model: "gpt-6.1-terra", Effort: "high"}}
		s := server{in: new(strings.Builder), lines: bufio.NewScanner(strings.NewReader(attach))}
		if _, err := w.attach(&s, "receive"); err == nil || !strings.Contains(err.Error(), "mismatch") {
			t.Fatal("wrong model", err)
		}
		w.v.Model = Model
		w.tools = membertools.RoomTextV1()
		w.tool = func(context.Context, string, string, string) (string, error) { return "", errProof }
		writable := strings.Replace(attach, "readOnly", "workspaceWrite", 1)
		s = server{in: new(strings.Builder), lines: bufio.NewScanner(strings.NewReader(writable))}
		if _, err := w.attach(&s, "worker"); err == nil || !strings.Contains(err.Error(), "mismatch") {
			t.Fatal("accepted writable Room sandbox", err)
		}
	}
	const request = `{"id":6,"method":"item/tool/call","params":{"threadId":"thread","turnId":"t","callId":"c","tool":"send","title":"private","arguments":{"text":"消息","reply_to":1}}}
`
	const done = `{"method":"turn/completed","params":{"threadId":"thread","turn":{"id":"t","status":"completed"}}}`
	replacement := []membertools.Definition{{Name: "example", Description: "Test tool", Schema: `{"type":"object"}`, Title: "测试"}}
	for _, tc := range []struct {
		name, tool, title string
		resume            bool
	}{
		{"send", "send", "发送消息", false},
		{"list", "history_list", "查询历史", true},
		{"read", "history_read", "查询历史", true},
		{"platform", "tools_run", "查询平台", true},
		{"replacement", "example", "测试", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			defs := membertools.RoomTextV1()
			if membertools.IsRead(tc.tool) {
				defs = membertools.RoomReadV1()
			}
			if tc.tool == "example" {
				defs = replacement
			}
			calls := 0
			f := CheckedRuntime{}.RoomMemberFactory("request", defs, func(_ context.Context, call, name, args string) (string, error) {
				calls++
				if call != "c" || name != tc.tool || args != `{"text":"消息","reply_to":1}` {
					t.Fatal("changed native request", call, name, args)
				}
				return "ok", nil
			}, nil)
			w := worker{factory: f.(factory)}
			w.v.Workspace = "."
			w.v.Model = Model
			if tc.resume {
				w.v.Thread = "thread"
			}
			var out strings.Builder
			s := server{in: &out, lines: bufio.NewScanner(strings.NewReader(attach + strings.Replace(request, "send", tc.tool, 1) + done)), activity: new(turnActivity)}
			th, err := w.attach(&s, "worker")
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(out.String(), `"dynamicTools"`) == tc.resume || !tc.resume && !strings.Contains(out.String(), `"name":"`+tc.tool+`"`) {
				t.Fatal("unexpected registration", out.String())
			}
			s.memberTool = w.tool
			_, _, err = s.run(t.Context(), th.ID, "worker", "page", "body", nil)
			if strings.Count(out.String(), `"permissions":"receive"`) != 2 || !strings.Contains(out.String(), `"environments":[]`) {
				t.Fatal("expected read-only thread and turn without local execution", out.String())
			}
			events := s.activity.snapshot().Events
			if err != nil || calls != 1 || !strings.Contains(out.String(), `"success":true`) || len(events) != 1 || events[0].Tool.Title != tc.title || events[0].Tool.Status != "completed" {
				t.Fatal(err, calls, events, out.String())
			}
		})
	}

	for _, tc := range []struct {
		name, profile, input string
		calls                int
	}{
		{"unregistered", "worker", strings.Replace(request, "send", "example", 1), 0},
		{"not selected", "worker", strings.Replace(request, "send", "history_list", 1), 0},
		{"assignment", "worker", strings.Replace(request, "send", "collaboration", 1), 0},
		{"receive", "receive", request, 0},
		{"thread", "worker", strings.Replace(request, `"thread"`, `"other"`, 1), 0},
		{"turn", "worker", strings.Replace(request, `"t"`, `"old"`, 1), 0},
		{"missing call", "worker", strings.Replace(request, `"c"`, `""`, 1), 0},
		{"long call", "worker", strings.Replace(request, `"c"`, `"`+strings.Repeat("x", 257)+`"`, 1), 0},
		{"large arguments", "worker", strings.Replace(request, "消息", strings.Repeat("x", 128<<10), 1), 0},
		{"duplicate call", "worker", request + strings.Replace(request, `"id":6`, `"id":7`, 1), 1},
		{"lost reply", "worker", request, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out strings.Builder
			calls := 0
			s := server{in: &out, lines: bufio.NewScanner(strings.NewReader(`{"id":1,"result":{"turn":{"id":"t"}}}` + "\n" + tc.input + done)), memberTitles: map[string]string{"send": "发送消息"}}
			s.lines.Buffer(nil, 256<<10)
			s.memberTool = func(context.Context, string, string, string) (string, error) {
				calls++
				if tc.name == "lost reply" {
					return "", ErrMemberChannel
				}
				return "ok", nil
			}
			_, _, err := s.run(t.Context(), "thread", tc.profile, "page", "body", nil)
			if err == nil || calls != tc.calls || s.lines.Err() != nil || tc.name == "lost reply" && (!errors.Is(err, ErrMemberChannel) || strings.Contains(out.String(), `"result"`)) {
				t.Fatal(err, calls, out.String())
			}
		})
	}
}

func TestMemberCommandExit(t *testing.T) {
	const started = `{"id":1,"result":{"turn":{"id":"t"}}}
{"method":"item/started","params":{"threadId":"thread","turnId":"t","item":{"type":"commandExecution","id":"a"}}}
`
	const exited = `{"method":"item/completed","params":{"threadId":"thread","turnId":"t","item":{"type":"commandExecution","id":"a","status":"failed","exitCode":1}}}
`
	const completed = `{"method":"turn/completed","params":{"threadId":"thread","turn":{"id":"t","status":"completed"}}}
{"id":2,"result":{}}`
	for _, tc := range []struct {
		name, rest     string
		pending, clean bool
	}{
		{"nonzero exit", exited + completed, false, false},
		{"different command", strings.Replace(exited, `"a"`, `"b"`, 1) + completed, true, true},
		{"missing exit", strings.Replace(exited, `"exitCode":1`, `"exitCode":null`, 1) + completed, true, true},
		{"server lost", "", true, false},
	} {
		for _, mode := range []string{"send", "room"} {
			t.Run(mode+"/"+tc.name, func(t *testing.T) {
				var requests strings.Builder
				s := server{in: &requests, lines: bufio.NewScanner(strings.NewReader(started + tc.rest))}
				if mode == "room" {
					s.memberTool = func(context.Context, string, string, string) (string, error) { return "", errProof }
				} else {
					s.publish = func(context.Context, string, string) (string, error) { return "", errProof }
				}
				_, _, err := s.run(t.Context(), "thread", "worker", "call", "body", nil)
				if errors.Is(err, ErrPending) != tc.pending || !tc.pending && err != nil || strings.Contains(requests.String(), "thread/backgroundTerminals/clean") != tc.clean {
					t.Fatal("unexpected settlement", err, requests.String())
				}
			})
		}
	}
}

func TestWorkSteering(t *testing.T) {
	const start = `{"id":1,"result":{"turn":{"id":"work"}}}
{"id":20,"method":"item/tool/call","params":{"threadId":"thread","turnId":"work","callId":"c","tool":"history_list","arguments":{}}}
`
	const ack = `{"id":2,"result":{"turnId":"work"}}
`
	const done = `{"method":"turn/completed","params":{"threadId":"thread","turn":{"id":"work","status":"completed"}}}
`
	const parallel = `{"id":21,"method":"item/tool/call","params":{"threadId":"thread","turnId":"work","callId":"c2","tool":"send","arguments":{}}}
`
	for _, tc := range []struct {
		name, packets   string
		accepted, fails bool
	}{
		{"accepted", parallel + ack + done, true, false},
		{"completed-first", done + ack, false, false},
		{"rejected", "{\"id\":2,\"error\":{\"code\":-32600}}\n" + done, false, false},
		{"wrong-ack", strings.Replace(ack, "work", "other", 1) + done, false, true},
		{"disconnect-before-ack", "", false, true},
		{"disconnect-after-ack", ack, true, true},
		{"replaced", ack + strings.Replace(done, "thread\"", "replacement\"", 1), true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out strings.Builder
			s := server{in: &out, lines: bufio.NewScanner(strings.NewReader(start + tc.packets)), activity: new(turnActivity), memberTitles: map[string]string{"history_list": "history", "send": "send"}}
			s.memberTool = func(_ context.Context, call, tool, args string) (string, error) {
				if tool != "history_list" {
					t.Fatal("work after reminder", tool)
				}
				return "ok", nil
			}
			s.steer.check = func(context.Context) (*agent.RoomUpdate, error) {
				return &agent.RoomUpdate{Stream: "stream_abc", Through: 42, Page: &agent.RoomPage{Call: "private-call"}}, nil
			}
			_, _, err := s.run(t.Context(), "thread", "worker", "call", "work", nil)
			if (err != nil) != tc.fails || (s.steer.workTurn == "work") != tc.accepted {
				t.Fatal(err, s.steer)
			}
			raw := out.String()
			if strings.Count(raw, "turn/steer") != 1 || !strings.Contains(raw, "#42") || !strings.Contains(raw, "stream_abc") || !strings.Contains(raw, `"expectedTurnId":"work"`) || strings.Count(raw, `"threadId":"thread"`) != 2 || strings.Contains(raw, "private-call") {
				t.Fatal(raw)
			}
		})
	}
}
