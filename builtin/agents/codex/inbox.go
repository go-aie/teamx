package codex

import (
	"context"
	"encoding/json"
	"io"
	"unicode/utf8"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/inputstream"
	"github.com/go-aie/teamx/internal/membertools"
)

const inboxNamespace = "teamx_inbox"

func (v state) afterWork() bool { return v.Inbox != nil && v.Inbox.WorkTurn != "" }

type inboxReceipt struct {
	// The completed work turn immediately before a supplemental receive.
	WorkTurn         string `json:",omitempty"`
	Turn, NativeCall string
	Args             inputstream.StreamReadRequest
}

func inboxTools() object {
	var tools []object
	for _, d := range membertools.InboxTools() {
		tools = append(tools, object{"type": "function", "name": d.Name, "description": d.Description, "inputSchema": json.RawMessage(d.Schema)})
	}
	return object{"type": "namespace", "name": inboxNamespace, "description": "TeamX formal input", "tools": tools}
}

// Dynamic registrations live for the thread. Only this callback can run
// during receipt, and it is removed before the worker callback is installed.
func (w *worker) receiveInbox(ctx context.Context, s *server, inbox *agent.RoomInbox, input *receivedPage) error {
	s.activity = &turnActivity{}
	s.inbox = func(q toolRequest) (string, error) {
		if input.Body != "" || q.Namespace != inboxNamespace || len(q.Arguments) > 128<<10 || len(q.CallID) > 256 {
			return "", errProof
		}
		if err := w.checkServer(ctx, s); err != nil {
			return "", err
		}
		if q.Tool == "inbox_list" {
			v, err := inbox.Call(ctx, q.Tool, string(q.Arguments))
			return v.Body, err
		}
		args, err := inputstream.DecodeStreamRead(q.Arguments)
		if q.Tool != "inbox_read" || err != nil {
			return "", errProof
		}
		input.PageContent, err = inbox.Call(ctx, q.Tool, string(q.Arguments))
		if err != nil {
			return "", err
		}
		if input.Body == "" {
			return "", errProof
		}
		read := &inboxReceipt{WorkTurn: input.workTurn, Turn: q.TurnID, NativeCall: q.CallID, Args: args}
		if err = w.bindPage(input.call, input.PageContent, read); err != nil {
			return "", err
		}
		return input.Body, nil
	}
	defer func() { s.inbox = nil }()
	prompt := membertools.InboxPrompt(inbox.Directory)
	if inbox.End != nil {
		prompt = membertools.SelectionPrompt(inbox.Directory)
	}
	turn, _, err := s.run(ctx, w.v.Thread, "receive", input.call, prompt, nil)
	if err != nil {
		return err
	}
	if input.Body == "" && (inbox.End != nil || input.workTurn != "") {
		input.skipped, input.turn = true, turn
		return nil
	}
	if input.Body == "" || w.v.Inbox == nil || turn != w.v.Inbox.Turn {
		return errProof
	}
	return nil
}

