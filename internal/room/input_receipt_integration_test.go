//go:build integration || e2e

package room

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/inputstream"
	"github.com/go-aie/teamx/internal/persistence"
	"github.com/go-aie/teamx/internal/platform/attachment"
	"github.com/mark3labs/mcp-go/mcp"
)

// D2 models one trusted receiver per experiment. Generation identifies the
// target session. The adapter maps one native tool ID to one framework call.
type receiptTarget struct {
	Member           MemberIdentity
	Execution        inputstream.Execution
	Work, NativeCall string
}

func (r receiptTarget) call() string { return "mcp-" + r.NativeCall }

// Zero for local delivery. The remote experiment retains the original
// operation on the Server independently of the receiver's reply.
type receiptRoute struct {
	Device, Runtime, Operation, Request string
}

type receiverInput struct {
	Route  receiptRoute
	Target receiptTarget
	Result mcp.CallToolResult
}

type receiverRecord struct {
	Route         receiptRoute
	Target        receiptTarget
	Stage, Digest string
}

// The receiver owns final transformation and acceptance. Only the native
// control retains content. Other durable records contain no text or images.
func runInputReceiver(t *testing.T, dir string, wire []byte, mode string, transform func(*receiverInput)) (receiverRecord, string) {
	t.Helper()
	var in receiverInput
	if err := json.Unmarshal(wire, &in); err != nil || in.Result.IsError || len(in.Result.Content) == 0 {
		t.Fatal("invalid receiver frame", err)
	}
	if transform != nil {
		transform(&in)
	}
	record := receiverRecord{Route: in.Route, Target: in.Target, Digest: inputstream.Digest(mustJSON(t, in.Result.Content))}
	save := func(stage string) {
		record.Stage = stage
		if err := persistence.NewWriter(persistence.DefaultOperations()).Save(filepath.Join(dir, "receipt.json"), record, 4096); err != nil {
			t.Fatal(err)
		}
	}
	switch mode {
	case "queued":
		save("queued")
		return record, ""
	case "request":
		// A proxy observes the correct tool ID and every block in the
		// current request, but cannot observe the consumer checkpoint.
		record.Stage = "request"
		return record, ""
	}
	// Consume the decoded request before publishing acceptance. A private
	// answer alone can still be produced without a durable checkpoint.
	body := mcp.GetTextFromContent(in.Result.Content[0])
	var page struct{ Entries []inputRoomBody }
	if json.Unmarshal([]byte(body), &page) != nil || len(page.Entries) == 0 {
		t.Fatal("missing Room request")
	}
	_, answer, _ := strings.Cut(page.Entries[0].Text, "请只回复代号 ")
	switch mode {
	case "answer":
		return receiverRecord{}, answer
	case "continue":
		// A scripted consumer gets only the actual tool output. It has no
		// previous Session or expected answer. The last instruction wins.
		last := page.Entries[len(page.Entries)-1].Text
		if _, tail, ok := strings.Cut(last, "\n"); ok {
			last = tail
		}
		var reply string
		if last != "撤回，不要回复。" {
			var ok bool
			if reply, ok = strings.CutPrefix(last, "请只回复代号 "); !ok || reply == "" {
				t.Fatal("missing final instruction")
			}
		}
		record.Stage = "accepted"
		if err := json.NewEncoder(os.Stdout).Encode(continuationDecision{record, reply}); err != nil {
			t.Fatal(err)
		}
		os.Exit(42)
	case "native":
		// Control only. Retain the actual final result at the consumer,
		// and crash before any receipt reaches the Worker.
		if err := persistence.NewWriter(persistence.DefaultOperations()).Save(filepath.Join(dir, "native.json"), in, 1<<20); err != nil {
			t.Fatal(err)
		}
		os.Exit(42)
	case "live":
		record.Stage = "accepted"
		if err := json.NewEncoder(os.Stdout).Encode(record); err != nil {
			t.Fatal(err)
		}
		os.Exit(42)
	case "before":
		os.Exit(42)
	case "accept", "after":
		save("accepted")
	default:
		t.Fatal("unknown receiver mode", mode)
	}
	if mode == "after" {
		os.Exit(42)
	}
	return record, answer
}

// Both abrupt exits lose the response. The exit status checks the injection
// itself and is never available to the verifier.
func interruptInputReceiver(t *testing.T, dir string, wire []byte, mode string) error {
	t.Helper()
	if out := runReceiverProcess(t, dir, wire, mode); len(out) != 0 {
		t.Fatalf("expected lost response, got %s", out)
	}
	return context.DeadlineExceeded
}

