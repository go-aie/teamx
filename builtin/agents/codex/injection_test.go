package codex

import (
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/go-aie/teamx/agent"
)

func verifyInjected(r io.Reader, id, call, body string, audit bool) error {
	actual, err := injectedBody(r, id, "0.179.0", call, audit)
	if err != nil || actual != body {
		return errProof
	}
	return nil
}

func TestInjectedRecord(t *testing.T) {
	const head = "{\"type\":\"session_meta\",\"payload\":{\"id\":\"thread\",\"cli_version\":\"0.179.0\"}}\n"
	const item = `{"type":"response_item","payload":{"type":"message","id":"call","role":"user","content":[{"type":"input_text","text":"中文🙂\n"}]}}` + "\n"
	const settings = `{"type":"event_msg","payload":{"type":"thread_settings_applied"}}` + "\n"
	proof := func(log string) error {
		return verifyInjected(strings.NewReader(log), "thread", "call", "中文🙂\n", false)
	}
	for _, log := range []string{head + item, head + item + settings} {
		if err := proof(log); err != nil {
			t.Fatal(err)
		}
	}
	image := strings.Replace(item, `}]}`, `},{"type":"input_image","image_url":"data:image/png;base64,YWJj"}]}`, 1)
	page := agent.PageContent{Body: "中文🙂\n", PNG: "YWJj"}
	fake := strings.Replace(item, `\n"`, `\n\u0000`+strings.Split(page.ReceiptBody(), "\x00")[1]+`"`, 1)
	for _, log := range []string{image, item, fake,
		strings.Replace(image, "YWJj", "YWJk", 1),
		strings.Replace(image, "image/png", "image/jpeg", 1),
		strings.Replace(image, "input_image", "input_text", 1),
	} {
		err := verifyInjected(strings.NewReader(head+log), "thread", "call", page.ReceiptBody(), false)
		if (err == nil) != (log == image) {
			t.Errorf("image receipt mismatch %v", err)
		}
	}
	const started = `{"type":"event_msg","payload":{"type":"task_started"}}` + "\n"
	const compacted = `{"type":"compacted","payload":{}}` + "\n"
	const rollback = `{"type":"event_msg","payload":{"type":"thread_rolled_back"}}` + "\n"
	audit := func(log string) error {
		return verifyInjected(strings.NewReader(log), "thread", "call", "中文🙂\n", true)
	}
	working := head + item + settings + started
	if proof(working) == nil || audit(working) != nil {
		t.Fatal("work history may only be audited")
	}
	for _, log := range []string{strings.TrimSuffix(head+item, "\n"), head + compacted + item, working + compacted, working + rollback, working + item, working + settings[:len(settings)-1], working + "{}\n"} {
		if audit(log) == nil || proof(log) == nil {
			t.Error("accepted incomplete or superseded audit record")
		}
	}
	for _, field := range []string{"0.179.0", "thread", "call", "中文", "response_item", "message", "user", "input_text"} {
		if proof(strings.Replace(head+item, field, "other", 1)) == nil {
			t.Fatal("accepted mismatched", field)
		}
	}
	for _, log := range []string{item, head, head + item + item, head + head + item, head + item + "{", head + item + strings.Replace(item, "call", "other", 1), head + item + compacted} {
		if proof(log) == nil {
			t.Error("accepted incomplete, duplicated or superseded evidence")
		}
	}
}

