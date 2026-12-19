package room

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/tool"
)

type toolCatalogView struct {
	tool.Definition
	Actions []platform.ActionSpec `json:"actions,omitempty"`
}

func (m *roomManager) toolCatalogViewLocked() []toolCatalogView {
	views := []toolCatalogView{}
	for _, d := range m.toolDefinitions() {
		v := toolCatalogView{Definition: d}
		if caps, err := m.referenceCapabilities(d.Provider); err == nil {
			for _, cap := range caps.Actions {
				if cap.Spec.RequiresAuthorization {
					v.Actions = append(v.Actions, cap.Spec)
				}
			}
			sort.Slice(v.Actions, func(i, j int) bool { return v.Actions[i].Operation < v.Actions[j].Operation })
		}
		views = append(views, v)
	}
	return views
}

type toolFrame struct {
	Stream string `json:"stream"`
	Data   []byte `json:"data,omitempty"`
	Code   int    `json:"code,omitempty"`
}
type toolStream struct {
	mu        sync.Mutex
	w         http.ResponseWriter
	cancel    context.CancelFunc
	limited   bool
	remaining int
}
type toolStreamWriter struct {
	stream *toolStream
	name   string
}

func (w toolStreamWriter) Write(data []byte) (int, error) {
	w.stream.mu.Lock()
	defer w.stream.mu.Unlock()
	// Bound each frame while preserving arbitrary bytes (JSON base64).
	size := len(data)
	if w.stream.limited {
		if size > w.stream.remaining {
			w.stream.cancel()
			return 0, errors.New("tool output exceeded limit; remote result unconfirmed")
		}
		w.stream.remaining -= size
	}
	for len(data) > 0 {
		n := min(len(data), 32<<10)
		if err := json.NewEncoder(w.stream.w).Encode(toolFrame{Stream: w.name, Data: data[:n]}); err != nil {
			w.stream.cancel()
			return 0, err
		}
		if err := http.NewResponseController(w.stream.w).Flush(); err != nil {
			w.stream.cancel()
			return 0, err
		}
		data = data[n:]
	}
	return size, nil
}
func (m *roomManager) serveTools(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/v1/tools/run":
		m.serveToolRun(w, r)
		return
	case "/v1/tools/list", "/v1/tools/skill":
		if r.Method != http.MethodPost {
			w.WriteHeader(405)
			return
		}
		if r.Header.Get("Origin") != "" || r.Header.Get("Sec-Fetch-Mode") != "" {
			writeAPIError(w, ErrIdentity)
			return
		}
		var req toolsRequest
		if !decodeToolRequest(w, r, &req) {
			return
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		if len(req.Args) != 0 || r.URL.Path == "/v1/tools/list" && req.Tool != "" {
			writeAPIError(w, ErrRequest)
			return
		}
		if r.URL.Path != "/v1/tools/skill" && req.Topic != "" {
			writeAPIError(w, invalidField("topic", "only tools skill accepts a topic"))
			return
		}
		if m.managedWorkerLocked(req) {
			writeAPIError(w, managedWorkerToolDenied())
			return
		}
		if err := m.checkToolMemberAdmissionLocked(r.Context(), req, toolDiscoveryRead); err != nil {
			writeAPIError(w, err)
			return
		}
		f, err := m.readToolBindingsLocked(req.RoomIdentity)
		if err != nil {
			writeAPIError(w, err)
			return
		}
		if r.URL.Path == "/v1/tools/skill" {
			if err := m.checkToolEntryLocked(req); err != nil {
				writeAPIError(w, err)
				return
			}
			_, d, err := m.resolveToolBindingLocked(f, req)
			if err == nil {
				if req.Topic == "" {
					if text, ok := m.platformCatalog.ToolText(d.Name, m.config.hostTools.restricted); ok && text.Topics["managed-code"] != "" {
						lead, err := m.managedToolLead(req.RoomIdentity, d.Provider)
						if err != nil {
							writeAPIError(w, err)
							return
						}
						if lead != nil {
							req.Topic = "managed-code"
						}
					}
				}
				data, err := m.entrySkillTopic(d, req.Tool, req.Topic)
				if err == nil {
					w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
					_, _ = w.Write(data)
					return
				}
				if req.Topic != "" {
					writeAPIError(w, invalidField("topic", err.Error()))
					return
				}
			}
			writeAPIError(w, ErrRequest)
			return
		}
		selections, err := m.selectionsLocked(f, req.Caller)
		if err != nil {
			writeAPIError(w, err)
			return
		}
		// Bound but unavailable entries retain their diagnostics. Disabled
		// historical bindings are already excluded by selectionsLocked.
		_ = json.NewEncoder(w).Encode(projectToolSelections(m.platformCatalog, m.config.hostTools.restricted, selections))
		return
	case "/v1/tools/bindings":
		if r.Method != http.MethodGet {
			w.WriteHeader(405)
			return
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		q := r.URL.Query()
		if q.Get("service_epoch") != m.epoch || !validText(q.Get("caller_id")) {
			writeAPIError(w, ErrIdentity)
			return
		}
		f, err := m.readToolBindingsLocked(RoomIdentity{RoomID: q.Get("room_id"), RoomInstance: q.Get("room_instance")})
		if err != nil {
			writeAPIError(w, err)
			return
		}
		// Historical evidence stays on disk, but must not appear enabled after
		// connection rotation or a newly verified account in the same profile.
		platforms, err := m.platforms.Load()
		if err != nil {
			writeAPIError(w, err)
			return
		}
		for i, b := range f.Bindings {
			visible := []platform.CapabilityEvidence{}
			for _, evidence := range b.CapabilityEvidence {
				for _, c := range platforms.Platforms {
					if c.ID != b.PlatformID || c.Generation != b.PlatformGeneration {
						continue
					}
					account, _, err := registry.ResolveAccessAccount(platforms, c)
					if err == nil && evidence.Current(evidence.Kind, platform.AccessContext{Account: account.Identity, CredentialVersion: account.CredentialVersion}, evidence.Target) {
						visible = append(visible, evidence)
					}
				}
			}
			f.Bindings[i].CapabilityEvidence = visible
		}
		// Settings inspect all members; the caller remains the human operator.
		selections := []toolSelection{}
		seenMembers := map[[2]string]bool{}
		for _, b := range f.Bindings {
			key := [2]string{b.AgentID, b.MembershipID}
			if seenMembers[key] {
				continue
			}
			seenMembers[key] = true
			items, e := m.selectionsLocked(f, Caller{ID: b.AgentID, MembershipID: b.MembershipID})
			if e != nil {
				writeAPIError(w, e)
				return
			}
			selections = append(selections, items...)
		}
		_ = json.NewEncoder(w).Encode(struct {
			toolBindingsFile
			Catalog    []toolCatalogView `json:"catalog"`
			Selections []toolSelection   `json:"selections"`
		}{f, m.toolCatalogViewLocked(), selections})
		return
	case "/v1/tools/bind":
		if r.Method != http.MethodPost {
			w.WriteHeader(405)
			return
		}
		var req toolBindingChange
		if !decodeToolRequest(w, r, &req) {
			return
		}
		if req.ExpectedBindingRevision == nil {
			writeAPIError(w, invalidField("expected_binding_revision", "required exact binding observation; explicit 0 means never configured"))
			return
		}
		if err := m.prepareBindingEvidence(r.Context(), &req); err != nil {
			writeAPIError(w, configurationNotApplied(err))
			return
		}
		m.mu.Lock()
		f, pending, err := m.changeToolBindingLocked(r.Context(), req)
		m.mu.Unlock()
		if err == nil {
			ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
			defer cancel()
			if platforms.WaitCalls(ctx, pending) != nil {
				err = ErrBusy
			}
		}
		if err != nil {
			var notApplied *toolChangeNotApplied
			if errors.As(err, &notApplied) {
				err = configurationNotApplied(err)
			}
			writeAPIError(w, err)
			return
		}
		if req.prepared != nil {
			_ = json.NewEncoder(w).Encode(struct {
				toolBindingsFile
				RequestedActions []tool.ActionGrant     `json:"requested_actions"`
				Capabilities     memberCapabilityResult `json:"capabilities"`
				Status           string                 `json:"status"`
			}{f, req.prepared.RequestedActions, req.prepared.Capabilities, map[bool]string{true: "preserved", false: "applied"}[req.prepared.Preserved]})
		} else {
			_ = json.NewEncoder(w).Encode(f)
		}
		return
	default:
		http.NotFound(w, r)
	}
}

func decodeToolRequest(w http.ResponseWriter, r *http.Request, out any) bool {
	data, err := io.ReadAll(io.LimitReader(r.Body, (64<<10)+1))
	if err != nil || len(data) > 64<<10 {
		writeAPIError(w, invalidField("", "request body exceeds limit or could not be read"))
		return false
	}
	// Reject retired contracts by field presence, including explicit zero/null.
	var object map[string]json.RawMessage
	if json.Unmarshal(data, &object) == nil {
		field := ""
		switch out.(type) {
		case *toolBindingChange:
			for key := range object {
				if strings.EqualFold(key, "revision") {
					field = "revision"
				}
			}
		case *platformMemberRequest:
			for key, value := range object {
				if strings.EqualFold(key, "input") {
					var input map[string]json.RawMessage
					_ = json.Unmarshal(value, &input)
					for name := range input {
						if strings.EqualFold(name, "tool_revision") {
							field = "input.tool_revision"
						}
					}
				}
			}
		}
		if field != "" {
			writeAPIError(w, invalidField(field, "Room tool revisions are retired; use expected_binding_revision (optional for Agent absolute intent)"))
			return false
		}
	}
	if err := decodeRequestJSON(string(data), out); err != nil {
		writeAPIError(w, err)
		return false
	}
	if req, ok := out.(*platformMemberRequest); ok {
		if err := validatePlatformMemberRequestFields(r.URL.Path, *req, object); err != nil {
			writeAPIError(w, configurationNotApplied(err))
			return false
		}
	}
	return true
}
func (m *roomManager) serveToolRun(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(405)
		return
	}
	if r.Header.Get("Origin") != "" || r.Header.Get("Sec-Fetch-Mode") != "" {
		writeAPIError(w, ErrIdentity)
		return
	}
	// One bounded JSON line contains only identity, executable name and argv;
	// everything after it is raw stdin. No credential travels over this protocol.
	reader := bufio.NewReaderSize(r.Body, 64<<10)
	line, err := reader.ReadSlice('\n')
	if err != nil {
		writeAPIError(w, ErrRequest)
		return
	}
	var req toolsRequest
	if err = strictToolJSON(line, &req); err != nil {
		writeAPIError(w, ErrRequest)
		return
	}
	if req.Topic != "" {
		writeAPIError(w, invalidField("topic", "only tools skill accepts a topic"))
		return
	}
	controller := http.NewResponseController(w)
	_ = controller.EnableFullDuplex()
	w.Header().Set("Connection", "close")
	req.toolRun = true
	entryCtx, err := m.withToolEntry(r.Context(), req)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	if entry, ok := entryCtx.Value(toolEntryContextKey{}).(toolEntryContext); ok {
		if bind := m.platformCatalog.ToolRuntime(entry.provider); bind != nil {
			m.serveBuiltinTool(w, r.WithContext(entryCtx), req, bind)
			return
		}
	}
	_ = controller.SetReadDeadline(time.Time{})
	_ = controller.SetWriteDeadline(time.Time{})
	m.mu.Lock()
	process, call, ctx, err := m.prepareToolLocked(r.Context(), req)
	m.mu.Unlock()
	if err != nil {
		writeAPIError(w, err)
		return
	}
	defer m.finishPlatformCall(call)
	var toolInput io.Reader = reader
	if m.config.hostTools.restricted {
		// Shared platform calls are bounded, non-interactive requests. Receive
		// the complete input before a CLI can dispatch a remote write.
		_ = controller.SetReadDeadline(time.Now().Add(30 * time.Second))
		body, readErr := io.ReadAll(io.LimitReader(reader, (1<<20)+1))
		if readErr != nil || len(body) > 1<<20 {
			writeAPIError(w, invalidField("stdin", "tool input exceeds 1 MiB or could not be read"))
			return
		}
		toolInput = bytes.NewReader(body)
	}
	if call.account.Authorization.CredentialID != "" {
		useCtx, credential, finish, err := m.acquireSourceAccess(ctx, req.RoomIdentity, call.account, maxOAuthTokenUse)
		if err != nil {
			writeAPIError(w, err)
			return
		}
		defer func() { _ = finish() }()
		ctx = useCtx
		process.Values["token"] = credential.Token.Reveal()
		// The registered process receives only access material, never refresh secrets.
		process.Definition.Environment = cloneToolEnv(process.Definition.Environment)
	}
	stopIO := watchToolIO(ctx, controller)
	defer stopIO()

	// A file descriptor avoids exec's input-copy goroutine waiting forever when
	// the executable exits without consuming interactive stdin.
	input, feed, err := os.Pipe()
	if err != nil {
		writeAPIError(w, ErrRequest)
		return
	}
	defer input.Close()
	defer feed.Close()
	inputDone := make(chan struct{})
	go func() { defer close(inputDone); _, _ = io.Copy(feed, toolInput); _ = feed.Close() }()
	stream := &toolStream{w: w, cancel: call.Cancel, limited: m.config.hostTools.restricted, remaining: 16 << 20}
	process.Input = input
	process.Output = toolStreamWriter{stream, "stdout"}
	process.Error = toolStreamWriter{stream, "stderr"}
	w.Header().Set("Content-Type", "application/x-ndjson")
	// A command may finish before request stdin reaches EOF. Close this duplex
	// connection so a read deadline or unread upload cannot affect a later call.
	w.Header().Set("Connection", "close")
	w.WriteHeader(http.StatusOK)
	_ = controller.Flush()
	code := process.Run(ctx, req.Args)
	_ = input.Close()
	// Stop the request upload even when stdin was never read by the tool.
	_ = controller.SetReadDeadline(time.Now())
	_ = r.Body.Close()
	// The original Call also owns the upload copier. In shared-host mode its
	// bounded in-memory reader is released by closing the process input pipe.
	<-inputDone
	stream.mu.Lock()
	_ = json.NewEncoder(w).Encode(toolFrame{Stream: "exit", Code: code})
	_ = controller.Flush()
	stream.mu.Unlock()
}

// A disconnected or slow reader must not prevent binding revocation and
// shutdown, whether output came from a process or a bounded built-in handler.
func watchToolIO(ctx context.Context, controller *http.ResponseController) func() {
	done, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		select {
		case <-ctx.Done():
			_ = controller.SetReadDeadline(time.Now())
			_ = controller.SetWriteDeadline(time.Now().Add(2 * time.Second))
		case <-done:
		}
	}()
	return func() { close(done); <-stopped }
}
