//go:build e2e && (darwin || linux)

package testutil

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/inputstream"
)

const Withdrawal = "撤回，不要回复。"

// MemberPageSample preserves the exact Room bytes across native probes. The
// controlled Room executor and the two CLI processes have separate receipts.
type MemberPageSample struct {
	Bodies               []string
	Initial, Stream      string
	Active, RunningInput bool
	// These specific fixtures exposed both native limits. Do not infer a
	// supported input size from the lengths of the examples.
	ExpectLoss bool `json:"-"`
}

func (s MemberPageSample) Update() bool { return s.Initial != "" }

func MemberPageSamples(t *testing.T, run func(*testing.T, MemberPageSample)) {
	t.Helper()
	dir := os.Getenv("TEAMX_PAGE_SAMPLES")
	if dir == "" {
		t.Skip("requires TestMemberPageSamples output")
	}
	for _, name := range []string{"plain", "escaped", "control", "mixed", "batch", "group", "late-withdrawal", "forced-read", "update-plain", "update-escaped"} {
		t.Run(name, func(t *testing.T) {
			source := name
			if name == "forced-read" {
				source = "batch"
			}
			data, err := os.ReadFile(filepath.Join(dir, source+".json"))
			var s MemberPageSample
			if err != nil || json.Unmarshal(data, &s) != nil || strings.Count(strings.Join(s.Bodies, ""), Withdrawal) != 1 || s.Stream == "" {
				t.Fatal("invalid Room sample", err)
			}
			if name == "forced-read" {
				s.Active = true
			}
			s.ExpectLoss = name == "forced-read"
			run(t, s)
		})
	}
}

type MemberOpener interface {
	Open(context.Context, agent.Launch, bool) (agent.Component, error)
}

// Run the real receive and work phases, then reopen the same generation for
// a fresh message. A rejected page cannot be followed by another work turn.
func (s MemberPageSample) Replay(t *testing.T, factory func(agent.CheckRoomUpdate) MemberOpener, rejected error) string {
	t.Helper()
	l := agent.Launch{StateDir: filepath.Join(t.TempDir(), "session"), Workspace: t.TempDir(), Instructions: "Work privately.", TurnTimeout: time.Minute}
	l.ExecutionBinding.Generation, l.ExecutionBinding.MembershipID = "session", "member"
	reads, proofs := 0, 0
	page := func(body string, active, more bool) *agent.RoomPage {
		call := rand.Text()
		read := func(context.Context) (agent.PageContent, error) {
			reads++
			return agent.PageContent{Body: body, More: more}, nil
		}
		p := &agent.RoomPage{Call: call, Read: read, Confirm: func(_ context.Context, id, text string) error {
			if id != call || text != body || proofs+1 != reads {
				return errors.New("wrong native receipt")
			}
			proofs++
			return nil
		}}
		if active {
			p.Read = func(context.Context) (agent.PageContent, error) {
				return agent.PageContent{}, errors.New("unexpected direct read")
			}
			p.Inbox = &agent.RoomInbox{Directory: s.Stream, Call: func(ctx context.Context, name, args string) (agent.PageContent, error) {
				if name == "inbox_authorize" {
					return agent.PageContent{}, nil
				}
				q, err := inputstream.DecodeStreamRead([]byte(args))
				if err != nil || name != "inbox_read" || q.Stream != s.Stream {
					return agent.PageContent{}, errors.New("wrong native read")
				}
				return read(ctx)
			}}
		}
		return p
	}
	target := page(s.Bodies[0], s.Active, len(s.Bodies) > 1)
	first := target
	var check agent.CheckRoomUpdate
	if s.RunningInput {
		check = func(context.Context) (*agent.RoomUpdate, error) { return nil, nil }
	}
	want := 1
	if s.Update() {
		first = page(s.Initial, false, false)
		want++
		check = func(context.Context) (*agent.RoomUpdate, error) {
			if proofs != 1 {
				return nil, errors.New("update before initial receipt")
			}
			return &agent.RoomUpdate{Page: target, Stream: s.Stream, Through: 2}, nil
		}
	}
	for i := 0; i <= len(s.Bodies); i++ {
		resume := i > 0
		if i == len(s.Bodies) {
			first = page(`{"entries":[{"seq":6,"text":"follow-up"}],"remaining_entries":0}`, false, false)
			want++
			check = nil
		} else if resume {
			first = page(s.Bodies[i], s.Active, i+1 < len(s.Bodies))
			want++
		}
		c, err := factory(check).Open(t.Context(), l, resume)
		if err != nil {
			t.Fatal("open", resume, err)
		}
		r, err := c.(agent.PageComponent).RunPage(t.Context(), nil, first)
		if e := c.Close(context.Background()); e != nil {
			t.Fatal(e)
		}
		if rejected != nil {
			if !errors.Is(err, rejected) || proofs != want-1 || reads != want {
				t.Fatal("unexpected receipt on missing body", err, proofs, reads)
			}
			reopened, e := factory(nil).Open(t.Context(), l, true)
			if reopened != nil {
				_ = reopened.Close(context.Background())
			}
			if reopened != nil || !errors.Is(e, rejected) {
				t.Fatal("unexpected resume after missing proof", e)
			}
			break
		}
		if err != nil || r.StopReason != "end_turn" || proofs != want || reads != want {
			t.Fatal("native delivery", resume, err, proofs, reads)
		}
	}
	return l.StateDir
}
