package codex

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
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
