// Package codex implements the local app-server worker.
package codex

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/membertools"
)

type object = map[string]any
type server struct {
	steer        steering
	inbox        func(toolRequest) (string, error)
	memberTitles map[string]string
	memberTool   MemberTool
	loginDigest  [sha256.Size]byte
	observeTurn  func(packet, string, string)
	publish      func(context.Context, string, string) (string, error)
	activity     *turnActivity
	in           io.Writer
	lines        *bufio.Scanner
	seq          int
	lastMethod   string
}
type packet struct {
	ID                    json.RawMessage
	Method                string
	Params, Result, Error json.RawMessage
}

// ErrServerLost means the control stream broke before a terminal response.
// The app server's children may still have access to the old workspace.
var ErrServerLost = errors.New("Codex app server connection lost")

func (s *server) send(msg object) error {
	if err := json.NewEncoder(s.in).Encode(msg); err != nil {
		return errors.Join(ErrServerLost, err)
	}
	return nil
}
func (s *server) next() (packet, error) {
	var m packet
	if !s.lines.Scan() {
		return m, errors.Join(ErrServerLost, io.ErrUnexpectedEOF, s.lines.Err())
	}
	return m, json.Unmarshal(s.lines.Bytes(), &m)
}

var errModelConnection = errors.New("Codex model connection failed")
var errRoutingTimeout = errors.New("Codex account/read failed (RPC code -32603): workspace routing discovery timed out")

func (s *server) call(method string, params object, dst any) error {
	s.lastMethod = method
	s.seq++
	if err := s.send(object{"id": s.seq, "method": method, "params": params}); err != nil {
		return err
	}
	for {
		m, err := s.next()
		if err != nil {
			return fmt.Errorf("Codex %s response: %w", method, err)
		}
		if m.ID == nil {
			continue
		}
		if m.Method != "" {
			return fmt.Errorf("Codex sent an unexpected server request during %s", method)
		}
		if string(m.ID) != strconv.Itoa(s.seq) {
			return fmt.Errorf("Codex response ID mismatch during %s", method)
		}
		if m.Error != nil {
			// Server messages and data can contain private account or workspace details.
			var rpc struct {
				Code    *int
				Message string
			}
			if json.Unmarshal(m.Error, &rpc) != nil || rpc.Code == nil {
				return fmt.Errorf("Codex returned an invalid RPC error for %s", method)
			}
			if method == "account/read" && m.Result == nil && *rpc.Code == -32603 {
				switch rpc.Message {
				case "workspace routing discovery timed out":
					return errRoutingTimeout
				case "workspace routing discovery unauthorized (401)":
					return fmt.Errorf("Codex 账号认证失败（401），%w", ErrLogin)
				}
			}
			return fmt.Errorf("Codex rejected %s (RPC code %d)", method, *rpc.Code)
		}
		return json.Unmarshal(m.Result, dst)
	}
}

type thread struct {
	ID    string
	Turns []struct {
		ID    string
		Items []struct {
			Type, ClientID string
			Content        []struct{ Type, Text string }
		}
	}
}

func (t thread) verify(id, turn, call, body string) error {
	actual, err := t.receipt(id, turn, call)
	if err != nil || actual != body {
		return errProof
	}
	return nil
}

func (t thread) receipt(id, turn, call string) (string, error) {
	if id == "" || turn == "" || call == "" || t.ID != id || len(t.Turns) == 0 {
		return "", errProof
	}
	last := t.Turns[len(t.Turns)-1]
	if last.ID != turn {
		return "", errProof
	}
	var body string
	count := 0
	for _, v := range last.Items {
		if v.Type != "userMessage" {
			continue
		}
		count++
		if v.ClientID != call || len(v.Content) != 1 || v.Content[0].Type != "text" {
			return "", errProof
		}
		body = v.Content[0].Text
	}
	if count != 1 {
		return "", errProof
	}
	return body, nil
}

var errProof = errors.New("Codex durable input record missing or mismatched")

type Check func([]string) (string, int, error)
type CLI func(context.Context, []string, string, Check) (string, error)
type itemEvent struct {
	ThreadID, TurnID, ItemID, Delta string
	Item                            struct {
		ID, Type, Text, Status, Command string
		ExitCode                        *int
		DurationMS                      int64
	}
}

