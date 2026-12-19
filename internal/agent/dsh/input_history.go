package dsh

import (
	"bufio"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/klauspost/compress/zstd"
)

// SavedToolResult is evidence from a closed Session, never a resume grant.
type SavedToolResult struct {
	Prompt, CallID, Name, Arguments, Text string
}

// LastSingleToolResult intentionally accepts only an unambiguous v4 turn.
// The bridge's random HTTP call ID is not a DSH tool ID. The caller must
// independently bind the prompt, arguments and final body to one saved page.
func LastSingleToolResult(dir string) (SavedToolResult, bool) {
	var out SavedToolResult
	ok := readSessionHistory(dir, func(lines *bufio.Scanner) bool {
		var ok bool
		out, ok = singleToolResult(lines)
		return ok
	})
	return out, ok
}

func readSessionHistory(dir string, inspect func(*bufio.Scanner) bool) bool {
	ref, err := readReference(dir)
	if err != nil || ref.Workspace == "" || !filepath.IsLocal(ref.SessionID) || filepath.Base(ref.SessionID) != ref.SessionID || ref.SessionID == "." {
		return false
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return false
	}
	defer root.Close()
	matches, err := fs.Glob(root.FS(), "home/sessions/*/*/session.v4.jsonl.zstd")
	if err != nil {
		return false
	}
	var path string
	for _, name := range matches {
		if filepath.Base(filepath.Dir(name)) != ref.SessionID {
			continue
		}
		if path != "" {
			return false
		}
		path = filepath.FromSlash(name)
	}
	if path == "" {
		return false
	}
	f, err := root.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > 32<<20 {
		return false
	}
	decoder, err := zstd.NewReader(f, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(64<<20))
	if err != nil {
		return false
	}
	defer decoder.Close()
	limited := &io.LimitedReader{R: decoder, N: 64 << 20}
	lines := bufio.NewScanner(limited)
	lines.Buffer(nil, 4<<20)
	var header struct {
		Type, ID, Cwd string
		Version       int
	}
	if !lines.Scan() || json.Unmarshal(lines.Bytes(), &header) != nil || header.Type != "session" || header.Version != 4 || header.ID != ref.SessionID || header.Cwd != ref.Workspace {
		return false
	}
	return inspect(lines) && lines.Err() == nil && limited.N > 0
}

// LastModelRejection checks only structured provider status in the final
// completed turn. ACP -32603 alone does not identify a model failure.
func LastModelRejection(dir string) (string, bool) {
	var prompt string
	ok := readSessionHistory(dir, func(lines *bufio.Scanner) bool {
		turn, rejected := 0, false
		for seq := 0; lines.Scan(); seq++ {
			var event struct {
				Type string
				Seq  *int
				Data json.RawMessage
			}
			if json.Unmarshal(lines.Bytes(), &event) != nil || event.Seq == nil || *event.Seq != seq {
				return false
			}
			switch event.Type {
			case "turn/start", "turn/end":
				var data struct {
					Turn   int
					Reason struct {
						Kind  string
						Error struct{ Status int }
					}
				}
				if json.Unmarshal(event.Data, &data) != nil || data.Turn <= 0 {
					return false
				}
				if event.Type == "turn/start" {
					turn, rejected, prompt = data.Turn, false, ""
					continue
				}
				status := data.Reason.Error.Status
				rejected = turn == data.Turn && data.Reason.Kind == "error" &&
					(status == 401 || status == 403 || status == 404 || status == 429 || status >= 500 && status < 600)
				turn = 0
			case "user/message":
				if turn != 0 && prompt == "" {
					var message struct {
						Role    string
						Content []struct{ Type, Text string }
					}
					if json.Unmarshal(event.Data, &message) != nil || message.Role != "user" || len(message.Content) == 0 || message.Content[0].Type != "text" || message.Content[0].Text == "" {
						return false
					}
					prompt = message.Content[0].Text
				}
			case "tool/call", "tool/result":
				// Never infer safe replay of a tool from a later model failure.
				turn, rejected = 0, false
			}
		}
		return rejected && prompt != ""
	})
	return prompt, ok
}

func singleToolResult(lines *bufio.Scanner) (SavedToolResult, bool) {
	var out SavedToolResult
	var turn, step int
	var valid, ended bool
	type block struct{ Type, Text string }
	for seq := 0; lines.Scan(); seq++ {
		var event struct {
			Type string
			Seq  *int
			Data json.RawMessage
		}
		if json.Unmarshal(lines.Bytes(), &event) != nil || event.Seq == nil || *event.Seq != seq {
			return out, false
		}
		switch event.Type {
		case "turn/start", "turn/end", "user/message", "tool/call", "tool/result":
		default:
			continue
		}
		var d struct {
			Turn, Step                    int
			Role, CallID, Name, Arguments string
			Content                       []block
			Message                       struct {
				Role, ToolCallID string
				IsError          *bool
				Content          []block
			}
		}
		if json.Unmarshal(event.Data, &d) != nil {
			return out, false
		}
		if event.Type == "turn/start" {
			out = SavedToolResult{}
			turn, valid, ended = d.Turn, d.Turn > 0, false
			continue
		}
		if !valid || ended {
			valid = false
			continue
		}
		switch event.Type {
		case "user/message":
			valid = out.Prompt == "" && d.Role == "user" && len(d.Content) > 0 && d.Content[0].Type == "text"
			if valid {
				out.Prompt = d.Content[0].Text
			}
		case "tool/call":
			valid = d.Turn == turn && d.Step > 0 && out.Prompt != "" && out.CallID == "" && d.CallID != ""
			out.CallID, out.Name, out.Arguments, step = d.CallID, d.Name, d.Arguments, d.Step
		case "tool/result":
			m := d.Message
			valid = d.Turn == turn && d.Step == step && out.CallID != "" && m.ToolCallID == out.CallID && out.Text == "" && m.Role == "tool" && m.IsError != nil && !*m.IsError && len(m.Content) == 1 && m.Content[0].Type == "text" && m.Content[0].Text != ""
			if valid {
				out.Text = m.Content[0].Text
			}
		case "turn/end":
			valid = d.Turn == turn && out.Text != ""
			ended = true
		}
	}
	return out, valid && ended
}
