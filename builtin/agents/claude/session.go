package claude

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/membertools"
	"github.com/go-aie/teamx/internal/persistence"
)

type Factory struct {
	Runtime
	Request    string
	Updates    agent.CheckRoomUpdate
	Continuing bool // Work was already released before this recovery projection.
	Tools      []membertools.Definition
	Call       membertools.Call
	Authorize  func(context.Context) error
}
type page struct {
	UUID, Call, Body string
	ResumeFrom       string      `json:",omitempty"`
	Read             *nativeRead `json:",omitempty"`
}
type checkpoint struct {
	Binding                      agent.ExecutionBinding
	Workspace, Thread, Account   string
	Version, Model, Instructions string
	History, ExitedRequest       string
	Pages                        []page
	More, Released               bool
	// True only between supplemental handoff and the next work grant.
	PendingUpdate bool `json:",omitempty"`
}
type session struct {
	Factory
	checkpoint
	home, instructions string
	timeout            time.Duration
	localAck           *atomic.Bool
}

func uuid() string {
	var b [16]byte
	rand.Read(b[:])
	b[6] = b[6]&15 | 64
	b[8] = b[8]&63 | 128
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}
func (s *session) save() error {
	return persistence.NewWriter(persistence.DefaultOperations()).Save(filepath.Join(s.home, "claude.json"), s.checkpoint, 4<<20)
}

var errHistoryMissing = errors.New("Claude Code native history missing")

// MissingHistory identifies a failed Open, before any process or work grant.
// It cannot prove delivery. Only a caller holding the original pre-release
// receipt can decide whether the confirmed request can be transferred.
type MissingHistory struct{ Call, Body string }

func (*MissingHistory) Error() string { return errHistoryMissing.Error() }

func (s *session) load() error { return s.loadCheckpoint(false) }

func (s *session) loadCheckpoint(checkReleased bool) error {
	if err := persistence.ReadJSON(filepath.Join(s.home, "claude.json"), &s.checkpoint, 4<<20); err != nil {
		return err
	}
	if len(s.Thread) != 36 || filepath.Base(s.Thread) != s.Thread || s.Version != Version || s.Model != Model {
		return errProof
	}
	if s.PendingUpdate && (!s.Released || s.More || s.ExitedRequest != "" || len(s.Pages) < 2 || s.Pages[len(s.Pages)-1].Read == nil) {
		return errProof
	}
	if len(s.Pages) > 0 || s.History != "" {
		rows, sum, err := s.history()
		if err == errHistoryMissing && checkReleased && s.Released {
			return errHistoryMissing
		}
		if err == errHistoryMissing && len(s.Pages) == 1 && !s.Released && !s.More && len(s.History) == 64 && s.ExitedRequest == "" {
			return &MissingHistory{Call: s.Pages[0].Call, Body: s.Pages[0].Body}
		}
		if err != nil || sum != s.History {
			return errProof
		}
		if len(s.Pages) == 0 {
			return nil
		}
		_, err = s.proof(rows)
		return err
	}
	return nil
}
func MemberExit(dir, request string) (agent.ExecutionBinding, error) {
	s := session{home: dir}
	if s.load() != nil || len(request) != 64 || request != s.ExitedRequest || s.History == "" || len(s.Pages) > 0 && !s.Released && !s.More {
		return agent.ExecutionBinding{}, errProof
	}
	return s.Binding, nil
}

func (f Factory) Open(ctx context.Context, l agent.Launch, resume bool) (agent.Component, error) {
	if err := f.check(); err != nil {
		return nil, err
	}
	if f.Authorize == nil || f.Call == nil || l.Instructions == "" || !filepath.IsAbs(l.StateDir) || l.TurnTimeout <= 0 || len(f.Request) != 64 || len(l.ToolEnv) != 0 || l.Credential != nil || len(l.MCPServers) != 0 {
		return nil, errProof
	}
	workspace, err := filepath.EvalSymlinks(l.Workspace)
	if err != nil {
		return nil, err
	}
	s := &session{Factory: f, home: l.StateDir, instructions: l.Instructions, timeout: l.TurnTimeout}
	definitions, _ := json.Marshal(f.Tools)
	instructions := digest(l.Instructions + "\x00" + string(definitions))
	if resume {
		err := s.load()
		if s.Binding != l.ExecutionBinding || s.Account != f.account || s.Instructions != instructions || workspace != s.Workspace {
			return nil, errProof
		}
		if err != nil {
			if _, ok := err.(*MissingHistory); ok {
				return nil, err
			}
			return nil, errProof
		}
	} else {
		if err = os.Mkdir(l.StateDir, 0700); err != nil {
			return nil, err
		}
		s.checkpoint = checkpoint{Binding: l.ExecutionBinding, Workspace: workspace, Thread: uuid(), Account: f.account, Version: Version, Model: Model, Instructions: instructions}
		if err = s.save(); err != nil {
			return nil, err
		}
	}
	return s, ctx.Err()
}
func (*session) SupportsImages() bool        { return false }
func (*session) Close(context.Context) error { return nil }
func (*session) RunPrompt(context.Context, []agent.ContentBlock) (agent.TurnResult, error) {
	return agent.TurnResult{}, errProof
}

