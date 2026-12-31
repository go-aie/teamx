//go:build e2e && (darwin || linux)

package room

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/modelrouting"
	"github.com/klauspost/compress/zstd"
)

// Separate opt-in: enabling protocol probes must never start autonomous members.
func TestAutoRoutingPackagedRoom(t *testing.T) {
	if os.Getenv("TEAMX_AUTO_ROUTING_ROOM_REAL") != "1" {
		t.Skip("explicit real Room comparison authorization required")
	}
	bundle, plugin, version, key := routedCandidate(t)
	auto := ModelParameters{Protocol: plugin.Protocol, BaseURL: plugin.BaseURL, ModelID: plugin.ModelID,
		ContextWindow: dsh.DefaultContextWindow, MaxTokens: dsh.DefaultMaxTokens}
	balanced := auto
	balanced.AutoProfile = "balanced"
	for _, sample := range []struct {
		name   string
		params ModelParameters
	}{{"balanced", balanced}, {"unprofiled", auto}, {"fixed", hostedDefaultModelParameters()}} {
		t.Run(sample.name, func(t *testing.T) {
			runRoutingComparison(t, bundle, plugin, version, key, sample.params)
		})
	}
}

// Score the observed answers separately, without issuing another model call.
type routingAnswer struct {
	name, want  string
	turn        uint64
	sent, exact bool
}

func (a routingAnswer) check(t *testing.T) {
	t.Helper()
	switch {
	case !a.sent:
		t.Errorf("%s turn %d: no visible answer", a.name, a.turn)
	case !a.exact:
		t.Errorf("%s turn %d: answer did not match %q", a.name, a.turn, a.want)
	default:
		t.Logf("%s turn %d: exact answer", a.name, a.turn)
	}
}

func runRoutingComparison(t *testing.T, bundle string, plugin modelrouting.Plugin, version, key string, params ModelParameters) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
	t.Cleanup(cancel)
	root := t.TempDir()
	home := filepath.Join(root, ".teamx")
	t.Logf("model=%s profile=%q", params.ModelID, params.AutoProfile)
	// Keep the normal assistant role, tool set and execution grants.
	const scope = "仅限读取本会话新消息并在本会话回复一次。不要使用文件、网络、外部平台或委派。"
	a := routingTask{routingAnswer: routingAnswer{name: "east", want: "EAST42 28"}, prompt: "东仓批次 EAST42，入库 37 件，发出 9 件，另有 5 件待入库。请计算当前库存，只回复批次号、空格和数字。" + scope, foreign: "WEST73"}
	b := routingTask{routingAnswer: routingAnswer{name: "west", want: "WEST73 44"}, prompt: "西仓批次 WEST73，入库 52 件，发出 8 件，另有 3 件待入库。请计算当前库存，只回复批次号、空格和数字。" + scope, foreign: "EAST42"}
	var entry modelEntry
	var listen string
	var answers []routingAnswer
	assess := func(t *testing.T, task *routingTask) {
		task.verify(t, home, entry, plugin)
		answers = append(answers, task.routingAnswer)
	}
	t.Run("integration", func(t *testing.T) {
		client, stop := startRoutedBundle(t, ctx, bundle, root, "127.0.0.1:0")
		entry = setupRoutedModel(t, ctx, client, plugin, params, key)
		checkRoutedReceipt(t, home, entry, plugin, version)
		t.Log("setup verified")
		runRoutingTasks(t, ctx, client, home, []*routingTask{&a, &b})
		stop()
		assess(t, &a)
		assess(t, &b)
		if a.session == b.session || a.member == b.member || a.room == b.room {
			t.Fatal("parallel tasks shared an identity")
		}
		// The local MCP endpoint is part of the frozen execution identity.
		listen = strings.TrimPrefix(client.endpoint, "http://")
	})
	if !t.Failed() && len(answers) > 0 {
		t.Run("resume", func(t *testing.T) {
			if !a.sent {
				t.Skip("no initial east delivery for the follow-up")
			}
			client, stop := startRoutedBundle(t, ctx, bundle, root, listen)
			if !entry.sameExecution(readRoutedModel(t, ctx, client, plugin, params)) {
				t.Fatal("restart changed the selected model or credential")
			}
			a.prompt = "刚才那批待入库的货已全部入库，又发出 2 件。请按上次格式只回复原批次号和最新库存。" + scope
			a.want = "EAST42 31"
			runRoutingTasks(t, ctx, client, home, []*routingTask{&a})
			stop()
			assess(t, &a)
		})
	}
	t.Run("model_behavior", func(t *testing.T) {
		if len(answers) == 0 {
			t.Skip("no assessed member turns")
		}
		for _, answer := range answers {
			answer.check(t)
		}
	})
}

