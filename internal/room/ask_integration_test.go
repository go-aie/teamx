//go:build integration || e2e

package room

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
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
			for _, v := range views {
				if v.Result != nil {
					continue
				}
				if len(s.asks.views(snapshot, "other")) != 0 || v.SourceSeq != 1 {
					t.Fatal("wrong recipient")
				}
				return askAnswer{ServiceInfo: s.info, Caller: humanCaller, OperationID: v.OperationID}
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
	a.Secret = "unconfirmed-fixture"
	if answer(a) != http.StatusConflict || <-out != `{"status":"unknown"}` {
		t.Fatal("unconfirmed credential write reported as successful")
	}
	out = run("--credential", "TEST_KEY")
	a = wait(out)
	a.Secret = "fixture-only"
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
	out = run("Topics?", "--options", "one,two,three", "--multiple")
	pick := wait(out)
	pick.Choices = []string{"one", "three"}
	if answer(pick) != 200 || <-out != `{"status":"answered","value":["one","three"]}` {
		t.Fatal("multiple choices lost")
	}
	out = run("Frequency?", "--options", "daily,weekly")
	next := wait(out)
	if next.OperationID == a.OperationID || answer(a) == 200 {
		t.Fatal("previous answer accepted for new request")
	}
	cancel()
	<-out
	want := []string{
		`{"status":"unknown"}`,
		`{"status":"configured"}`,
		`{"status":"answered","value":false}`,
		`{"status":"cancelled"}`,
		`{"status":"answered","value":["one","three"]}`,
		`{"status":"expired"}`,
	}
	deadline := time.Now().Add(time.Second)
	for {
		views := s.asks.views(snapshot, humanCaller.ID)
		if len(views) == len(want) && views[len(views)-1].Result != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("card was not settled after cancellation")
		}
		time.Sleep(time.Millisecond)
	}
	raw, err := os.ReadFile(filepath.Join(s.store.dir, askResultsFile))
	if err != nil || bytes.Contains(raw, []byte("fixture-only")) || bytes.Contains(raw, []byte("unconfirmed-fixture")) || bytes.Contains(raw, []byte("TEST_KEY")) {
		t.Fatal("credential receipt missing or retained private inputs", err)
	}
	var restored askRegistry
	restored.init(s.store.dir)
	views := restored.views(snapshot, humanCaller.ID)
	if len(views) != len(want) || views[0].Question != "Test credential" || views[4].OperationID != pick.OperationID || views[5].OperationID != next.OperationID {
		t.Fatal("missing or misattributed receipts")
	}
	for i, expected := range want {
		got, err := json.Marshal(views[i].Result)
		if err != nil || string(got) != expected || len(views[i].Options) != 0 {
			t.Fatalf("receipt %d: %s, %v", i, got, err)
		}
	}
	cleared := snapshot
	cleared.ClearedThrough, cleared.Messages = snapshot.LatestSeq, nil
	if len(restored.views(snapshot, "other")) != 0 || len(restored.views(cleared, humanCaller.ID)) != 0 {
		t.Fatal("receipt visible outside the original private timeline")
	}
	after, err := s.store.LoadRoom()
	if err != nil || after.LatestSeq != snapshot.LatestSeq {
		t.Fatal("answer appended to chat", err)
	}
}
