//go:build e2e && (darwin || linux)

package room

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/inputstream"
	"github.com/go-aie/teamx/internal/testutil"
	"github.com/mark3labs/mcp-go/mcp"
)

// Keep the user messages identical across page budgets. Only the withdrawal
// variant includes the final message, which cancels publication.
func discussionMessages(t *testing.T, withdraw bool) []string {
	t.Helper()
	data, err := os.ReadFile("testdata/member_discussion.txt")
	if err != nil {
		t.Fatal(err)
	}
	texts := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	if len(texts) != 16 || !strings.HasPrefix(texts[13], "更正，") || !strings.HasPrefix(texts[15], "撤回") {
		t.Fatal("expected correction at #14 and withdrawal at #16")
	}
	if withdraw {
		return texts
	}
	return texts[:15]
}

const discussionSplitBytes = 3600

// Check the comparison material offline before running any models.
func TestMemberDiscussionPages(t *testing.T) {
	// Keep the pause rule (#8) on the first page and the correction
	// (#14) on the second without changing the production limit.
	for _, tc := range []struct {
		name     string
		withdraw bool
		budget   int
		through  []int
	}{
		{"summary/single", false, roomTextPageBytes, []int{15}},
		{"summary/paged", false, discussionSplitBytes, []int{8, 15}},
		{"withdraw/single", true, roomTextPageBytes, []int{16}},
		{"withdraw/paged", true, discussionSplitBytes, []int{8, 16}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			texts := discussionMessages(t, tc.withdraw)
			room := historyRoom(len(texts), "")
			for i, text := range texts {
				room.Messages[i].Text = text
			}
			h, s := newUnifiedReaderFixture(t, room, 10*time.Second)
			q := inputstream.StreamReadRequest{Stream: roomStreamRef(s.storage.id)}
			var delivered roomSampleDelivery
			for i, through := range tc.through {
				call := fmt.Sprintf("read-%d", i+1)
				result, _, release, err := s.readBoundStream(h.ctx, call, q, s.renderInputPage, tc.budget)
				if release != nil {
					release()
				}
				if err != nil {
					t.Fatal(err)
				}
				body := mcp.GetTextFromContent(result.Content[0])
				remaining := delivered.check(t, body, 1, texts)
				t.Logf("page=%d bytes=%d through=%d remaining=%d", i+1, len(body), delivered.seen, remaining)
				if len(body) > tc.budget || delivered.part != 0 || delivered.seen != through {
					t.Fatalf("expected complete messages through #%d within %d bytes", through, tc.budget)
				}
				if err := s.receiveCall(h.ctx, call); err != nil {
					t.Fatal(err)
				}
				if got := h.list(t).Members[0].ReadThrough; got != uint64(through) {
					t.Fatalf("confirmed through #%d, want #%d", got, through)
				}
			}
		})
	}
}

func longRoomTexts(shape string) []string {
	const marker = testutil.Withdrawal
	switch shape {
	case "plain", "control":
		char := "x"
		if shape == "control" {
			char = "\x01" // JSON must escape this even when HTML escaping is off.
		}
		pad := strings.Repeat(char, (maxTextBytes-len(marker))/2)
		return []string{pad + marker + pad}
	case "escaped":
		pad := strings.Repeat("<>", 3000)
		return []string{pad + marker + pad}
	case "mixed":
		texts := make([]string, 20)
		for i := range texts {
			texts[i] = strings.Repeat("中文abc", 220)
		}
		texts[len(texts)/2] = marker
		return texts
	case "batch", "late-withdrawal":
		pad := strings.Repeat("x", 14000)
		if shape == "late-withdrawal" {
			return []string{pad, pad, pad, marker, pad}
		}
		return []string{pad, pad, marker, pad, pad}
	default:
		panic("unknown page shape")
	}
}

func longPageReads(mode string) int {
	switch mode {
	case "control":
		return 3
	case "update-control":
		return 4
	case "update-batch", "update-late-withdrawal":
		return 3
	default:
		return 2
	}
}

