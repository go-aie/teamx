//go:build e2e && (darwin || linux)

package room

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/go-aie/teamx/internal/testutil"
)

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
	case "batch":
		pad := strings.Repeat("x", 14000)
		return []string{pad, pad, marker, pad, pad}
	default:
		panic("unknown page shape")
	}
}

func checkDSHPage(t *testing.T, ctx context.Context, svc *service, id MemberIdentity, settled MemberStatus, dir, mode, transport string, initial bool, requests, receipts *atomic.Int32) map[string]any {
	t.Helper()
	read := 1
	if !initial {
		read = 2
	}
	pending := mode == "control" || strings.HasSuffix(mode, "batch")
	prior := settled.SessionGeneration
	if settled.Agent.TurnNumber != 1 || requests.Load() != int32(read+1) {
		t.Fatal("unexpected read sequence", requests.Load())
	}
	status := inspectMember(t, ctx, svc.target(id.MembershipID), id)
	if pending {
		if !settled.Paused || !strings.Contains(settled.Error, "input_page_pending") || !status.Paused || receipts.Load() != int32(read-1) {
			t.Fatal("missing pending page", status.Error, receipts.Load())
		}
	} else {
		if settled.Agent.Turn.Status != "completed" || receipts.Load() != 2 {
			t.Fatal("incomplete delivery", settled.Error)
		}
		if _, err := svc.postMessage(ctx, PostMessage{RoomIdentity: id.RoomIdentity, Caller: humanCaller, ClientMessageID: "follow-up", Text: "continue privately"}); err != nil {
			t.Fatal(err)
		}
		status = waitMember(t, ctx, svc.target(id.MembershipID), id, func(s MemberStatus) bool { return !s.Active && s.Agent.TurnNumber >= 2 })
		if status.Agent.Turn.Status != "completed" || status.SessionGeneration != prior || requests.Load() != 5 || receipts.Load() != 3 {
			t.Fatal("failed to reuse session", status.Error)
		}
	}
	room, err := svc.store.LoadRoom()
	through := uint64(read - 1)
	if !pending {
		through = 3
	}
	if err != nil || room.Members[0].ReadThrough != through {
		t.Fatal("wrong receipt cursor", err)
	}
	if err := svc.close(ctx); err != nil {
		t.Fatal(err)
	}
	native := map[string]string{}
	inspectRunningSession(t, filepath.Join(dir, "room", "agents", id.MembershipID, prior), native)
	row := map[string]any{"mode": mode, "read_through": through, "pending": pending, "requests": requests.Load()}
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
		if i == read || !strings.HasPrefix(mode, "update-") {
			if !strings.Contains(body, testutil.Withdrawal) {
				t.Fatal("withdrawal missing from Room page")
			}
		}
		if pending && i == read {
			if len(body) < 256 || !strings.Contains(text, "Full formatted result stored at:") || strings.Contains(text, testutil.Withdrawal) || !strings.HasPrefix(text, body[:128]) || !strings.Contains(text, body[len(body)-128:]) {
				t.Fatal("expected spill without withdrawal", call, len(text))
			}
		} else if strings.TrimSuffix(text, "\n") != body {
			t.Fatal("wrong native result", call)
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
			userMarker := false
			for _, m := range req.Messages {
				if m.Role == "user" && bytes.Contains(m.Content, []byte(testutil.Withdrawal)) {
					userMarker = true
				}
				if m.Role == "tool" && m.ID == call {
					var actual string
					if json.Unmarshal(m.Content, &actual) != nil || actual != text {
						t.Fatal("request differs from Session", n, call)
					}
					count++
				}
			}
			if pending && i == read && userMarker != (mode == "batch") {
				t.Fatal("unexpected withdrawal coverage outside the tool result", n)
			}
			if count != 1 {
				t.Fatal("missing or duplicate result", n, call)
			}
		}
		t.Logf("%s page_bytes=%d native_and_request_bytes=%d withdrawal=%t through=%d", call, len(body), len(text), strings.Contains(text, testutil.Withdrawal), through)
	}
	return row
}