func runReceiverProcess(t *testing.T, dir string, wire []byte, mode string) []byte {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestInputReceiptIndependentRecovery$")
	cmd.Env = append(os.Environ(), "TEAMX_TEST_RECEIVER="+mode, "TEAMX_TEST_RECEIVER_DIR="+dir)
	cmd.Stdin = bytes.NewReader(wire)
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 42 {
		t.Fatalf("receiver did not stop at %s: %v %s", mode, err, out)
	}
	return out
}

// The only evidence source is the independently reopened receiver. A missing
// operation is ambiguous, even if TeamX still holds the entire outgoing page.
func reconcileInputReceipt(ctx context.Context, s *inputSession, dir string) error {
	var record receiverRecord
	if err := readSnapshot(filepath.Join(dir, "receipt.json"), &record, 4096); err != nil {
		return err
	}
	return verifyInputReceipt(ctx, s, record, receiptRoute{})
}

func verifyInputReceipt(ctx context.Context, s *inputSession, record receiverRecord, route receiptRoute) error {
	if err := checkInputReceipt(ctx, s, record, route); err != nil {
		return err
	}
	return s.receiveCall(ctx, record.Target.call())
}

func checkInputReceipt(ctx context.Context, s *inputSession, record receiverRecord, route receiptRoute) error {
	// Recover the original operation from the Room coordinator. Neither the
	// sender's in-memory copy nor a call chosen by the receiver is authoritative.
	state, err := s.inputState(ctx)
	if err != nil {
		return err
	}
	if len(state.Attempts) == 0 || len(state.Calls) != len(state.Attempts) || record.Route != route {
		return ErrIdentity
	}
	a := state.Attempts[len(state.Attempts)-1]
	native, ok := strings.CutPrefix(a.Request.ID, "mcp-")
	want := receiptTarget{s.storage.id, s.execution, s.inputWorkID(), native}
	if !ok || native == "" || record.Target != want || record.Stage != "accepted" ||
		state.Calls[want.call()].Request != a.Request || a.Execution != want.Execution || a.Kind != "room" ||
		(a.Phase != "awaiting_confirmation" && a.Phase != "settled") {
		return ErrIdentity
	}
	raw, err := s.inputResult(ctx, a.ID)
	if err != nil {
		return err
	}
	var saved inputPageResult
	if err := json.Unmarshal(raw, &saved); err != nil {
		return err
	}
	result, err := saved.mcpResult()
	if err != nil {
		return err
	}
	blocks, err := json.Marshal(result.Content)
	if err != nil {
		return err
	}
	if inputstream.Digest(blocks) != record.Digest {
		return ErrRequest
	}
	return nil
}

func receiptTool(t *testing.T, s *inputSession, id, tool string, args any) *mcp.CallToolResult {
	t.Helper()
	access, token, revoke := historyAccess(t, s)
	defer revoke()
	out := httptest.NewRecorder()
	result := simpleMCPRequest(t, access, token, id, tool, args, out)
	if result == nil || result.IsError || len(result.Content) == 0 {
		t.Fatal(tool, out.Body.String())
	}
	return result
}

func readReceiptInput(t *testing.T, h *roomHarness, s *inputSession, code string) receiverInput {
	t.Helper()
	catalog, err := s.catalog(h.ctx)
	if err != nil {
		t.Fatal(err)
	}
	d, _, err := catalog.Directory()
	if err != nil {
		t.Fatal(err)
	}
	prompt, err := s.chargeDiscovery(d)
	if err != nil || bytes.Contains(mustJSON(t, prompt), []byte(code)) {
		t.Fatal("request leaked into initial directory", err)
	}
	// The script gets only the first-screen directory. No list round trip,
	// injected request, fixed stream reference or confirmation tool.
	var directory inputstream.Directory
	if err := json.Unmarshal(mustJSON(t, prompt), &directory); err != nil {
		t.Fatal(err)
	}
	for _, stream := range directory.Streams {
		if stream.Kind == "room" && stream.Ref != "" {
			target := receiptTarget{s.storage.id, s.execution, s.inputWorkID(), "read-1"}
			result := receiptTool(t, s, target.call(), "inbox_read", inputstream.StreamReadRequest{Stream: stream.Ref})
			return receiverInput{Target: target, Result: *result}
		}
	}
	t.Fatal("no Room in directory")
	return receiverInput{}
}

