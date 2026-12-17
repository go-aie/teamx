package codex

import (
	"bufio"
	"encoding/json"
	"errors"
	"strings"
	"testing"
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
