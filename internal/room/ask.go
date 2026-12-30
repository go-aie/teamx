package room

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/go-aie/teamx/internal/persistence"
)

// Only pending cards accept answers. Results belong to the original user's
// timeline, never to the Room input stream.
type askView struct {
	MemberIdentity
	askQuestion
	OperationID  string     `json:"operation_id"`
	SourceSeq    uint64     `json:"source_seq"`
	SourceAuthor Author     `json:"source_author"`
	CreatedAt    time.Time  `json:"created_at"`
	Purpose      string     `json:"purpose,omitempty"`
	Result       *askResult `json:"result,omitempty"`
}

type askAnswer struct {
	ServiceInfo
	Caller      Caller   `json:"caller"`
	OperationID string   `json:"operation_id"`
	Cancel      bool     `json:"cancel,omitempty"`
	Confirm     *bool    `json:"confirm,omitempty"`
	Choices     []string `json:"choices,omitempty"`
	Secret      string   `json:"secret,omitempty"`
}

type pendingAsk struct {
	view   askView
	input  *inputMCPBinding
	ctx    context.Context
	mu     sync.Mutex
	done   chan struct{}
	result askResult
}

type askRegistry struct {
	mu      sync.Mutex
	pending map[string]*pendingAsk
	results []askView
	path    string
	writer  *persistence.Writer
}

// Keep the private timeline bounded independently of the number of questions
// per message. A display failure must not undo a credential save or repeat it.
const (
	askResultsFile     = "ask-results.json"
	maxAskResults      = 128
	maxAskResultsBytes = 8 << 20
)

func (a *askRegistry) init(dir string) {
	a.path = filepath.Join(dir, askResultsFile)
	var results []askView
	err := readSnapshot(a.path, &results, maxAskResultsBytes)
	if (err != nil && !errors.Is(err, os.ErrNotExist)) || len(results) > maxAskResults {
		slog.Warn("ask results unavailable")
		return
	}
	a.writer = persistence.NewWriter(persistence.DefaultOperations())
	a.results = results
}

func (a *askRegistry) finish(v askView, result askResult) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.pending, v.OperationID)
	// Keep only the question and the validated tool result. Never snapshot
	// the submitted askAnswer, which may contain a secret.
	v.askQuestion = askQuestion{Kind: v.Kind, Question: v.Question}
	v.Purpose = ""
	v.Result = &result
	if len(a.results) == maxAskResults {
		a.results = slices.Delete(a.results, 0, 1)
	}
	a.results = append(a.results, v)
	if a.writer != nil {
		if err := a.writer.Save(a.path, a.results, maxAskResultsBytes); err != nil {
			slog.Warn("could not persist ask results", "operation_id", v.OperationID)
		}
	}
}

// Match the original membership and an already read human message. A refresh
// or a later message must never transfer a pending question to another user.
func askSource(room RoomSnapshot, id MemberIdentity, operator string, seq uint64) (RoomMessage, bool) {
	if room.RoomIdentity != id.RoomIdentity {
		return RoomMessage{}, false
	}
	var through uint64
	for _, m := range room.Members {
		if m.AgentID == id.AgentID && m.MembershipID == id.MembershipID {
			through = m.ReadThrough
			break
		}
	}
	messages := room.Messages
	if seq != 0 {
		if seq <= room.ClearedThrough || seq-room.ClearedThrough > uint64(len(messages)) {
			return RoomMessage{}, false
		}
		end := seq - room.ClearedThrough
		messages = messages[end-1 : end]
	}
	for i := len(messages) - 1; i >= 0; i-- {
		m := messages[i]
		if m.Seq <= through && m.Seq > room.ClearedThrough && (seq == 0 || seq == m.Seq) && m.ordinary() && m.Source == nil && m.Author.Kind == "human" && m.Author.ID == operator && room.deliverable(m, id) {
			return m, true
		}
	}
	return RoomMessage{}, false
}

func (a *askRegistry) views(room RoomSnapshot, operator string) []askView {
	a.mu.Lock()
	defer a.mu.Unlock()
	var views []askView
	include := func(v askView) {
		if v.SourceAuthor.ID != operator || v.SourceSeq == 0 {
			return
		}
		if source, ok := askSource(room, v.MemberIdentity, operator, v.SourceSeq); ok && source.Author == v.SourceAuthor {
			views = append(views, v)
		}
	}
	for _, v := range a.results {
		if v.Result != nil {
			include(v)
		}
	}
	for _, p := range a.pending {
		include(p.view)
	}
	return views
}

func (a *askRegistry) add(p *pendingAsk) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.pending == nil {
		a.pending = make(map[string]*pendingAsk)
	}
	for _, other := range a.pending {
		if other.view.MemberIdentity == p.view.MemberIdentity {
			return false
		}
	}
	a.pending[p.view.OperationID] = p
	return true
}