func reopenReceiptTurn(t *testing.T, h *roomHarness, s *inputSession) *inputSession {
	t.Helper()
	s = reopenContinuation(t, h, s)
	agent, err := h.store.LoadAgent(s.storage.id)
	if err != nil || agent.Turn == nil || agent.Turn.Status != "running" {
		t.Fatal("lost original running turn", err)
	}
	s, err = newInputSession(h.ctx, s.service, s.storage, agent.Turn.WorkGeneration, agent.Turn.Number, false, func(ctx context.Context) error { return ctx.Err() })
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestInputReceiptIndependentRecovery(t *testing.T) {
	if mode := os.Getenv("TEAMX_TEST_RECEIVER"); mode != "" {
		wire, err := io.ReadAll(os.Stdin)
		if err != nil {
			t.Fatal(err)
		}
		runInputReceiver(t, os.Getenv("TEAMX_TEST_RECEIVER_DIR"), wire, mode, nil)
		t.Fatal("expected abrupt exit")
	}
	parallelFixtureTest(t)
	code := rand.Text()[:8]
	request := "请只回复代号 " + code
	t.Run("list-only", func(t *testing.T) {
		h, s := newUnifiedReaderFixture(t, historyRoom(1, request), 10*time.Second)
		s = admitContinuationTest(t, h, s, false)
		res := receiptTool(t, s, "list", "inbox_list", struct{}{})
		var d inputstream.Directory
		if json.Unmarshal([]byte(mcp.GetTextFromContent(res.Content[0])), &d) != nil || d.Pending != 1 {
			t.Fatal("missing list result")
		}
		st, err := s.inputState(h.ctx)
		if err != nil || len(st.Attempts)+len(st.Calls)+len(inspectContinuation(t, s).Pages) != 0 || h.list(t).Members[0].ReadThrough != 0 {
			t.Fatal("directory consumed or reserved input", err)
		}
	})
	h, s := newUnifiedReaderFixture(t, historyRoom(1, request), 10*time.Second)
	s = admitContinuationTest(t, h, s, false)
	in := readReceiptInput(t, h, s, code)
	wire := mustJSON(t, in)
	target := in.Target
	var delivered struct{ Entries []inputRoomBody }
	if json.Unmarshal([]byte(mcp.GetTextFromContent(in.Result.Content[0])), &delivered) != nil || len(delivered.Entries) != 1 ||
		delivered.Entries[0].Seq != 1 || delivered.Entries[0].Text != request || delivered.Entries[0].Author != humanCaller.Author {
		t.Fatal("wrong formal request")
	}
	original, err := s.inputState(h.ctx)
	if err != nil || len(original.Attempts) != 1 || !original.Attempts[0].ReceiptRequired {
		t.Fatal("missing original handoff", err)
	}
	checkPending := func(t *testing.T) {
		t.Helper()
		st, err := s.inputState(h.ctx)
		work := inspectContinuation(t, s)
		if err != nil || !reflect.DeepEqual(st.Attempts, original.Attempts) || len(st.Calls) != 1 || st.Calls[target.call()].Request != st.Attempts[0].Request ||
			st.Attempts[0].Phase != "awaiting_confirmation" || st.Attempts[0].Received || !errors.Is(s.confirmationError(), inputstream.ErrBusy) ||
			work.WorkID != target.Work || len(work.Pages) != 1 || work.Pages[0].Evidence != nil || work.Pages[0].ID != st.Attempts[0].ID ||
			h.list(t).Members[0].ReadThrough != 0 {
			t.Fatal("lost original pending page", err, st, work)
		}
	}
	checkPending(t)
	// Each observation has a separate receiver directory. The TeamX page
	// stays fixed, with the only successful settlement deliberately last.
	for _, mode := range []string{"tool-complete", "answer", "queued", "request", "before", "after"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			var wantErr error = os.ErrNotExist
			switch mode {
			case "tool-complete":
				// MCP has returned successfully. Nothing reached the receiver.
			case "answer":
				if _, got := runInputReceiver(t, dir, wire, mode, nil); got != code {
					t.Fatal("incorrect private answer", got)
				}
			case "queued":
				runInputReceiver(t, dir, wire, mode, nil)
				wantErr = ErrIdentity
			case "request":
				seen, _ := runInputReceiver(t, dir, wire, mode, nil)
				if seen.Target != target || seen.Digest != inputstream.Digest(mustJSON(t, in.Result.Content)) || seen.Stage != "request" {
					t.Fatal("incomplete current request", seen)
				}
			case "before", "after":
				if interruptInputReceiver(t, dir, wire, mode) != context.DeadlineExceeded {
					t.Fatal("expected lost response")
				}
				if mode == "after" {
					wantErr = nil
				}
			}
			if mode == "request" || mode == "before" || mode == "after" {
				s = reopenReceiptTurn(t, h, s)
				checkPending(t)
			}
			err := reconcileInputReceipt(h.ctx, s, dir)
			if !errors.Is(err, wantErr) {
				t.Fatal("unexpected receipt decision", err)
			}
			if wantErr != nil {
				checkPending(t)
				if err := s.service.checkSessionRecovery(s.storage.id); !errors.Is(err, inputstream.ErrBusy) {
					t.Fatal("pending receipt allowed recovery", err)
				}
				return
			}
			// Replay only the query after losing TeamX's confirmation response.
			before, err := h.store.LoadRoom()
			if err != nil {
				t.Fatal(err)
			}
			if err := reconcileInputReceipt(h.ctx, s, dir); err != nil {
				t.Fatal(err)
			}
			after, err := h.store.LoadRoom()
			st, e := s.inputState(h.ctx)
			if err != nil || e != nil || len(st.Attempts) != 1 || !st.Attempts[0].Received || st.Attempts[0].Phase != "settled" || s.confirmationError() != nil ||
				after.Members[0].ReadThrough != 1 || after.Members[1].ReadThrough != 0 || after.LatestSeq != 1 || after.Revision != before.Revision ||
				after.ReadProofs[target.Member.MembershipID].Confirmation.ReadReceipt != st.Attempts[0].Proof() {
				t.Fatal("expected exactly one settlement", err, e)
			}
			verifyReceiptRecovery(t, h, s, st.Attempts[0], delivered.Entries[0], code)
		})
	}
}

