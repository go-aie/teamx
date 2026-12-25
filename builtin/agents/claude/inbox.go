package claude

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/inputstream"
	"github.com/go-aie/teamx/internal/membertools"
)

// Run a separate --bare receiver. Once a read starts, the gateway can
// only finish locally. Neither the request nor the local OK proves receipt.
func (s *session) inboxReceiver(p *agent.RoomPage, id string) *session {
	receiver := *s
	receiver.Tools = membertools.InboxTools()
	receiver.localAck = &atomic.Bool{}
	receiver.Authorize = func(ctx context.Context) error {
		_, err := p.Inbox.Call(ctx, "inbox_authorize", "")
		return err
	}
	// MCP handlers are serialized and joined by run before we inspect the result.
	receiver.Call = func(ctx context.Context, native, name, args string) (string, error) {
		if receiver.localAck.Load() {
			// The model may request several streams in a single response.
			// Reject the extra MCP calls locally without cancelling the CLI
			// while it is persisting the first, already handed-off page.
			return "", errors.New(extraRead)
		}
		if name == "inbox_list" {
			list, err := p.Inbox.Call(ctx, name, args)
			if err != nil {
				return "", errors.Join(err, membertools.ErrChannel)
			}
			return list.Body, nil
		}
		q, err := inputstream.DecodeStreamRead([]byte(args))
		if name != "inbox_read" || err != nil || native == "" {
			return "", membertools.ErrChannel
		}
		receiver.localAck.Store(true)
		input, err := p.Inbox.Call(ctx, name, args)
		if err != nil || input.Body == "" {
			return "", errors.Join(err, membertools.ErrChannel)
		}
		s.Pages = append(s.Pages, page{UUID: id, Call: p.Call, Body: digest(input.Body), Read: &nativeRead{ID: native, Args: q}})
		s.More, s.Released, s.History, s.ExitedRequest = input.More, false, "", ""
		if err := s.save(); err != nil {
			return "", errors.Join(err, membertools.ErrChannel)
		}
		return input.Body, nil
	}
	return &receiver
}

func (s *session) receiveInbox(ctx context.Context, p *agent.RoomPage) error {
	id := uuid()
	receiver := s.inboxReceiver(p, id)
	prompt := membertools.InboxPrompt(p.Inbox.Directory)
	if p.Inbox.End != nil {
		prompt = membertools.SelectionPrompt(p.Inbox.Directory)
	}
	var prior []string
	if len(s.Pages) > 0 {
		rows, sum, err := s.history()
		if err != nil || sum != s.History {
			return errProof
		}
		prior, err = s.proof(rows)
		if err != nil {
			return err
		}
	}
	if err := receiver.run(ctx, id, prompt, append(prior, prompt), s.History != ""); err != nil {
		return err
	}
	if len(s.Pages) == len(receiver.Pages) && p.Inbox.End != nil && !receiver.localAck.Load() {
		return p.Inbox.End(ctx)
	}
	if len(s.Pages) != len(receiver.Pages)+1 {
		return errProof
	}
	return nil
}

type nativeRead struct {
	ID   string
	Args inputstream.StreamReadRequest
}

func (b block) resultText() string {
	if b.IsError {
		return ""
	}
	var text string
	if json.Unmarshal(b.Content, &text) == nil {
		return text
	}
	var parts []struct{ Type, Text string }
	if json.Unmarshal(b.Content, &parts) == nil && len(parts) == 1 && parts[0].Type == "text" {
		return parts[0].Text
	}
	return ""
}

// Check the actual tool result in both the durable conversation and the
// resumed upstream request. These two representations use different envelopes.
func (s *session) inboxResults(rows []record, native bool) (map[string]string, error) {
	// Scan once per transcript, including older pages in a resumed session.
	var reads []page
	ids := map[string]bool{}
	for _, p := range s.Pages {
		if p.Read == nil {
			continue
		}
		if p.Read.ID == "" || ids[p.Read.ID] {
			return nil, errProof
		}
		ids[p.Read.ID] = true
		reads = append(reads, p)
	}
	if len(reads) == 0 {
		return nil, nil
	}
	results := make(map[string]string, len(reads))
	var origin string
	var pending bool
	for _, r := range rows {
		if native && r.text() != "" {
			origin = r.UUID
		}
		var blocks []block
		if json.Unmarshal(r.Message.Content, &blocks) != nil {
			continue
		}
		for _, b := range blocks {
			if !(b.Type == "tool_use" && ids[b.ID] || b.Type == "tool_result" && ids[b.ToolID]) {
				continue
			}
			if len(results) == len(reads) {
				return nil, errProof
			}
			p := reads[len(results)]
			if native && origin != p.UUID {
				return nil, errProof
			}
			if !pending {
				q, err := inputstream.DecodeStreamRead(b.Input)
				if b.Type != "tool_use" || b.ID != p.Read.ID || r.Type != "assistant" || native && r.Message.Model != Model || b.Name != "mcp__teamx__inbox_read" || err != nil || q != p.Read.Args {
					return nil, errProof
				}
				pending = true
				continue
			}
			text := b.resultText()
			if b.Type != "tool_result" || b.ToolID != p.Read.ID || r.Type != "user" || text == "" || digest(text) != p.Body {
				return nil, errProof
			}
			results[p.Read.ID] = text
			pending = false
		}
	}
	if len(results) != len(reads) {
		return nil, errProof
	}
	return results, nil
}

const extraRead = "Input page awaiting confirmation. This call did not read any input."

func inboxSibling(use, result record, first bool) bool {
	if use.Type != "assistant" || use.Message.Model != Model || result.Type != "user" || result.ParentUUID != use.UUID {
		return false
	}
	var calls, results []block
	if json.Unmarshal(use.Message.Content, &calls) != nil || len(calls) != 1 || json.Unmarshal(result.Message.Content, &results) != nil || len(results) != 1 {
		return false
	}
	c, r := calls[0], results[0]
	if c.Type != "tool_use" || c.Name != "mcp__teamx__inbox_read" || c.ID == "" || r.Type != "tool_result" || r.ToolID != c.ID || r.IsError == first {
		return false
	}
	if first {
		return r.resultText() != ""
	}
	var text string
	return json.Unmarshal(r.Content, &text) == nil && text == extraRead
}