func (s *service) serveAsk(w http.ResponseWriter, r *http.Request, input *inputMCPBinding, data json.RawMessage) {
	var q askQuestion
	if !input.unified || input.ctx.Err() != nil || s.humanRead == nil || decodeRequestJSON(string(data), &q) != nil || !q.valid() {
		writeAPIError(w, ErrRequest)
		return
	}
	room, err := s.store.LoadRoom()
	if err != nil {
		writeAPIError(w, err)
		return
	}
	id := input.storage.id
	source, ok := askSource(room, id, s.humanRead.operator, 0)
	if !ok {
		writeAPIError(w, invalidField("ask", "read the user's conversation message before asking"))
		return
	}
	op, err := newOpaqueID()
	if err != nil {
		writeAPIError(w, err)
		return
	}
	v := askView{MemberIdentity: id, askQuestion: q, OperationID: "ask." + op, SourceSeq: source.Seq, SourceAuthor: source.Author, CreatedAt: time.Now().UTC()}
	if q.Kind == "credential" {
		if !room.IsDirect || input.credentials == nil {
			writeAPIError(w, invalidField("credential", "this conversation or backend does not support credential requests; never request a secret in chat"))
			return
		}
		info, err := input.credentials.Credential(r.Context(), q.Credential, "")
		if err != nil {
			writeAPIError(w, invalidField("credential", "unavailable for this member or session; never request a secret in chat"))
			return
		}
		if info.Configured {
			_ = json.NewEncoder(w).Encode(askResult{Status: "already_configured"})
			return
		}
		v.Question, v.Purpose = info.Label, info.Purpose
	}
	controller := http.NewResponseController(w)
	_ = controller.SetWriteDeadline(time.Now().Add(askTimeout + 10*time.Second))
	defer func() { _ = controller.SetWriteDeadline(time.Now().Add(15 * time.Second)) }()
	result, err := s.waitForAsk(r.Context(), input, v)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	_ = json.NewEncoder(w).Encode(result)
}

func (s *service) waitForAsk(parent context.Context, input *inputMCPBinding, v askView) (askResult, error) {
	ctx, cancel := context.WithTimeout(parent, askTimeout)
	defer cancel()
	p := &pendingAsk{view: v, input: input, ctx: ctx, done: make(chan struct{})}
	if !s.asks.add(p) {
		return askResult{}, ErrBusy
	}
	s.invalidate("interactions", v.MemberIdentity)
	var turnDone <-chan struct{}
	if input.executionContext != nil {
		turnDone = input.executionContext.Done()
	}
	select {
	case <-ctx.Done():
	case <-input.ctx.Done():
	case <-turnDone:
	case <-p.done:
	}
	// Join a submission already admitted before releasing the input binding.
	p.mu.Lock()
	if p.result.Status == "" {
		p.result.Status = "expired"
	}
	result := p.result
	p.mu.Unlock()
	s.asks.finish(v, result)
	s.invalidate("interactions", v.MemberIdentity)
	return result, nil
}

func (s *service) serveAskAnswer(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(405)
		return
	}
	var a askAnswer
	// Do not echo parsing details from an envelope that may contain a secret.
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	dec.DisallowUnknownFields()
	if dec.Decode(&a) != nil || dec.Decode(new(any)) != io.EOF {
		writeAPIError(w, ErrRequest)
		return
	}
	if a.ServiceInfo != s.info || a.Caller.Kind != "human" || a.Caller.ID != requestOperator(r) || a.Caller.MembershipID != "" {
		writeAPIError(w, ErrIdentity)
		return
	}
	s.asks.mu.Lock()
	p := s.asks.pending[a.OperationID]
	s.asks.mu.Unlock()
	if p == nil || p.view.SourceAuthor != a.Caller.Author {
		writeAPIError(w, ErrIdentity)
		return
	}
	if err := p.answer(r.Context(), a); err != nil {
		writeAPIError(w, err)
		return
	}
	_ = json.NewEncoder(w).Encode(struct{}{})
}

func (p *pendingAsk) answer(ctx context.Context, a askAnswer) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.result.Status != "" || p.ctx.Err() != nil || p.input.ctx.Err() != nil || p.input.checkUpdates(ctx) != nil {
		return ErrConflict
	}
	v := p.view
	room, err := p.input.service.store.LoadRoom()
	if err != nil {
		return err
	}
	if _, ok := askSource(room, v.MemberIdentity, a.Caller.ID, v.SourceSeq); !ok {
		return ErrIdentity
	}
	result, err := v.validateAnswer(a)
	if err != nil {
		return err
	}
	if result.Status == "configured" {
		if !room.IsDirect || p.input.credentials == nil {
			return ErrIdentity
		}
		info, err := p.input.credentials.Credential(p.ctx, v.Credential, a.Secret)
		if err != nil || !info.Configured {
			p.result = askResult{Status: "unknown"}
			close(p.done)
			return ErrConflict
		}
	}
	p.result = result
	close(p.done)
	return nil
}

func (v askView) validateAnswer(a askAnswer) (askResult, error) {
	fields := 0
	for _, set := range []bool{a.Cancel, a.Confirm != nil, len(a.Choices) > 0, a.Secret != ""} {
		if set {
			fields++
		}
	}
	if fields != 1 {
		return askResult{}, ErrRequest
	}
	if a.Cancel {
		return askResult{Status: "cancelled"}, nil
	}
	switch v.Kind {
	case "credential":
		if validText(a.Secret) && len(a.Secret) <= 4096 && !strings.ContainsAny(a.Secret, " \t\r\n\x00") {
			return askResult{Status: "configured"}, nil
		}
	case "confirm":
		if a.Confirm != nil {
			return askResult{Status: "answered", Value: *a.Confirm}, nil
		}
	case "single", "multiple":
		if len(a.Choices) == 0 || len(a.Choices) > len(v.Options) {
			break
		}
		for i, c := range a.Choices {
			if !slices.Contains(v.Options, c) || slices.Contains(a.Choices[:i], c) {
				return askResult{}, ErrRequest
			}
		}
		if v.Kind == "multiple" {
			return askResult{Status: "answered", Value: a.Choices}, nil
		}
		if len(a.Choices) == 1 {
			return askResult{Status: "answered", Value: a.Choices[0]}, nil
		}
	}
	return askResult{}, ErrRequest
}