func verifyReceiptRecovery(t *testing.T, h *roomHarness, s *inputSession, a inputstream.ReadAttempt, delivered inputRoomBody, code string) {
	t.Helper()
	work := s.inputWorkID()
	if err := finishContinuationTest(h, s, "interrupted"); err != nil {
		t.Fatal(err)
	}
	s = reopenContinuation(t, h, s)
	w := inspectContinuation(t, s)
	if w.WorkID != work || w.CurrentExecution != a.Execution || len(w.Pages) != 1 || w.Pages[0].ID != a.ID ||
		!reflect.DeepEqual(w.Pages[0].Locations, a.Entries) || w.Pages[0].Evidence == nil || !w.Pages[0].Evidence.Received ||
		w.Pages[0].Evidence.Proof != a.Proof() || w.Pages[0].Evidence.ResultDigest != a.ResultDigest {
		t.Fatal("lost original Work evidence", w)
	}
	if err := s.service.checkSessionRecovery(s.storage.id); err != nil {
		t.Fatal(err)
	}
	s.validate = func(ctx context.Context) error { return ctx.Err() }
	s = admitContinuationTest(t, h, s, true)
	current, err := s.continuationContext(h.ctx, true)
	if err != nil || s.execution.Generation == a.Execution.Generation || s.inputWorkID() != work || current == nil || len(current.Preview) != 1 ||
		current.Preview[0].Seq != delivered.Seq || current.Preview[0].Author != delivered.Author || current.Preview[0].Text != delivered.Text {
		t.Fatal("incorrect recovered material", current, err)
	}
	prompt, err := current.appendTo(nil)
	if err != nil {
		t.Fatal(err)
	}
	c := freshRequestComponent(func(string) ([]byte, error) { return nil, ErrRequest }, func(text string) error {
		if err := s.check(h.ctx); err != nil {
			return err
		}
		_, err := s.service.postMessage(h.ctx, PostMessage{RoomIdentity: h.id, Caller: agentCallerIdentity(s.storage.id), ClientMessageID: rand.Text(), Text: text})
		return err
	})
	if result, err := c.RunPrompt(h.ctx, prompt); err != nil || result.StopReason != "end_turn" {
		t.Fatal(result, err)
	}
	if st, err := s.inputState(h.ctx); err != nil || len(st.Attempts) != 0 {
		t.Fatal("fresh execution repeated delivery", err)
	}
	if err := finishContinuationTest(h, s, "completed"); err != nil {
		t.Fatal(err)
	}
	s = reopenContinuation(t, h, s)
	closed := inspectContinuation(t, s)
	room, err := h.store.LoadRoom()
	if err != nil || closed.WorkID != work || closed.Closure == nil || closed.Closure.Execution != s.execution || room.Members[0].ReadThrough != 1 ||
		room.LatestSeq != 2 || room.Messages[1].Text != code || room.Messages[1].AuthorMembershipID != s.storage.id.MembershipID {
		t.Fatal("incorrect final publication or closure", closed, err)
	}
	t.Logf("work=%s generation=%s -> %s page=%s through=1 replies=1", work, a.Execution.Generation, s.execution.Generation, a.ID)
}