func (s *session) RunPage(ctx context.Context, prompt []agent.ContentBlock, p *agent.RoomPage) (agent.TurnResult, error) {
	var result agent.TurnResult
	if p == nil || p.Read == nil || p.Confirm == nil || p.Call == "" {
		return result, errProof
	}
	var work strings.Builder
	work.WriteString("Host confirmed input. Work is now enabled.\n")
	for _, b := range prompt {
		if b.Type != "text" {
			return result, errProof
		}
		work.WriteString(b.Text + "\n")
	}
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	var last page
	if n := len(s.Pages); n != 0 {
		last = s.Pages[n-1]
	}
	if prev := p.Previous; prev != nil && (s.More || last.Call != prev.Call || last.Body != prev.BodySHA256 || last.Call == p.Call) {
		return result, errProof
	}
	if s.PendingUpdate && !s.Continuing {
		return result, errProof
	}
	var bodies []string
	var err error
	for {
		if p.Call != last.Call {
			if last.Call != "" && !s.More && !s.Released && p.Previous == nil && bodies == nil {
				return result, errProof
			}
			if p.Inbox != nil && !p.Inbox.Advance {
				if p.Inbox.Directory == "" || p.Inbox.Call == nil {
					return result, errProof
				}
				before := len(s.Pages)
				if err := s.receiveInbox(ctx, p, nil); err != nil {
					return result, err
				}
				if len(s.Pages) == before {
					rows, sum, err := s.history()
					if err != nil {
						return result, err
					}
					s.History = sum
					if bodies == nil {
						// Notification-only wake, no formal input and no work.
						s.ExitedRequest = s.Request
						result.StopReason = "end_turn"
						return result, s.save()
					}
					if _, err = s.proof(rows); err != nil {
						return result, err
					}
					s.More = false
					break
				}
			} else {
				input, err := p.Read(ctx)
				if err != nil {
					return result, err
				}
				if input.Body == "" {
					return result, errProof
				}
				// Bind the Call before touching the CLI. A missing native record can
				// never be replaced by a second delivery or by the local acknowledgement.
				resume := s.History != ""
				last = page{UUID: uuid(), Call: p.Call, Body: digest(input.Body)}
				if s.Continuing && resume {
					if p.Previous == nil || !s.Released || s.ExitedRequest != "" {
						return result, errProof
					}
					rows, sum, err := s.history()
					if err != nil || sum != s.History {
						return result, errProof
					}
					last.ResumeFrom = rows[len(rows)-1].UUID
				}
				s.PendingUpdate = false
				s.Pages = append(s.Pages, last)
				s.More, s.Released, s.ExitedRequest, s.History = input.More, s.Continuing, "", ""
				if err = s.save(); err != nil {
					return result, err
				}
				if err = s.run(ctx, last.UUID, input.Body, nil, resume); err != nil {
					return result, err
				}
			}
		} else if s.Released || (p.Inbox != nil && !p.Inbox.Advance) != (last.Read != nil) || p.Inbox != nil && p.Inbox.Directory != "" {
			return result, errProof
		}
		bodies, err = s.confirm(ctx, p)
		if err != nil {
			return result, err
		}
		if p.Next == nil {
			break
		}
		last = s.Pages[len(s.Pages)-1]
		p = p.Next
		if p.Call == "" || p.Call == last.Call || p.Inbox == nil || p.Inbox.Advance || p.Confirm == nil {
			return result, errProof
		}
	}
	if !s.More {
		if err := s.work(ctx, work.String(), bodies); err != nil {
			return result, err
		}
	}
	s.ExitedRequest = s.Request
	result.StopReason = "end_turn"
	return result, s.save()
}

func (r Runtime) diagnose(ctx context.Context, home string) error {
	f := Factory{Runtime: r, Request: digest(rand.Text()), Authorize: func(ctx context.Context) error { return ctx.Err() }, Call: func(context.Context, string, string, string) (string, error) { return "", errProof }}
	l := agent.Launch{StateDir: filepath.Join(home, "session"), Workspace: home, Instructions: "Answer privately with OK.", TurnTimeout: time.Minute}
	component, err := f.Open(ctx, l, false)
	if err != nil {
		return err
	}
	s := component.(*session)
	// As in production, a tool-free local process receives the synthetic
	// message. The real model is contacted only by a fresh --resume process.
	_, err = s.RunPage(ctx, nil, &agent.RoomPage{Call: rand.Text(), Read: func(context.Context) (agent.PageContent, error) { return agent.PageContent{Body: "Reply OK."}, nil }, Confirm: func(context.Context, string, string) error { return nil }})
	return err
}

// InterruptedPage is independent of the pre-release MissingHistory path.
func (s *session) InterruptedPage() (agent.ClosedPage, bool) {
	saved := session{home: s.home}
	if saved.load() != nil || saved.Binding != s.Binding || !saved.Released || saved.More || saved.ExitedRequest != "" || len(saved.Pages) == 0 {
		return agent.ClosedPage{}, false
	}
	last := saved.Pages[len(saved.Pages)-1]
	return agent.ClosedPage{Call: last.Call, BodySHA256: last.Body}, saved.PendingUpdate
}

// CheckReleased rechecks the original account, checkpoint and native history
// before the Worker replaces its exit receipt. Only exact absence is missing.
func (f Factory) CheckReleased(dir, workspace string, b agent.ExecutionBinding, call, body string, supplemental bool) (bool, error) {
	if err := f.check(); err != nil {
		return false, err
	}
	path, err := filepath.EvalSymlinks(workspace)
	s := session{home: dir}
	loadErr := s.loadCheckpoint(true)
	if err != nil || loadErr != nil && loadErr != errHistoryMissing ||
		s.Binding != b || s.Workspace != path || s.Account != f.account || !s.Released || s.More || s.ExitedRequest != "" || len(s.Pages) == 0 || len(s.History) != 64 {
		return false, errProof
	}
	last := s.Pages[len(s.Pages)-1]
	if last.Call != call || last.Body != body || s.PendingUpdate != supplemental {
		return false, errProof
	}
	return loadErr == errHistoryMissing, nil
}
