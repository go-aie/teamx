package claude

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
)

type record struct {
	Type, SessionID, UUID, Version, Cwd, ParentUUID string
	IsSidechain                                     bool
	Message                                         struct {
		Role, Model string
		Content     json.RawMessage
	}
}
type block struct {
	Type, ID, Name, Text string
	ToolID               string `json:"tool_use_id"`
	Input                json.RawMessage
}

func (r record) text() string {
	var text string
	if r.Type == "user" {
		_ = json.Unmarshal(r.Message.Content, &text)
	}
	return text
}

// Neither CLI output nor queue metadata proves that the model's native
// conversation actually contains the original, unabridged page.
func (s *session) history() ([]record, string, error) {
	projects := filepath.Join(s.home, "config", "projects")
	dirs, err := os.ReadDir(projects)
	if err != nil || len(dirs) != 1 || !dirs[0].IsDir() {
		return nil, "", errProof
	}
	file, err := os.Open(filepath.Join(projects, dirs[0].Name(), s.Thread+".jsonl"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, "", errHistoryMissing
	}
	if err != nil {
		return nil, "", errProof
	}
	defer file.Close()
	const limit = 64 << 20
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || len(data) > limit || !bytes.HasSuffix(data, []byte("\n")) {
		return nil, "", errProof
	}
	rows, err := s.parse(data)
	return rows, digest(string(data)), err
}
func (s *session) parse(data []byte) ([]record, error) {
	var rows []record
	ids := map[string]bool{}
	parent := ""
	for line := range bytes.Lines(data) {
		var r record
		if json.Unmarshal(line, &r) != nil || r.SessionID != s.Thread {
			return nil, errProof
		}
		if r.Type == "queue-operation" || r.Type == "last-prompt" {
			continue
		}
		if r.Cwd != s.Workspace || r.Version != Version || r.IsSidechain || r.UUID == "" || ids[r.UUID] || r.ParentUUID != parent || r.Type != r.Message.Role || (r.Type != "user" && r.Type != "assistant") {
			return nil, errProof
		}
		ids[r.UUID] = true
		parent = r.UUID
		rows = append(rows, r)
	}
	if len(rows) == 0 {
		return nil, errProof
	}
	return rows, nil
}

func (s *session) proof(rows []record) ([]string, error) {
	var bodies []string
	for _, r := range rows {
		if len(bodies) == len(s.Pages) {
			break
		}
		p := s.Pages[len(bodies)]
		if r.UUID != p.UUID {
			continue
		}
		text := r.text()
		if text == "" || digest(text) != p.Body {
			return nil, errProof
		}
		bodies = append(bodies, text)
	}
	if len(bodies) == 0 || len(bodies) != len(s.Pages) {
		return nil, errProof
	}
	return bodies, nil
}

var errNotFlushed = errors.New("waiting for native tool call")

// JSON-RPC IDs belong to MCP. Only a unique outstanding Claude tool_use
// after this work message may be used as a Room publication identity.
func pendingCall(rows []record, work, name string, args []byte) (string, error) {
	start := slices.IndexFunc(rows, func(r record) bool { return r.UUID == work && r.Type == "user" })
	if start < 0 {
		return "", errNotFlushed
	}
	var id string
	seen := map[string]bool{}
	for _, r := range rows[start+1:] {
		var blocks []block
		if json.Unmarshal(r.Message.Content, &blocks) != nil {
			continue
		}
		for _, b := range blocks {
			switch b.Type {
			case "tool_use":
				if r.Type != "assistant" || r.Message.Model != Model || b.ID == "" || seen[b.ID] {
					return "", errProof
				}
				seen[b.ID] = true
				var input map[string]any
				decoder := json.NewDecoder(bytes.NewReader(b.Input))
				decoder.UseNumber()
				if decoder.Decode(&input) != nil {
					return "", errProof
				}
				data, _ := json.Marshal(input)
				if b.Name == "mcp__teamx__"+name && bytes.Equal(data, args) {
					if id != "" {
						return "", errProof
					}
					id = b.ID
				}
			case "tool_result":
				if b.ToolID == id {
					id = ""
				}
			}
		}
	}
	if id == "" {
		return "", errNotFlushed
	}
	return id, nil
}