func TestInputReceiptIndependentIntegrity(t *testing.T) {
	parallelFixtureTest(t)
	code := rand.Text()[:8]
	state := historyRoom(1, "请只回复代号 "+code)
	item := storedGitLab(MemberIdentity{}, "room-image", "events", "7", "42", "保存的图片 ![first](/uploads/524bb5cf042cd0bb3ef9a7a117a744b7/one.png)")
	item.Source.ProjectID = 7
	item.Source.URL = "https://gitlab.example.com/group/repo/-/merge_requests/42"
	addHistoricalNotification(&state, item)
	h, s := newUnifiedReaderFixture(t, state, 10*time.Second)
	s = admitContinuationTest(t, h, s, false)
	s.images = true
	s.service.imageMaterials = imageMaterialConfig{MaxImages: 1}
	s.service.materialAttachments = &materialAttachments{download: func(context.Context, attachmentRequest, *attachmentReader, attachment.ImageLimits) ([]byte, string, *attachmentAccess, error) {
		return []byte("fixture-image"), "image/png", &attachmentAccess{}, nil
	}}
	in := readReceiptInput(t, h, s, code)
	wire := mustJSON(t, in)
	blocks := in.Result.Content
	if len(blocks) != 3 {
		t.Fatal("expected body, label and image", blocks)
	}
	if _, ok := blocks[2].(mcp.ImageContent); !ok {
		t.Fatal("missing native image")
	}
	for _, test := range []struct {
		name   string
		change func(*receiverInput)
		want   error
	}{
		{"wrong-member", func(i *receiverInput) { i.Target.Member.MembershipID = "generation-B" }, ErrIdentity},
		{"wrong-session", func(i *receiverInput) { i.Target.Execution.Generation += "-other" }, ErrIdentity},
		{"wrong-turn", func(i *receiverInput) { i.Target.Execution.Turn++ }, ErrIdentity},
		{"wrong-work", func(i *receiverInput) { i.Target.Work = rand.Text() }, ErrIdentity},
		{"wrong-call", func(i *receiverInput) { i.Target.NativeCall = "read-2" }, ErrIdentity},
		{"truncated", func(i *receiverInput) {
			i.Result.Content[0] = mcp.NewTextContent(strings.Replace(mcp.GetTextFromContent(i.Result.Content[0]), code, code[:4], 1))
		}, ErrRequest},
		{"replaced", func(i *receiverInput) {
			i.Result.Content[0] = mcp.NewTextContent(strings.Replace(mcp.GetTextFromContent(i.Result.Content[0]), code, "00000000", 1))
		}, ErrRequest},
		{"reordered", func(i *receiverInput) {
			i.Result.Content[1], i.Result.Content[2] = i.Result.Content[2], i.Result.Content[1]
		}, ErrRequest},
		{"duplicate", func(i *receiverInput) { i.Result.Content = append(i.Result.Content, i.Result.Content[2]) }, ErrRequest},
		{"missing-image", func(i *receiverInput) { i.Result.Content = i.Result.Content[:2] }, ErrRequest},
		{"changed-image", func(i *receiverInput) { i.Result.Content[2] = mcp.NewImageContent("b3RoZXI=", "image/png") }, ErrRequest},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			runInputReceiver(t, dir, wire, "accept", test.change)
			if err := reconcileInputReceipt(h.ctx, s, dir); !errors.Is(err, test.want) {
				t.Fatal("wrong decision", err)
			}
			if !errors.Is(s.confirmationError(), inputstream.ErrBusy) || h.list(t).Members[0].ReadThrough != 0 || inspectContinuation(t, s).Pages[0].Evidence != nil {
				t.Fatal("invalid evidence consumed input")
			}
		})
	}
	dir := t.TempDir()
	runInputReceiver(t, dir, wire, "accept", nil)
	valid := s.validate
	s.validate = func(context.Context) error { return ErrIdentity }
	if err := reconcileInputReceipt(h.ctx, s, dir); !errors.Is(err, ErrIdentity) || h.list(t).Members[0].ReadThrough != 0 {
		t.Fatal("receipt bypassed revoked access", err)
	}
	s.validate = valid
	if err := reconcileInputReceipt(h.ctx, s, dir); err != nil || h.list(t).Members[0].ReadThrough != 2 || s.confirmationError() != nil {
		t.Fatal("intact image page", err)
	}
}
