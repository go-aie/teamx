package codex

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-aie/teamx/agent"
)

var ErrWorkReleased = errors.New("Codex work already enabled; reconcile the original operation")

// Only inspect the isolated generation's native store. The public turns view
// omits injected messages. Audit mode is confined to a settled checkpoint.
func (w *worker) rolloutBody(call string, audit bool) (string, error) {
	return w.readRollout(call, audit, io.Discard)
}

// An otherwise valid JSONL file can lose complete lines. Compare the
// settled snapshot before reopening a thread, never while Codex appends.
func (w *worker) checkHistory() error {
	if w.v.HistorySHA256 == "" {
		if w.v.hasMemberPage() || w.v.Selection {
			return errProof
		}
		return nil
	}
	digest, err := w.historyDigest()
	if err != nil || digest != w.v.HistorySHA256 {
		return errProof
	}
	return nil
}

func (w *worker) historyDigest() (string, error) {
	h := sha256.New()
	body, e := w.readRollout(w.v.Call, w.v.Ready, h)
	if e != nil || w.v.hasMemberPage() && hashText(body) != w.v.BodySHA256 {
		return "", errProof
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (w *worker) readRollout(call string, audit bool, digest io.Writer) (string, error) {
	return w.inspectRollout(func(f io.Reader) (string, error) {
		if !w.v.hasMemberPage() && w.v.Selection && call == "" {
			_, err := io.Copy(digest, f)
			return "", err
		}
		if w.v.Inbox != nil {
			if call != w.v.Call {
				return "", errProof
			}
			return w.v.Inbox.body(io.TeeReader(f, digest), w.v.Thread, w.v.Version, audit)
		}
		return injectedBody(io.TeeReader(f, digest), w.v.Thread, w.v.Version, call, audit)
	})
}

func (w *worker) inspectRollout(check func(io.Reader) (string, error)) (string, error) {
	var size int64
	if w.measureScan != nil {
		done := w.measureScan()
		defer func() { done(size) }()
	}
	root, err := os.OpenRoot(filepath.Join(w.dir, "native", "sessions"))
	if err != nil {
		return "", errProof
	}
	defer root.Close()
	paths, err := fs.Glob(root.FS(), "*/*/*/rollout-*.jsonl")
	if err != nil || len(paths) != 1 || !strings.HasSuffix(paths[0], "-"+w.v.Thread+".jsonl") {
		return "", errProof
	}
	info, err := root.Lstat(paths[0])
	if err != nil || !info.Mode().IsRegular() {
		return "", errProof
	}
	if w.v.Rollout != "" && paths[0] != w.v.Rollout {
		return "", errProof
	}
	if w.v.hasMemberPage() && !w.v.More {
		w.v.Rollout = paths[0]
	}
	size = info.Size()
	f, err := root.Open(paths[0])
	if err != nil {
		return "", errProof
	}
	defer f.Close()
	return check(f)
}

// Once work was released, later work records can corroborate past delivery
// only. This mode must never be used to admit a new work turn.
func injectedBody(r io.Reader, id, version, call string, audit bool) (string, error) {
	if id == "" || version == "" || call == "" {
		return "", errProof
	}
	lines := rolloutLines(r)
	var body string
	first, work := true, false
	for lines.Scan() {
		var record struct {
			Type    string
			Payload struct {
				ID, Type, Role string
				Version        string `json:"cli_version"`
				Content        json.RawMessage
			}
		}
		if !utf8.Valid(lines.Bytes()) || json.Unmarshal(lines.Bytes(), &record) != nil {
			return "", errProof
		}
		q := record.Payload
		if first {
			// Bind the history to the installation that opened this generation.
			// Its version alone cannot establish that the records are usable.
			if record.Type != "session_meta" || q.ID != id || q.Version != version {
				return "", errProof
			}
			first = false
			continue
		}
		switch record.Type {
		case "response_item", "event_msg":
			if q.Type == "" || q.Type == "thread_rolled_back" || q.Type == "context_compacted" || q.Type == "compaction" {
				return "", errProof
			}
		case "world_state", "turn_context", "token_usage_record":
		default:
			return "", errProof
		}
		if body != "" {
			if q.ID == call {
				return "", errProof
			}
			if record.Type == "event_msg" && q.Type == "thread_settings_applied" {
				continue
			}
			if !audit {
				return "", errProof
			}
			if record.Type == "event_msg" && q.Type == "task_started" {
				work = true
			}
			if !work {
				return "", errProof
			}
			continue
		}
		if q.ID != call {
			continue
		}
		var content []struct {
			Type, Text string
			Image      string `json:"image_url"`
		}
		if record.Type != "response_item" || q.Type != "message" || q.Role != "user" || json.Unmarshal(q.Content, &content) != nil || len(content) < 1 || len(content) > 2 || content[0].Type != "input_text" || content[0].Text == "" || strings.ContainsRune(content[0].Text, 0) || content[0].Image != "" {
			return "", errProof
		}
		page := agent.PageContent{Body: content[0].Text}
		if len(content) == 2 {
			png, ok := strings.CutPrefix(content[1].Image, pngURL)
			if content[1].Type != "input_image" || content[1].Text != "" || !ok || png == "" {
				return "", errProof
			}
			page.PNG = png
		}
		body = page.ReceiptBody()
	}
	if lines.Err() != nil || body == "" {
		return "", errProof
	}
	return body, nil
}

func injectMessage(s *server, id, call, body string) error {
	return injectContent(s, id, call, agent.PageContent{Body: body})
}

const pngURL = "data:image/png;base64,"

func injectContent(s *server, id, call string, page agent.PageContent) error {
	var r object
	content := []object{{"type": "input_text", "text": page.Body}}
	if page.PNG != "" {
		content = append(content, object{"type": "input_image", "image_url": pngURL + page.PNG})
	}
	msg := object{"type": "message", "role": "user", "id": call, "content": content}
	return s.call("thread/inject_items", object{"threadId": id, "items": []object{msg}}, &r)
}

func (s *server) unsubscribe(id string) error {
	var r struct{ Status string }
	if err := s.call("thread/unsubscribe", object{"threadId": id}, &r); err != nil {
		return err
	}
	if r.Status != "unsubscribed" {
		return errors.New("thread still subscribed")
	}
	return nil
}

// AuditMemberPage only checks a settled checkpoint. It cannot start work.
func AuditMemberPage(dir string, b agent.ExecutionBinding, call, body string, released bool) (string, error) {
	owner, err := lock(dir)
	if err != nil {
		return "", err
	}
	defer owner.Close()
	v, err := read(dir)
	if err != nil {
		return "", err
	}
	if !v.hasMemberPage() || v.Binding != b || v.Assignment != "" || v.Call != call || v.BodySHA256 != hashText(body) || v.Ready != released || v.afterWork() && !released || (v.PendingWork && released) {
		return "", errProof
	}
	w := worker{dir: dir, v: v}
	if e := w.checkHistory(); e != nil {
		return "", errProof
	}
	return hashText(v.Thread), nil
}

func (v state) validDelivery() bool {
	if v.Inbox != nil && (!v.RoomTools || !v.hasMemberPage() || v.Inbox.NativeCall == "" || v.Inbox.Turn == "" || v.Inbox.Args.Stream == "") {
		return false
	}
	if !v.hasMemberPage() {
		return !v.More && !v.AwaitingProof
	}
	if v.Assignment != "" || v.Binding.MembershipID == "" || v.Binding.Probe || v.Version == "" || !sha256Digest.MatchString(v.BodySHA256) {
		return false
	}
	if v.More || v.AwaitingProof {
		return !v.Ready && !v.PendingWork
	}
	return v.Ready != v.PendingWork
}

func (v state) admitInjection(call string, previous *agent.ClosedPage) error {
	if previous != nil {
		// checkHistory still verifies the untouched native record before
		// the next read. A stale receipt cannot replace a different page.
		if !v.hasMemberPage() || v.More || v.Call == call || previous.Call != v.Call || previous.BodySHA256 != v.BodySHA256 {
			return errProof
		}
		return nil
	}
	if v.Call != call {
		if v.AwaitingProof || v.PendingWork {
			return errProof
		}
		return nil
	}
	if v.Ready || v.afterWork() {
		return ErrWorkReleased
	}
	if !v.hasMemberPage() || !v.AwaitingProof && !v.PendingWork {
		return errProof
	}
	return nil
}

func (w *worker) injectPage(s *server, call string, content agent.PageContent) error {
	if err := w.bindPage(call, content, nil); err != nil {
		return err
	}
	start := time.Now()
	err := injectContent(s, w.v.Thread, call, content)
	w.elapsed("inject", start)
	return err
}
func (w *worker) bindPage(call string, content agent.PageContent, read *inboxReceipt) error {
	// Persist before the uncertain RPC. Until this proof is reconciled no
	// different call can overwrite the evidence or submit the page again.
	w.v.Inbox = read
	w.v.PendingWork = false
	w.v.HistorySHA256 = ""
	w.v.Turn, w.v.Call, w.v.BodySHA256 = "", call, hashText(content.ReceiptBody())
	w.v.Ready, w.v.AwaitingProof, w.v.More = false, true, content.More
	return w.save()
}

func (w *worker) beginReceivedWork(ctx context.Context, native thread, call, body, selectionTurn string) error {
	if !w.v.hasMemberPage() || !w.v.validDelivery() || native.ID != w.v.Thread || !w.v.PendingWork || w.v.Call != call || w.v.BodySHA256 != hashText(body) {
		return errProof
	}
	if selectionTurn != "" && w.checkSelectionEnd(selectionTurn, true) != nil {
		return errProof
	}
	actual, e := w.rolloutBody(call, selectionTurn != "")
	if e != nil || actual != body {
		return errProof
	}
	if w.authorize != nil {
		if err := w.authorize(ctx); err != nil {
			return err
		}
	}
	w.v.Rollout = ""
	w.v.PendingWork, w.v.Ready = false, true
	return nil
}

// MemberExit checks a joined minimal turn without opening an app-server.
// The transport request digest covers the operation, generation and input call.
func MemberExit(dir, request string) (agent.ExecutionBinding, error) {
	owner, err := lock(dir)
	if err != nil {
		return agent.ExecutionBinding{}, err
	}
	defer owner.Close()
	v, err := read(dir)
	if err != nil || !sha256Digest.MatchString(request) || v.ExitedRequest != request || !(v.hasMemberPage() && v.Ready || !v.hasMemberPage() && v.Selection) || v.HistorySHA256 == "" {
		return agent.ExecutionBinding{}, errProof
	}
	w := worker{v: v, dir: dir}
	if err = w.checkHistory(); err != nil {
		return agent.ExecutionBinding{}, err
	}
	return v.Binding, nil
}

func rolloutLines(r io.Reader) *bufio.Scanner {
	lines := bufio.NewScanner(r)
	lines.Buffer(nil, 16<<20)
	// ScanLines also returns an unterminated final line, even when a write
	// stopped just after the closing brace.
	lines.Split(func(data []byte, eof bool) (int, []byte, error) {
		if i := bytes.IndexByte(data, '\n'); i >= 0 {
			return i + 1, data[:i], nil
		}
		if eof && len(data) > 0 {
			return 0, nil, errProof
		}
		return 0, nil, nil
	})
	return lines
}
