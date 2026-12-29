//go:build integration || e2e

package room

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/agent/dsh"
)

type testAskCredentials struct{ configured bool }

func (c *testAskCredentials) Credential(ctx context.Context, ref, value string) (agent.CredentialInfo, error) {
	if ref != "TEST_KEY" || value != "" && value != "fixture-only" {
		return agent.CredentialInfo{}, ErrIdentity
	}
	if value != "" {
		c.configured = true
	}
	return agent.CredentialInfo{Label: "Test credential", Configured: c.configured}, nil
}

func TestAskLocalTurnUsesComponentCredentials(t *testing.T) {
	provider := &testAskCredentials{}
	state := historyRoom(1, "Generate a briefing")
	state.IsDirect = true
	f := continuationSchedulerState(t, state, func(f *continuationSchedulerFixture, _ *MemberAgent, b *dshBackend) {
		b.open = func(ctx context.Context, opts dsh.Options) (dshComponent, error) {
			component, err := f.openComponent(ctx, opts)
			return struct {
				dshComponent
				agent.CredentialProvider
			}{component, provider}, err
		}
	})
	input := f.attempt(t).input
	if input.credentials == nil {
		t.Fatal("local input binding lost the component credential provider")
	}
	if info, err := input.credentials.Credential(t.Context(), "TEST_KEY", "fixture-only"); err != nil || !info.Configured || !provider.configured {
		t.Fatal("credential did not reach the component", err)
	}
	readInputStream(t, input, "read", roomStreamRef(f.id), 1, true)
	f.finish <- nil
	f.settled(t, 1)
}

func TestAskBoundTurnAndPrivateCredential(t *testing.T) {
	t.Setenv("USER", humanCaller.ID)
	s, input, env, _ := calendarAgentFixture(t)
	input.credentials = &testAskCredentials{}
	readInputStream(t, input, "read", roomStreamRef(input.storage.id), 1, true)
	snapshot, err := s.store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	endpoint := env("TEAMX_ENDPOINT")
	answer := func(a any) int {
		b, _ := json.Marshal(a)
		req, err := http.NewRequestWithContext(ctx, "POST", endpoint+"/v1/ask/answer", bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Origin", endpoint)
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		raw, _ := io.ReadAll(res.Body)
		if bytes.Contains(raw, []byte("fixture-only")) {
			t.Fatal("credential leaked")
		}
		return res.StatusCode
	}
	run := func(args ...string) <-chan string {
		out := make(chan string, 1)
		go func() {
			var b bytes.Buffer
			if e := runCLIWithInput(ctx, append([]string{"ask"}, args...), strings.NewReader(""), &b, io.Discard, env); e != nil {
				out <- e.Error()
				return
			}
			out <- strings.TrimSpace(b.String())
		}()
		return out
	}
	wait := func(out <-chan string) askAnswer {
		t.Helper()
		for {
			views := s.asks.views(snapshot, humanCaller.ID)
			if len(views) == 1 {
				if len(s.asks.views(snapshot, "other")) != 0 || views[0].SourceSeq != 1 {
					t.Fatal("wrong recipient")
				}
				return askAnswer{ServiceInfo: s.info, Caller: humanCaller, OperationID: views[0].OperationID}
			}
			select {
			case early := <-out:
				t.Fatal("no card", early)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case <-time.After(time.Millisecond):
			}
		}
	}
	out := run("--credential", "TEST_KEY")
	a := wait(out)
	if answer(struct {
		askAnswer
		Text string `json:"text"`
	}{a, "fixture-only"}) != http.StatusBadRequest {
		t.Fatal("plain credential accepted")
	}
	a.Secret = "fixture-only"
	a.Caller.ID = "other"
	if answer(a) == 200 {
		t.Fatal("wrong caller")
	}
	a.Caller = humanCaller
	if status := answer(a); status != 200 {
		t.Fatal(status)
	}
	if got := <-out; got != `{"status":"configured"}` {
		t.Fatal("unexpected credential result")
	}
	if answer(a) == 200 {
		t.Fatal("replayed answer")
	}
	if got := <-run("--credential", "TEST_KEY"); got != `{"status":"already_configured"}` {
		t.Fatal(got)
	}
	out = run("--confirm", "Continue?")
	a = wait(out)
	a.Confirm = new(bool)
	if answer(a) != 200 || <-out != `{"status":"answered","value":false}` {
		t.Fatal("negative confirmation lost")
	}
	out = run("Frequency?", "--options", "daily,weekly")
	a = wait(out)
	a.Cancel = true
	if answer(a) != 200 || <-out != `{"status":"cancelled"}` {
		t.Fatal("cancelled choice returned an answer")
	}
	out = run("Frequency?", "--options", "daily,weekly")
	next := wait(out)
	if next.OperationID == a.OperationID || answer(a) == 200 {
		t.Fatal("previous answer accepted for new request")
	}
	cancel()
	<-out
	deadline := time.Now().Add(time.Second)
	for len(s.asks.views(snapshot, humanCaller.ID)) != 0 {
		if time.Now().After(deadline) {
			t.Fatal("card survived cancellation")
		}
		time.Sleep(time.Millisecond)
	}
	after, err := s.store.LoadRoom()
	if err != nil || after.LatestSeq != snapshot.LatestSeq {
		t.Fatal("answer appended to chat", err)
	}
}