type toolRequest struct {
	ThreadID, TurnID, Tool, CallID, Namespace string
	Arguments                                 json.RawMessage
}

func (s *server) run(ctx context.Context, id, phase, call, body string, cli CLI) (turn string, r agent.TurnResult, err error) {
	var start struct{ Turn struct{ ID string } }
	params := object{"threadId": id, "clientUserMessageId": call, "permissions": phase, "input": []object{{"type": "text", "text": body}}}
	// The phase gates callbacks. Both Room phases run without local execution.
	if s.inbox != nil && phase != "receive" || s.memberTool != nil && phase != "worker" {
		return "", r, errProof
	}
	if s.inbox != nil || s.memberTool != nil {
		if cli != nil || s.publish != nil {
			return "", r, errProof
		}
		params["permissions"] = "receive"
		params["environments"] = []object{}
	}
	err = s.call("turn/start", params, &start)
	turn = start.Turn.ID
	if err != nil || turn == "" {
		return "", r, errors.Join(err, errProof)
	}
	// A member shell can run in its own process group beyond turn/completed.
	// Track native commands independently of the bounded activity snapshot.
	member := s.publish != nil || s.memberTool != nil
	commands := make(map[string]bool)
	defer func() {
		if len(commands) == 0 {
			return
		}
		// Cleaning terminals is best effort. Even an empty list does not
		// establish the exit of every process started by the command.
		if r.StopReason == "end_turn" && ctx.Err() == nil {
			err = errors.Join(err, s.call("thread/backgroundTerminals/clean", object{"threadId": id}, &object{}))
		}
		err = errors.Join(err, ErrPending)
	}()
	seen := map[string]bool{}
	for {
		m, err := s.next()
		if err != nil {
			return turn, r, err
		}
		if s.observeTurn != nil {
			s.observeTurn(m, id, turn)
		}
		if m.ID != nil && m.Method == "" {
			if err := s.steer.response(m, turn); err != nil {
				return turn, r, err
			}
			continue
		}
		if m.ID != nil {
			var q toolRequest
			if phase != "worker" && s.inbox == nil || m.Method != "item/tool/call" || json.Unmarshal(m.Params, &q) != nil || q.ThreadID != id || q.TurnID != turn || q.CallID == "" || seen[q.CallID] {
				return turn, r, errors.New("unauthorized Codex tool request")
			}
			seen[q.CallID] = true
			if s.steer.update != nil {
				// Even a parallel request issued before the reminder must
				// not run while the new input is being received.
				if err = s.send(object{"id": m.ID, "result": object{"success": false, "contentItems": []object{{"type": "inputText", "text": "Work paused. End this step privately for host input delivery."}}}}); err != nil {
					return turn, r, err
				}
				continue
			}
			if s.inbox != nil {
				text, e := s.inbox(q)
				if e != nil {
					return turn, r, e
				}
				if err = s.send(object{"id": m.ID, "result": object{"success": true, "contentItems": []object{{"type": "inputText", "text": text}}}}); err != nil {
					return turn, r, err
				}
				continue
			}
			if q.Namespace == inboxNamespace {
				return turn, r, errProof
			}
			var title, text string
			var e error
			switch {
			case s.memberTool != nil && cli == nil:
				title = s.memberTitles[q.Tool]
				if title == "" {
					return turn, r, errors.New("unauthorized member tool")
				}
				if len(q.Arguments) > 128<<10 && membertools.IsRead(q.Tool) && len(q.CallID) <= 256 {
					e = errors.New("Request exceeds 128 KiB. No read performed. Narrow the request.")
					break
				}
				if len(q.Arguments) > 128<<10 || len(q.CallID) > 256 {
					return turn, r, errProof
				}
				s.activity.tool(q.CallID, title, "in_progress", "")
				text, e = s.memberTool(ctx, q.CallID, q.Tool, string(q.Arguments))
				if errors.Is(e, ErrMemberChannel) {
					return turn, r, e
				}
				if q.Tool != membertools.Send || e != nil {
					if err := s.checkUpdate(ctx, id, turn); err != nil {
						return turn, r, err
					}
				}
			case s.publish != nil && cli == nil && q.Tool == membertools.Send:
				var args map[string]string
				if json.Unmarshal(q.Arguments, &args) != nil {
					return turn, r, errors.New("invalid send arguments")
				}
				body := args["text"]
				if len(args) != 1 || len(body) == 0 || len(body) > 16<<10 {
					return turn, r, errors.New("invalid send request")
				}
				title = membertools.SendTitle
				s.activity.tool(q.CallID, title, "in_progress", "")
				text, e = s.publish(ctx, q.CallID, body)
			case !member && cli != nil && q.Tool == "collaboration":
				var args struct {
					Args  []string
					Stdin string
				}
				if json.Unmarshal(q.Arguments, &args) != nil {
					return turn, r, errors.New("invalid collaboration arguments")
				}
				title = collaborationTitle(args.Args)
				s.activity.tool(q.CallID, title, "in_progress", "")
				text, e = cli(ctx, args.Args, args.Stdin, func(args []string) (string, int, error) {
					var out struct {
						Stdout, Stderr string
						ExitCode       *int
					}
					if err := s.call("command/exec", object{"command": args, "permissionProfile": "worker", "outputBytesCap": 32768, "timeoutMs": 120000}, &out); err != nil {
						return "", -1, err
					}
					if out.ExitCode == nil {
						return "", -1, errors.New("missing check result")
					}
					return out.Stdout + out.Stderr, *out.ExitCode, nil
				})
			default:
				return turn, r, errors.New("unauthorized Codex tool request")
			}
			if e != nil {
				text += "\n" + e.Error()
			}
			if len(text) > 128<<10 {
				text = "Result exceeds limit. Check status before retrying any write."
				e = errProof
			}
			status := "completed"
			if e != nil {
				status = "failed"
			}
			s.activity.tool(q.CallID, title, status, "")
			if err = s.send(object{"id": m.ID, "result": object{"success": e == nil, "contentItems": []object{{"type": "inputText", "text": text}}}}); err != nil {
				return turn, r, err
			}
			continue
		}
		switch m.Method {
		case "item/started", "item/completed", "item/agentMessage/delta":
			var v itemEvent
			if json.Unmarshal(m.Params, &v) != nil {
				if member && m.Method != "item/agentMessage/delta" {
					return turn, r, ErrPending
				}
				continue
			}
			if v.ThreadID != id || v.TurnID != turn {
				continue
			}
			if s.inbox != nil && v.Item.Type == "commandExecution" {
				return turn, r, ErrPending
			}
			if member && v.Item.Type == "commandExecution" {
				if v.Item.ID == "" {
					return turn, r, ErrPending
				}
				if m.Method == "item/completed" && (v.Item.ExitCode != nil || v.Item.Status == "declined") {
					delete(commands, v.Item.ID)
				} else {
					commands[v.Item.ID] = true
				}
			}
			s.activity.item(m.Method, v, &r)
		case "turn/completed":
			var v struct {
				ThreadID string
				Turn     struct {
					ID, Status string
					Error      struct{ CodexErrorInfo json.RawMessage }
				}
			}
			if json.Unmarshal(m.Params, &v) != nil || v.ThreadID != id || v.Turn.ID != turn {
				return turn, r, errors.New("Codex turn failed or interrupted")
			}
			if v.Turn.Status == "failed" && networkFailure(v.Turn.Error.CodexErrorInfo) {
				return turn, r, errModelConnection
			}
			if v.Turn.Status != "completed" {
				return turn, r, errors.New("Codex turn failed or interrupted")
			}
			r.StopReason = "end_turn"
			return turn, r, nil
		}
	}
}

// Read only structured transport errors. Never forward upstream messages or
// retry authentication, quota or permission failures based on their wording.
func networkFailure(raw json.RawMessage) bool {
	var info map[string]*struct{ HTTPStatusCode int }
	if json.Unmarshal(raw, &info) != nil || len(info) != 1 {
		return false
	}
	for kind, detail := range info {
		if detail == nil {
			return false
		}
		switch kind {
		case "httpConnectionFailed", "responseStreamConnectionFailed", "responseStreamDisconnected", "responseTooManyFailedAttempts":
			code := detail.HTTPStatusCode
			return code == 0 || code == 408 || code == 502 || code == 503 || code == 504
		}
	}
	return false
}