type routingTask struct {
	routingAnswer
	prompt, foreign string
	room            RoomIdentity
	member, session string
	service         ServiceInfo
	posted          PostReceipt
	historySize     int64
}

func runRoutingTasks(t *testing.T, ctx context.Context, client cliClient, home string, tasks []*routingTask) {
	t.Helper()
	request := func(path string, input, output any) {
		t.Helper()
		if err := serverTestRequest(ctx, client, path, input, output); err != nil {
			t.Fatal(path, err)
		}
	}
	var catalog roomsResponse
	request("/v1/rooms", nil, &catalog)
	caller := Caller{Author: Author{Kind: "human", ID: catalog.Operator}}
	for _, task := range tasks {
		task.turn++
		if task.turn == 1 {
			var created roomSummary
			request("/v1/rooms/create", roomCreateRequest{ServiceEpoch: catalog.ServiceEpoch, Caller: caller, roomSelection: directSelection(task.name)}, &created)
			task.room = created.RoomIdentity
		}
		var op roomOpen
		id := fmt.Sprintf("%s-%d", task.name, task.turn)
		request("/v1/rooms/open", roomOpenRequest{ServiceEpoch: catalog.ServiceEpoch, Caller: caller, RoomIdentity: task.room, OpenID: id}, &op)
		for op.Status == "running" {
			time.Sleep(50 * time.Millisecond)
			request("/v1/rooms/open?service_epoch="+catalog.ServiceEpoch+"&caller_id="+url.QueryEscape(caller.ID)+"&open_id="+id, nil, &op)
		}
		if op.Service == nil || op.Service.RoomIdentity != task.room || op.Service.ServiceEpoch == task.service.ServiceEpoch {
			t.Fatal("missing fresh Room service", op.Status)
		}
		task.service = *op.Service
	}
	started := time.Now()
	for _, task := range tasks {
		request("/v1/send", apiRequest{ServiceInfo: task.service, Caller: caller, Text: task.prompt, ClientMessageID: fmt.Sprintf("stock-%d", task.turn)}, &task.posted)
	}
	overlap := false
	for {
		active, done := 0, 0
		for _, task := range tasks {
			var list serviceMembers
			request("/v1/member/list", apiRequest{ServiceInfo: task.service, Caller: caller}, &list)
			if len(list.Members) != 1 || list.WriteError != "" {
				t.Fatal("unexpected Room roster or persistence error")
			}
			m := list.Members[0]
			if task.member != "" && task.member != m.MembershipID {
				t.Fatal("membership changed")
			}
			task.member = m.MembershipID
			e := m.Execution
			switch {
			case e == nil:
				t.Fatal("missing member execution")
			case e.Active:
				if task.unexpectedTool(home) {
					t.Errorf("%s: stopping sample after out-of-scope tool call", task.name)
					return
				}
				active++
			case e.Paused || e.Error != "" || e.SessionResetRequired:
				t.Errorf("%s turn %d failed, paused=%t reset=%t", task.name, task.turn, e.Paused, e.SessionResetRequired)
				return
			case e.Agent != nil && e.Agent.TurnNumber >= task.turn:
				if e.Agent.TurnNumber != task.turn || e.Agent.Turn == nil || e.Agent.Turn.Status != "completed" || e.Stopping {
					t.Fatal("unexpected member turn or settlement")
				}
				done++
			}
		}
		overlap = overlap || active == len(tasks)
		if done == len(tasks) {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Logf("settled %d member(s) in %s", len(tasks), time.Since(started).Round(time.Millisecond))
	if len(tasks) > 1 && !overlap {
		t.Error("parallel member activity not observed")
	}
}

func (task *routingTask) verify(t *testing.T, home string, entry modelEntry, plugin modelrouting.Plugin) {
	t.Helper()
	dir := filepath.Join(home, "data", "rooms", task.room.RoomID)
	room, err := readPublishedRoom(dir, task.room)
	if err != nil || len(room.Members) != 1 {
		t.Fatal("missing published Room", err)
	}
	m := room.Members[0]
	id := MemberIdentity{RoomIdentity: task.room, AgentID: m.AgentID, MembershipID: task.member}
	proof := room.ReadProofs[task.member]
	seq := task.posted.Seq
	if room.validateReadProofs() != nil || proof.Confirmation.MemberIdentity != id || proof.Segment != nil || !slices.Contains(proof.Entries, seq) || proof.Confirmation.ReadThrough != seq {
		t.Error(task.name, "missing exact input confirmation")
	}
	var delivery RoomMessage
	if seq != task.turn*2-1 || len(room.Messages) < int(seq) || room.Messages[seq-1].Text != task.prompt || len(room.Messages) > int(seq+1) {
		t.Errorf("%s turn %d: unexpected timeline (%d messages)", task.name, task.turn, len(room.Messages))
	} else if len(room.Messages) == int(seq+1) {
		delivery = room.Messages[seq]
		if delivery.AuthorMembershipID != task.member || delivery.Author.Kind != "agent" {
			t.Error("wrong delivery identity")
		}
	}
	agentDir := filepath.Join(dir, "agents", task.member)
	task.checkOutput(t, agentDir, delivery)
	ref, ok, err := readSessionReference(filepath.Join(agentDir, "session.json"), id)
	if err != nil || !ok || !ref.ManagedModel {
		t.Fatal("missing managed generation", err)
	}
	state := filepath.Join(agentDir, ref.Directory)
	model, err := readModelSessionSnapshot(state+".model.json", id, ref.Directory)
	if err != nil || model.ExecutionDigest != entry.executionDigest() || model.checkRouting(plugin) != nil {
		t.Fatal("frozen route or credential mismatch", err)
	}
	var backend struct {
		SessionID string
		Stopped   bool
	}
	if jsonFile(filepath.Join(state, "backend.json"), &backend) != nil || !backend.Stopped || backend.SessionID == "" || dsh.CheckResume(state) != nil {
		t.Fatal("DSH did not settle with a resumable session")
	}
	if task.session != "" && task.session != backend.SessionID {
		t.Fatal("native session replaced on restart")
	}
	task.session = backend.SessionID
	task.checkJournal(t, state, delivery)
}

// Private text proves inference only. It never counts as a Room delivery.
func (task *routingTask) checkOutput(t *testing.T, agentDir string, delivery RoomMessage) {
	t.Helper()
	task.sent = delivery.Seq != 0
	task.exact = task.sent && delivery.Text == task.want
	if task.exact {
		return
	}
	var diag backendDiagnostic
	var private string
	if jsonFile(filepath.Join(agentDir, "dsh-turn.json"), &diag) == nil && diag.TurnNumber == task.turn && diag.Error == "" {
		private = strings.TrimSpace(diag.Result.Text)
	}
	if strings.TrimSpace(delivery.Text) == "" && private == "" {
		t.Errorf("%s turn %d: no model output", task.name, task.turn)
	}
	batch, value, _ := strings.Cut(task.want, " ")
	t.Logf("%s delivered=%t batch_matches=%t value_matches=%t private_contains_answer=%t",
		task.name, task.sent, strings.Contains(delivery.Text, batch), slices.Contains(strings.Fields(delivery.Text), value), strings.Contains(private, task.want))
}

type routingEvent struct {
	Type string
	Data struct {
		Turn                    uint64
		Name, CallID, Arguments string
		Message                 struct {
			ToolCallID string
			IsError    bool
			Content    []struct{ Text string }
		}
		Usage *struct{ InputTokens, OutputTokens, CacheReadTokens, CacheWriteTokens int }
	}
}

// Audit only literal arguments for this bounded task. Never evaluate shell input.
const routingSendOptions = `(?: +(?:--json|--(?:id|reply-to)[ =]['"]?[a-zA-Z0-9_.:-]+['"]?))*`

var routingSend = regexp.MustCompile(`^"?(?:\$TEAMX_CLI|\$\{TEAMX_CLI\})"? +send` + routingSendOptions +
	` +--text[ =]('[^'\r\n]*'|"[^"$\x60\\\r\n]*"|[a-zA-Z0-9_.:-]+)` + routingSendOptions + `$`)

func (row routingEvent) tool() (kind, text string) {
	var args struct{ Command string }
	d := row.Data
	switch d.Name {
	case "mcp__teamx__inbox_list":
		return "list", ""
	case "mcp__teamx__inbox_read":
		return "read", ""
	case "bash":
		if json.Unmarshal([]byte(d.Arguments), &args) == nil {
			if parts := routingSend.FindStringSubmatch(strings.TrimSpace(args.Command)); parts != nil {
				text = parts[1]
				if text[0] == '\'' || text[0] == '"' {
					text = text[1 : len(text)-1]
				}
				return "send", text
			}
		}
	}
	return "other", ""
}

// A journal observation can only stop subsequent work.
// A live append can be incomplete. Require a full read again after shutdown.
func (task *routingTask) unexpectedTool(home string) bool {
	dir := filepath.Join(home, "data", "rooms", task.room.RoomID, "agents", task.member)
	files, _ := filepath.Glob(filepath.Join(dir, "session.json.dsh*", "home", "sessions", "*", "*", "session.v4.jsonl.zstd"))
	if len(files) != 1 {
		return false
	}
	info, err := os.Stat(files[0])
	if err != nil || info.Size() == task.historySize {
		return false
	}
	task.historySize = info.Size()
	unexpected := false
	_ = scanRoutingEvents(files[0], func(row routingEvent, _ string) {
		if row.Type == "tool/call" {
			kind, _ := row.tool()
			unexpected = unexpected || kind == "other"
		}
	})
	return unexpected
}

func scanRoutingEvents(path string, visit func(routingEvent, string)) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	decoder, err := zstd.NewReader(f, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(64<<20))
	if err != nil {
		return err
	}
	defer decoder.Close()
	lines := bufio.NewScanner(decoder)
	lines.Buffer(nil, 4<<20)

	for lines.Scan() {
		var row routingEvent
		if err := json.Unmarshal(lines.Bytes(), &row); err != nil {
			return err
		}
		visit(row, lines.Text())
	}
	return lines.Err()
}

// Inspect the closed native log. ACP previews can truncate a tool result and
// do not carry per-step usage. Never print prompts, tool arguments or IDs.
func (task *routingTask) checkJournal(t *testing.T, state string, delivery RoomMessage) {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(state, "home", "sessions", "*", "*", "session.v4.jsonl.zstd"))
	if err != nil || len(files) != 1 || filepath.Base(filepath.Dir(files[0])) != task.session {
		t.Fatal("expected one matching DSH history")
	}
	calls := map[string]string{}
	var steps, attempts, metered, input, output, cacheRead, cacheWrite int
	var tools, reads, sends, receipts, failures int
	var turn uint64
	err = scanRoutingEvents(files[0], func(row routingEvent, line string) {
		d := row.Data
		if row.Type == "turn/start" {
			turn = d.Turn
		}
		if turn != task.turn {
			return
		}
		if strings.Contains(line, task.foreign) {
			t.Error("foreign batch in member session")
		}
		switch row.Type {
		case "assistant/attempt":
			attempts++
		case "assistant/message":
			steps++
			if u := d.Usage; u != nil {
				metered++
				input += u.InputTokens
				output += u.OutputTokens
				cacheRead += u.CacheReadTokens
				cacheWrite += u.CacheWriteTokens
			}
		case "tool/call":
			tools++
			if d.CallID == "" || calls[d.CallID] != "" {
				t.Error("ambiguous tool call")
			}
			kind, text := row.tool()
			if kind == "send" {
				sends++
				if text != delivery.Text {
					t.Error("send text does not match published message")
				}
				if reads != 1 {
					t.Error("send before confirmed input")
				}
			}
			if kind == "other" {
				t.Error("tool outside the expected read and send operations")
			}
			calls[d.CallID] = kind
		case "tool/result":
			kind := calls[d.Message.ToolCallID]
			delete(calls, d.Message.ToolCallID)
			if d.Message.IsError || kind == "" {
				failures++
				return
			}
			switch kind {
			case "read":
				for _, block := range d.Message.Content {
					if strings.Contains(block.Text, task.prompt) {
						reads++
						break
					}
				}
			case "send":
				for _, block := range d.Message.Content {
					var receipt PostReceipt
					want := PostReceipt{RoomIdentity: task.room, Seq: delivery.Seq, ClientMessageID: delivery.ClientMessageID}
					plain := fmt.Sprintf("Room %s instance=%s seq=%d client_message_id=%s", task.room.RoomID, task.room.RoomInstance, delivery.Seq, delivery.ClientMessageID)
					if strings.TrimSpace(block.Text) == plain || json.Unmarshal([]byte(block.Text), &receipt) == nil && receipt == want {
						receipts++
						break
					}
				}
			}
		}
	})
	t.Logf("%s turn=%d messages=%d uncommitted_attempts=%d usage_steps=%d input=%d cache_read=%d cache_write=%d output=%d tools=%d reads=%d sends=%d receipts=%d errors=%d",
		task.name, task.turn, steps, attempts, metered, input, cacheRead, cacheWrite, output, tools, reads, sends, receipts, failures)
	if sends == 0 {
		t.Logf("%s turn %d: send not exercised", task.name, task.turn)
	}
	if err != nil || turn != task.turn || steps == 0 || len(calls) != 0 || reads != 1 || failures != 0 ||
		sends != receipts || sends > 1 || (sends == 1) != (delivery.Seq != 0) {
		t.Error("incomplete native turn, input or tool evidence", err)
	}
}