func checkDSHPage(t *testing.T, ctx context.Context, svc *service, id MemberIdentity, settled MemberStatus, dir, mode, transport string, initial bool, requests, receipts *atomic.Int32) map[string]any {
	t.Helper()
	read := longPageReads(mode)

	expected := longRoomTexts(strings.TrimPrefix(mode, "update-"))
	through := uint64(len(expected) + 2)
	if initial {
		through--
	}
	prior := settled.SessionGeneration
	if settled.Agent.TurnNumber != 1 || requests.Load() != int32(read+1) {
		t.Fatal("unexpected read sequence", requests.Load())
	}
	if settled.Agent.Turn.Status != "completed" || receipts.Load() != int32(read) {
		t.Fatal("incomplete delivery", settled.Error)
	}
	if _, err := svc.postMessage(ctx, PostMessage{RoomIdentity: id.RoomIdentity, Caller: humanCaller, ClientMessageID: "follow-up", Text: "continue privately"}); err != nil {
		t.Fatal(err)
	}
	status := waitMember(t, ctx, svc.target(id.MembershipID), id, func(s MemberStatus) bool { return !s.Active && s.Agent.TurnNumber >= 2 })
	if status.Agent.Turn.Status != "completed" || status.SessionGeneration != prior || requests.Load() != int32(read+3) || receipts.Load() != int32(read+1) {
		t.Fatal("failed to reuse session", status.Error)
	}

	room, err := svc.store.LoadRoom()
	if err != nil || room.Members[0].ReadThrough != through {
		t.Fatal("wrong receipt cursor", err)
	}
	if err := svc.close(ctx); err != nil {
		t.Fatal(err)
	}
	native := map[string]string{}
	inspectRunningSession(t, filepath.Join(dir, "room", "agents", id.MembershipID, prior), native)
	row := map[string]any{"mode": mode, "read_through": through, "pending": false, "requests": requests.Load()}
	var delivered roomSampleDelivery
	for i := 1; i <= read; i++ {
		data, err := os.ReadFile(filepath.Join(dir, fmt.Sprintf("page-%d.json", i)))
		if err != nil {
			t.Fatal(err)
		}
		body := strings.TrimSuffix(string(data), "\n")
		if transport == "mcp" {
			var v struct {
				Result struct{ Content []struct{ Text string } }
			}
			if json.Unmarshal(data, &v) != nil || len(v.Result.Content) != 1 {
				t.Fatal("bad MCP result")
			}
			body = v.Result.Content[0].Text
		}
		call := fmt.Sprintf("read-%d", i)
		text := native[call]
		if len(body) > roomTextPageBytes || strings.TrimSuffix(text, "\n") != body {
			t.Fatal("wrong native result", call)
		}
		if initial || i > 1 {
			first := uint64(1)
			if !initial {
				first++
			}
			delivered.check(t, body, first, expected)
		}
		for n := i + 1; n <= int(requests.Load()); n++ {
			data, err := os.ReadFile(filepath.Join(dir, fmt.Sprintf("model-request-%02d.json", n)))
			var req struct {
				Messages []struct {
					Role    string
					Content json.RawMessage
					ID      string `json:"tool_call_id"`
				}
			}
			if err != nil || json.Unmarshal(data, &req) != nil {
				t.Fatal("bad request", err)
			}
			count := 0
			for _, m := range req.Messages {
				if m.Role == "tool" && m.ID == call {
					var actual string
					if json.Unmarshal(m.Content, &actual) != nil || actual != text {
						t.Fatal("request differs from Session", n, call)
					}
					count++
				}
			}

			if count != 1 {
				t.Fatal("missing or duplicate result", n, call)
			}
		}
		t.Logf("%s page_bytes=%d native_and_request_bytes=%d withdrawal=%t through=%d", call, len(body), len(text), strings.Contains(text, testutil.Withdrawal), through)
	}
	if delivered.seen != len(expected) {
		t.Fatal("wrong delivered messages", delivered.seen)
	}
	return row
}

// Verify exactly one ordered copy of each original message across calls.
type roomSampleDelivery struct {
	seen, part int
	prefix     string
}

func (d *roomSampleDelivery) check(t *testing.T, body string, first uint64, texts []string) int {
	t.Helper()
	var page struct {
		Entries   []inputRoomBody
		Remaining *int `json:"remaining_entries"`
	}
	if json.Unmarshal([]byte(body), &page) != nil || len(page.Entries) == 0 {
		t.Fatal("invalid Room page")
	}
	for _, e := range page.Entries {
		if d.seen >= len(texts) || e.Seq != first+uint64(d.seen) || e.Text == "" {
			t.Fatal("wrong entry", e.Seq)
		}
		d.prefix += e.Text
		if e.Part != nil {
			d.part++
			if len(page.Entries) != 1 || e.Part.Number != d.part || !strings.HasPrefix(texts[d.seen], d.prefix) {
				t.Fatal("wrong text part", d.part)
			}
			if !e.Part.Final {
				continue
			}
		} else if d.part != 0 {
			t.Fatal("missing final text part")
		}
		if d.prefix != texts[d.seen] {
			t.Fatal("changed message", d.seen)
		}
		d.seen++
		d.prefix, d.part = "", 0
	}
	if page.Remaining == nil || *page.Remaining != len(texts)-d.seen {
		t.Fatal("wrong remaining count")
	}
	return *page.Remaining
}
