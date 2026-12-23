package codex

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/agent"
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
	s := server{activity: a, in: new(strings.Builder), lines: bufio.NewScanner(strings.NewReader(input))}
	_, r, err := s.run(t.Context(), "thread", "worker", "call", "work", func(context.Context, []string, string, Check) (string, error) { return "secret", nil })
	if err != nil || r.Text != "完成" || len(updates) != 7 {
		t.Fatal(err, r, len(updates))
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

func TestMemberToolAdmission(t *testing.T) {
	const input = `{"id":1,"result":{"turn":{"id":"t"}}}
{"id":2,"method":"item/tool/call","params":{"threadId":"thread","turnId":"t","callId":"c","tool":"send","arguments":{"text":"消息"}}}
{"method":"turn/completed","params":{"threadId":"thread","turn":{"id":"t","status":"completed"}}}`
	for _, tc := range []struct {
		profile, from, to string
		worker, allowed   bool
	}{
		{"worker", "", "", false, true},
		{"receive", "", "", false, false},
		{"worker", "", "", true, false},
		{"worker", "send", "collaboration", false, false},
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
