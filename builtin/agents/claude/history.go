package claude

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"

	"github.com/go-aie/teamx/internal/membertools"
)

type record struct {
	Type, SessionID, UUID, Version, Cwd, ParentUUID string
	IsSidechain                                     bool
	Message                                         struct {
		Role, Model, ID string
		Content         json.RawMessage
	}
}
type block struct {
	Type, ID, Name, Text string
	Content              json.RawMessage
	IsError              bool   `json:"is_error"`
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
	path := filepath.Join(projects, dirs[0].Name(), s.Thread+".jsonl")
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, "", errHistoryMissing
	}
	if err != nil || !info.Mode().IsRegular() {
		return nil, "", errProof
	}
	file, err := os.Open(path)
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
	var batch []record
	var historyBatch bool
	var projection string
	for line := range bytes.Lines(data) {
		var r record
		if json.Unmarshal(line, &r) != nil || r.SessionID != s.Thread {
			return nil, errProof
		}
		if r.Type == "queue-operation" || r.Type == "last-prompt" {
			continue
		}
		if r.Cwd != s.Workspace || r.Version != Version || r.IsSidechain || r.UUID == "" || ids[r.UUID] || r.Type != r.Message.Role || (r.Type != "user" && r.Type != "assistant") {
			return nil, errProof
		}
		if projection != "" {
			if r.UUID != projection || r.ParentUUID != parent || r.text() == "" {
				return nil, errProof
			}
			projection = ""
		}
		if r.ParentUUID != parent && len(batch) == 0 {
			projection = s.interruptedSend(rows, r)
		}
		if r.ParentUUID != parent && projection == "" || len(batch) > 0 {
			// Claude links parallel MCP results to their own tool_use
			// records instead of the preceding result. Only accept a
			// complete, ordered batch of history queries or Inbox reads.
			first := len(batch) == 0
			if first {
				i := slices.IndexFunc(rows, func(row record) bool { return row.UUID == r.ParentUUID })
				if i < 0 || len(rows)-i < 2 {
					return nil, errProof
				}
				batch = rows[i:]
				historyBatch = parallelHistory(batch)
			}
			if !validSibling(batch[0], r, first, historyBatch) || batch[0].Message.ID == "" || batch[0].Message.ID != batch[len(batch)-1].Message.ID {
				return nil, errProof
			}
			batch = batch[1:]
		}
		ids[r.UUID] = true
		parent = r.UUID
		rows = append(rows, r)
	}
	if len(rows) == 0 || len(batch) > 0 || projection != "" {
		return nil, errProof
	}
	return rows, nil
}

func (s *session) proof(rows []record) ([]string, error) {
	results, err := s.inboxResults(rows, true)
	if err != nil {
		return nil, err
	}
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
		if p.Read != nil {
			text = results[p.Read.ID]
		}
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
				if b.Name == membertools.MCPPrefix+name && bytes.Equal(data, args) {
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

// When --resume finds an unanswered send, Claude 2.1.132 may attach a
// synthetic assistant to the preceding user message. Admit that fork only
// at the saved tail immediately before the bound recovery projection.
// It is never a tool result or evidence that a publication succeeded.
func (s *session) interruptedSend(rows []record, marker record) string {
	if len(rows) < 2 || marker.Type != "assistant" || marker.Message.Model != "<synthetic>" {
		return ""
	}
	if b := marker.singleBlock(); b.Type != "text" || b.Text != "No response requested." {
		return ""
	}
	last := rows[len(rows)-1]
	if b := last.singleBlock(); last.Message.ID == "" || b.Type != "tool_use" || b.Name != membertools.MCPPrefix+membertools.Send || b.ID == "" {
		return ""
	}
	for i := len(rows) - 1; i >= 0; i-- {
		r := rows[i]
		if r.Type == "user" && r.UUID == marker.ParentUUID {
			for _, p := range s.Pages {
				if p.ResumeFrom == last.UUID && p.Read == nil {
					return p.UUID
				}
			}
			break
		}
		if r.Type != "assistant" || r.Message.Model != Model || r.Message.ID != last.Message.ID {
			break
		}
	}
	return ""
}

func (r record) singleBlock() block {
	var parts []block
	if json.Unmarshal(r.Message.Content, &parts) != nil || len(parts) != 1 {
		return block{}
	}
	return parts[0]
}

// Both read-only queries can share one assistant response. Require
// distinct native calls; a send or an Inbox read cannot join this batch.
func parallelHistory(batch []record) bool {
	seen := map[string]bool{}
	for _, r := range batch {
		b := r.singleBlock()
		if b.Type != "tool_use" || b.Name != membertools.MCPPrefix+membertools.HistoryList && b.Name != membertools.MCPPrefix+membertools.HistoryRead || seen[b.ID] {
			return false
		}
		seen[b.ID] = true
	}
	return true
}

func validSibling(use, result record, first, history bool) bool {
	if use.Type != "assistant" || use.Message.Model != Model || result.Type != "user" || result.ParentUUID != use.UUID {
		return false
	}
	c, r := use.singleBlock(), result.singleBlock()
	if c.Type != "tool_use" || c.ID == "" || r.Type != "tool_result" || r.ToolID != c.ID {
		return false
	}
	if history {
		return r.resultText() != ""
	}
	if c.Name != membertools.MCPPrefix+"inbox_read" || r.IsError == first {
		return false
	}
	if first {
		return r.resultText() != ""
	}
	var text string
	return json.Unmarshal(r.Content, &text) == nil && text == extraRead
}