// Match the persisted tool output in the completed receive turn. Codex
// may separately truncate that output when building a model request.
// The same native ID elsewhere or any later work before release is fatal.
func (r inboxReceipt) body(src io.Reader, thread, version string, audit bool) (string, error) {
	if thread == "" || version == "" || r.Turn == "" || r.NativeCall == "" || r.Args.Stream == "" {
		return "", errProof
	}
	lines := rolloutLines(src)
	var body, preceding, completed string
	header, started, called, complete := false, false, false, false
	for lines.Scan() {
		var row struct {
			Type    string
			Payload struct {
				ID, Type, Name, Namespace, Arguments string
				Version                              string `json:"cli_version"`
				Turn                                 string `json:"turn_id"`
				Call                                 string `json:"call_id"`
				Meta                                 struct {
					Turn string `json:"turn_id"`
				} `json:"internal_chat_message_metadata_passthrough"`
				Output json.RawMessage
			}
		}
		if !utf8.Valid(lines.Bytes()) || json.Unmarshal(lines.Bytes(), &row) != nil {
			return "", errProof
		}
		p := row.Payload
		if !header {
			if row.Type != "session_meta" || p.ID != thread || p.Version != version {
				return "", errProof
			}
			header = true
			continue
		}
		switch row.Type {
		case "event_msg":
			switch p.Type {
			case "":
				return "", errProof
			case "task_started":
				if started && (!complete || !audit || p.Turn == r.Turn) {
					return "", errProof
				}
				if p.Turn == r.Turn {
					if r.WorkTurn != "" && (preceding != r.WorkTurn || completed != r.WorkTurn || r.WorkTurn == r.Turn) {
						return "", errProof
					}
					started = true
				}
				preceding, completed = p.Turn, ""
			case "task_complete":
				completed = p.Turn
				if started && !complete {
					if p.Turn != r.Turn || body == "" {
						return "", errProof
					}
					complete = true
				} else if p.Turn == r.Turn {
					return "", errProof
				}
			case "thread_rolled_back", "context_compacted", "turn_aborted":
				return "", errProof
			}
		case "response_item":
			if p.Type == "" || p.Type == "compaction" || complete && !audit {
				return "", errProof
			}
			if p.Call != r.NativeCall {
				if started && !complete {
					switch p.Type {
					case "custom_tool_call", "custom_tool_call_output":
						return "", errProof
					case "function_call", "function_call_output":
						// Directory calls may precede the read. No other
						// tool can run once the page has been requested.
						if called || p.Meta.Turn != r.Turn || p.Type == "function_call" && (p.Namespace != inboxNamespace || p.Name != "inbox_list") {
							return "", errProof
						}
					}
				}
				continue
			}
			if !started || complete || p.Meta.Turn != r.Turn {
				return "", errProof
			}
			switch p.Type {
			case "function_call":
				args, err := inputstream.DecodeStreamRead([]byte(p.Arguments))
				if called || p.Namespace != inboxNamespace || p.Name != "inbox_read" || err != nil || args != r.Args {
					return "", errProof
				}
				called = true
			case "function_call_output":
				if !called || body != "" {
					return "", errProof
				}
				var parts []struct{ Type, Text string }
				if json.Unmarshal(p.Output, &body) != nil {
					if json.Unmarshal(p.Output, &parts) != nil || len(parts) != 1 || parts[0].Type != "input_text" {
						return "", errProof
					}
					body = parts[0].Text
				}
				if body == "" {
					return "", errProof
				}
			default:
				return "", errProof
			}
		case "world_state", "turn_context", "token_usage_record":
		default:
			return "", errProof
		}
	}
	if lines.Err() != nil || !complete {
		return "", errProof
	}
	return body, nil
}

// The final receive is the only additional turn allowed after the last
// strict receipt. An audit of earlier bodies alone cannot establish this.
func (w *worker) checkSelectionEnd(turn string, afterPage bool) error {
	_, err := w.inspectRollout(func(src io.Reader) (string, error) {
		return "", w.v.selectionEnd(src, turn, afterPage)
	})
	return err
}

func (v state) selectionEnd(src io.Reader, turn string, afterPage bool) error {
	if turn == "" {
		return errProof
	}
	lines := rolloutLines(src)
	header, anchored, started, done := false, false, false, false
	declarations := false
	for lines.Scan() {
		var row struct {
			Type    string
			Payload struct {
				ID, Type, Name, Namespace, Role string
				Version                         string `json:"cli_version"`
				Turn                            string `json:"turn_id"`
			}
		}
		if !utf8.Valid(lines.Bytes()) || json.Unmarshal(lines.Bytes(), &row) != nil {
			return errProof
		}
		p := row.Payload
		if !header {
			if row.Type != "session_meta" || p.ID != v.Thread || p.Version != v.Version {
				return errProof
			}
			header = true
			continue
		}
		if !anchored {
			if afterPage {
				if v.Inbox != nil {
					anchored = row.Type == "event_msg" && p.Type == "task_complete" && p.Turn == v.Inbox.Turn
				} else {
					anchored = row.Type == "response_item" && p.Type == "message" && p.ID == v.Call
				}
				continue
			}
			if row.Type != "event_msg" || p.Type != "task_started" || p.Turn != turn {
				continue
			}
			anchored = true
		}
		if row.Type == "event_msg" && p.Type == "thread_settings_applied" {
			continue
		}
		if done {
			return errProof
		}
		if !started {
			if row.Type != "event_msg" || p.Type != "task_started" || p.Turn != turn {
				return errProof
			}
			started = true
			continue
		}
		switch row.Type {
		case "event_msg":
			switch p.Type {
			case "task_complete":
				if p.Turn != turn {
					return errProof
				}
				done = true
			case "item_completed", "token_count", "agent_message", "user_message", "agent_reasoning":
			default:
				return errProof
			}
		case "response_item":
			switch p.Type {
			case "additional_tools":
				// A new thread can decline its very first notification.
				// The developer tool declarations are not invocations.
				if afterPage || declarations || p.Role != "developer" {
					return errProof
				}
				declarations = true
			case "function_call":
				if p.Namespace != inboxNamespace || p.Name != "inbox_list" {
					return errProof
				}
			case "message", "reasoning", "configuration_update", "function_call_output":
			default:
				return errProof
			}
		case "turn_context", "world_state", "token_usage_record":
		default:
			return errProof
		}
	}
	if lines.Err() != nil || !done {
		return errProof
	}
	return nil
}