// Measure only the scan of synthetic history. Admission reads the file twice,
// once before the Room proof and once before work.
func BenchmarkInjectedHistory(b *testing.B) {
	const head = `{"type":"session_meta","payload":{"id":"thread","cli_version":"0.179.0"}}` + "\n"
	const item = `{"type":"response_item","payload":{"type":"message","id":"call","role":"user","content":[{"type":"input_text","text":"body"}]}}` + "\n"
	record := `{"type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"` + strings.Repeat("x", 2048) + `"}]}}` + "\n"
	for _, size := range []int{1, 16, 64} {
		b.Run(fmt.Sprintf("%dMiB", size), func(b *testing.B) {
			log := head + strings.Repeat(record, (size<<20)/len(record)) + item
			b.SetBytes(int64(len(log)))
			b.ReportAllocs()
			for b.Loop() {
				if err := verifyInjected(strings.NewReader(log), "thread", "call", "body", false); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestInboxReceipt(t *testing.T) {
	const head = `{"type":"session_meta","payload":{"id":"thread","cli_version":"0.179.0"}}
{"type":"event_msg","payload":{"type":"task_started","turn_id":"turn"}}
`
	const use = `{"type":"response_item","payload":{"type":"function_call","call_id":"native","name":"inbox_read","namespace":"teamx_inbox","arguments":"{\"stream_ref\":\"room\"}","internal_chat_message_metadata_passthrough":{"turn_id":"turn"}}}
`
	const result = `{"type":"response_item","payload":{"type":"function_call_output","call_id":"native","output":[{"type":"input_text","text":"complete"}],"internal_chat_message_metadata_passthrough":{"turn_id":"turn"}}}
`
	const end = `{"type":"event_msg","payload":{"type":"task_complete","turn_id":"turn"}}
`
	const log = head + use + result + end
	const declarations = `{"type":"response_item","payload":{"type":"additional_tools","role":"developer","tools":[]}}` + "\n"
	empty := state{Thread: "thread", Version: "0.179.0"}
	if empty.selectionEnd(strings.NewReader(head+declarations+end), "turn", false) != nil {
		t.Fatal("rejected a notification-only decline")
	}
	for _, bad := range []string{head + declarations + use + end, head + declarations, head + strings.Replace(declarations, "developer", "assistant", 1) + end} {
		if empty.selectionEnd(strings.NewReader(bad), "turn", false) == nil {
			t.Fatal("unverified selection end")
		}
	}
	r := inboxReceipt{Turn: "turn", NativeCall: "native"}
	r.Args.Stream = "room"
	verify := func(data string, audit bool) bool {
		body, err := r.body(strings.NewReader(data), "thread", "0.179.0", audit)
		return err == nil && body == "complete"
	}
	later := log + `{"type":"event_msg","payload":{"type":"task_started","turn_id":"work"}}` + "\n"
	if !verify(log, false) || verify(later, false) || !verify(later, true) {
		t.Fatal("incorrect release boundary")
	}
	v := state{Thread: "thread", Version: "0.179.0", Inbox: &r}
	const startChoice = `{"type":"event_msg","payload":{"type":"task_started","turn_id":"choice"}}` + "\n"
	const endChoice = `{"type":"event_msg","payload":{"type":"task_complete","turn_id":"choice"}}` + "\n"
	if v.selectionEnd(strings.NewReader(log+startChoice+endChoice), "choice", true) != nil {
		t.Fatal("missing selection end")
	}
	for _, bad := range []string{log, log + startChoice, later + startChoice + endChoice, log + startChoice + use + endChoice, log + startChoice + endChoice + use} {
		if v.selectionEnd(strings.NewReader(bad), "choice", true) == nil {
			t.Fatal("released work without an isolated selection end")
		}
	}
	r.WorkTurn = "work"
	startWork := strings.Replace(startChoice, "choice", "work", 1)
	endWork := strings.Replace(endChoice, "choice", "work", 1)
	header, _, _ := strings.Cut(head, "\n")
	header += "\n"
	supplement := header + startWork + endWork + strings.TrimPrefix(log, header)
	if !verify(supplement, false) {
		t.Fatal("rejected adjacent work and read")
	}
	// A crash can leave a complete output and no receive-turn completion.
	interrupted := strings.TrimSuffix(supplement, end)
	if verify(interrupted, false) || verify(interrupted, true) {
		t.Fatal("accepted supplemental output before the receive turn ended")
	}
	for _, prefix := range []string{"", startWork, startChoice + endChoice, startWork + endWork + startChoice + endChoice} {
		if verify(header+prefix+strings.TrimPrefix(log, header), false) {
			t.Fatal("accepted unrelated working turn")
		}
	}
	v.Call = "read"
	v.PendingWork = true
	if v.admitInjection("read", nil) != ErrWorkReleased {
		t.Fatal("reopened work as an unreleased input")
	}
	r.WorkTurn = ""
	other := strings.Replace(result, "native", "other", 1)
	// A completed dynamic tool or an outer exec can contain the full
	// text without a direct, completed model-facing read.
	nested := strings.Replace(other, "function_call_output", "custom_tool_call_output", 1)
	// With the direct namespace enabled, a working turn can contain a
	// genuine Inbox call and full output alongside unrelated local work.
	// Even a normal task_complete cannot make that an isolated receipt.
	const work = `{"type":"response_item","payload":{"type":"custom_tool_call","name":"exec","call_id":"other","internal_chat_message_metadata_passthrough":{"turn_id":"turn"}}}` + "\n"
	aborted := strings.Replace(end, "task_complete", "turn_aborted", 1)
	for _, bad := range []string{
		head + work + nested + use + result + end, head + use + result + work + nested + end,
		head + use + nested + end, head + use + result + aborted, head + use + result + other + end,
		head + use + end, head + result + use + end, head + use + result + result + end,
		strings.TrimSuffix(log, "\n"), log + use, head + use + other + end,
		head + use + other + result + end,
		head + use + strings.Replace(result, `"turn"`, `"other"`, 1) + end,
	} {
		if verify(bad, true) {
			t.Error("accepted incomplete or unrelated result")
		}
	}
	for _, field := range []string{"thread", "0.179.0", "inbox_read", "teamx_inbox", "native", "room", "input_text", "complete"} {
		if verify(strings.Replace(log, field, "wrong", 1), false) {
			t.Error("accepted mismatched", field)
		}
	}
}
