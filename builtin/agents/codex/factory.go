package codex

import (
	"bufio"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/membertools"
	"github.com/go-aie/teamx/internal/persistence"
)

//go:embed config.toml
var config string

const Model = "gpt-6.1-sol"

// Older checkpoints stored only the main digest. Their companion was fixed by platform.
var legacyRuntime = map[string]runtimeID{
	"linux/arm64": {
		Binary: "fc56ff3620a5b77ec2514f989311e9fcfd5ecef297d2bd8586fa88fa39ee3511",
		Host:   "0773310dbad6a13077377004ce94bef1d9861ea27b4bb4b94cd9bb9c0fed6fa8",
	},
	"linux/amd64": {
		Binary: "fd1a66f8a2b9da897fab5da8918ed8fa34c821e16ab15c1ecf3dc82dce89d3f4",
		Host:   "306aa18f40b8c03bf9198300eba0bc9f19c59db4303c68a469dfe4fcf4541f31",
	},
	"darwin/arm64": {
		Binary: "0c74a23811249746933bfb63fa345d14486cd88f199701b600ea503466e27532",
		Host:   "80f713bb5e37e794bc2bc9cb3cc33c0919925d76cd745f8911de59d99582d6ff",
	},
	"darwin/amd64": {
		Binary: "d5bad4527864a89b5052b9e688d3ef58c0e06ac0e5f67059446a3836cd5fba7b",
		Host:   "94172f0e01acb246e85108651dbfc929f975a39e973a8bce18bb8790dfd3a952",
	},
}[runtime.GOOS+"/"+runtime.GOARCH]

type factory struct {
	choice, required      Selection
	tools                 []membertools.Definition
	tool                  MemberTool
	updates               agent.CheckRoomUpdate
	authorize             func(context.Context) error
	inject, reuse, images bool
	unifiedDM             bool
	request               string // Optional digest for a minimal member exit receipt.
	send                  func(context.Context, string, string) (string, error)
	measure               func(string, time.Duration)
	measureScan           func() func(int64)
	observeTurn           func(packet, string, string)
	binary, auth          string
	expected              runtimeID
	checkedAccount        string
	bind                  func(agent.Launch) CLI
}

func NewFactory(binary, auth string, bind func(agent.Launch) CLI) agent.Factory {
	return factory{required: DefaultSelection(), binary: binary, auth: auth, bind: bind}
}

type state struct {
	Inbox                                                         *inboxReceipt `json:",omitempty"`
	ToolDigest                                                    string        `json:",omitempty"`
	RoomTools                                                     bool          `json:",omitempty"`
	Thread, Workspace, Account, Assignment, Instructions, Runtime string
	Version, HostDigest                                           string
	Model, ConfigDigest                                           string
	Effort                                                        string `json:",omitempty"`
	// Receipt metadata never substitutes for the Room owner's confirmation.
	Turn, Call, BodySHA256 string
	Ready                  bool
	// A pause may settle the receive process before the first work turn.
	// Recheck the confirmed page on the original thread before enabling tools.
	PendingWork bool
	// An uncertain injection blocks a new call. Preserve the page boundary
	// so that re-confirming a non-final page can never enable work.
	AwaitingProof bool `json:",omitempty"`
	More          bool `json:",omitempty"`
	// Inbox tools remain installed even if the last selection read no page.
	Selection bool `json:",omitempty"`
	// A newly opened session has no native thread until the first receive.
	AwaitingPage bool `json:",omitempty"`
	Binding      agent.ExecutionBinding
	Active       bool
	// Bind each settled history snapshot to the last original page. Only
	// a successful, fully joined minimal turn can reconstruct a lost receipt.
	Rollout       string `json:",omitempty"`
	HistorySHA256 string `json:",omitempty"`
	ExitedRequest string `json:",omitempty"`
}

func read(dir string) (state, error) {
	var v state
	err := persistence.ReadJSON(filepath.Join(dir, "codex.json"), &v, 128<<10)
	if err != nil {
		return v, err
	}
	if v.AwaitingPage && (v.Thread != "" || v.Turn != "" || v.Call != "" || v.BodySHA256 != "" || v.Ready || v.PendingWork) {
		return v, errors.New("inconsistent Codex session before first page")
	}
	if !v.validDelivery() {
		return v, errProof
	}
	v.ConfigDigest = v.selection().sessionConfigDigest(v.ConfigDigest)
	if v.Active || (!v.AwaitingPage && v.Thread == "") || !v.runtimeID().valid() || !v.selection().Valid() || v.ConfigDigest == "" || v.Binding.Generation != filepath.Base(dir) {
		return v, errors.New("Codex session incomplete or execution unsettled; inspect original thread")
	}
	return v, nil
}
func (v state) selection() Selection {
	if v.Effort == "" && v.Model == Model {
		return DefaultSelection()
	}
	return Selection{v.Model, v.Effort}
}

// Both injected messages and direct reads use the member checkpoint.
// Turn stays reserved for the legacy modeled page. Inbox binds its own turn.
func (v state) hasMemberPage() bool { return v.Call != "" && v.Turn == "" }
func hashText(text string) string   { return fmt.Sprintf("%x", sha256.Sum256([]byte(text))) }
func settledState(dir string) (state, error) {
	owner, err := lock(dir)
	if err != nil {
		return state{}, err
	}
	defer owner.Close()
	return read(dir)
}
func (f factory) CheckResume(dir string) error {
	v, err := settledState(dir)
	if err != nil {
		return err
	}
	if e := f.checkDelivery(v); e != nil {
		return e
	}
	return v.runtimeID().check(f.binary)
}

// A settled generation can be retired after uninstalling its runtime.
func (factory) CheckReset(dir string) error {
	_, err := settledState(dir)
	return err
}

// Older RoomTools snapshots registered exactly room-text/v1. Any other
// registration must match the original native thread, including schemas.
func (f factory) toolDigest() string {
	if f.tool == nil || slices.Equal(f.tools, membertools.RoomTextV1()) {
		return ""
	}
	if f.unifiedDM {
		raw, _ := json.Marshal([]any{f.tools, inboxTools()})
		return hashText(string(raw))
	}
	raw, _ := json.Marshal(f.tools)
	return hashText(string(raw))
}
func (f factory) checkDelivery(v state) error {
	if f.required != (Selection{}) && v.selection() != f.required {
		return errors.New("Codex session model or reasoning effort changed")
	}
	if v.ToolDigest != f.toolDigest() {
		return errProof
	}
	if v.RoomTools != (f.tool != nil) || v.Call != "" && v.hasMemberPage() != f.inject {
		return errProof
	}
	return nil
}
func (f factory) CheckResumeConfig(l agent.Launch) error {
	v, e := read(l.StateDir)
	if e != nil {
		return e
	}
	if l.ExecutionBinding != v.Binding || l.Workspace != v.Workspace || l.ToolEnv["TEAMX_ASSIGNMENT_ID"] != v.Assignment || l.Instructions != v.Instructions {
		return errors.New("Codex frozen session changed")
	}
	return f.checkDelivery(v)
}
func (v state) runtimeID() runtimeID {
	if v.Version == "" && v.HostDigest == "" && v.Runtime == legacyRuntime.Binary {
		return runtimeID{v.Runtime, legacyRuntime.Host, "0.178.0"}
	}
	return runtimeID{v.Runtime, v.HostDigest, v.Version}
}

// LoginChanged compares only the credentials the isolated app-server can
// use. Expiry invalidates the snapshot even if the file was never rewritten.
func LoginChanged(path string) func() bool {
	f := factory{auth: path}
	digest := func() [sha256.Size]byte {
		data, _, _ := f.login()
		return sha256.Sum256(data)
	}
	initial := digest()
	return func() bool { return digest() != initial }
}

func (f factory) login() ([]byte, string, error) {
	if !filepath.IsAbs(f.auth) {
		return nil, "", ErrLogin
	}
	var login struct {
		LastRefresh string `json:"last_refresh"`
		Mode        string `json:"auth_mode"`
		Tokens      struct {
			Account    string          `json:"account_id"`
			Provenance json.RawMessage `json:"oauth_provenance"`
			Owner      string          `json:"login_owner_id"`
			Access     string          `json:"access_token"`
			ID         string          `json:"id_token"`
			Refresh    string          `json:"refresh_token"`
		} `json:"tokens"`
	}
	data, e := os.ReadFile(f.auth)
	if e != nil || json.Unmarshal(data, &login) != nil || login.Mode != "chatgpt" || login.Tokens.Account == "" || login.Tokens.Access == "" {
		return nil, "", ErrLogin
	}
	if accessExpired(login.Tokens.Access, time.Now()) {
		return nil, "", fmt.Errorf("Codex 登录凭据已过期，%w", ErrLogin)
	}
	login.Tokens.Refresh = ""
	data, e = json.Marshal(login)
	return data, fmt.Sprintf("%x", sha256.Sum256([]byte(login.Tokens.Account))), e
}

// The isolated app-server never receives a refresh token. Use exp only to
// reject an expired credential, never to authorize one. Opaque tokens and
// account identity are still verified by Codex.
func accessExpired(token string, now time.Time) bool {
	_, tail, ok := strings.Cut(token, ".")
	if !ok {
		return false
	}
	payload, signature, ok := strings.Cut(tail, ".")
	if !ok || signature == "" || strings.Contains(signature, ".") {
		return false
	}
	data, err := base64.RawURLEncoding.DecodeString(payload)
	var claims struct {
		Exp *int64 `json:"exp"`
	}
	return err == nil && json.Unmarshal(data, &claims) == nil && claims.Exp != nil && *claims.Exp <= now.Unix()
}

type worker struct {
	inbox    bool
	activity atomic.Pointer[turnActivity]
	observe  func()
	factory
	v       state
	dir     string
	cli     CLI
	timeout time.Duration
	writer  *persistence.Writer
	owner   *os.File
	pending int
}

func (w *worker) save() error { return w.writer.Save(filepath.Join(w.dir, "codex.json"), w.v, 128<<10) }
func (f factory) Open(ctx context.Context, l agent.Launch, resume bool) (agent.Component, error) {
	id := f.expected
	if id.Binary == "" {
		var err error
		id, err = inspect(ctx, f.binary)
		if err != nil {
			return nil, err
		}
	} else if e := id.check(f.binary); e != nil {
		return nil, e
	}
	assignment := l.ToolEnv["TEAMX_ASSIGNMENT_ID"] != ""
	workerBound := assignment && f.bind != nil && f.send == nil && f.tool == nil
	memberBound := !assignment && f.bind == nil && (f.send != nil || f.tool != nil) && !l.ExecutionBinding.Probe && l.ExecutionBinding.MembershipID != ""
	if (f.inject || f.reuse) && !memberBound {
		return nil, errors.New("Codex optimized input requires a bound member")
	}
	if !filepath.IsAbs(l.Workspace) || !filepath.IsAbs(l.StateDir) || l.ExecutionBinding.Generation != filepath.Base(l.StateDir) || (!workerBound && !memberBound) {
		return nil, errors.New("Codex requires an isolated workspace and a bound execution")
	}
	real, e := filepath.EvalSymlinks(l.Workspace)
	if e != nil {
		return nil, e
	}
	private, e := filepath.EvalSymlinks(filepath.Dir(l.StateDir))
	if e != nil {
		return nil, e
	}
	if rel, e := filepath.Rel(real, private); e != nil || filepath.IsLocal(rel) {
		return nil, errors.New("Codex state must be outside workspace")
	}
	_, account, e := f.login()
	if e != nil {
		return nil, e
	}
	if f.checkedAccount != "" && account != f.checkedAccount {
		return nil, errors.New("Codex account changed since preflight")
	}
	w := &worker{factory: f, observe: l.ObserveActivity, dir: l.StateDir, timeout: l.TurnTimeout, writer: persistence.NewWriter(persistence.DefaultOperations())}
	if f.bind != nil {
		w.cli = f.bind(l)
	}
	if w.timeout <= 0 {
		w.timeout = 5 * time.Minute
	}
	choice := f.choice
	if !resume {
		if choice == (Selection{}) {
			choice = DefaultSelection()
		}
		if !choice.Valid() || f.required != (Selection{}) && choice != f.required {
			return nil, errors.New("Codex model or reasoning effort differs from preflight")
		}
		if e = os.Mkdir(w.dir, 0700); e != nil {
			return nil, e
		}
	}
	w.owner, e = lock(w.dir)
	if e != nil {
		return nil, e
	}
	retained := false
	defer func() {
		if !retained {
			w.owner.Close()
		}
	}()
	if resume {
		if e = f.CheckResumeConfig(l); e != nil {
			return nil, e
		}
		w.v, e = read(w.dir)
		if e != nil {
			return nil, e
		}
		if w.v.runtimeID() != id {
			return nil, errors.New("Codex installation changed, restore the original package to resume")
		}
		if w.v.Account != account {
			return nil, errors.New("Codex login changed")
		}
		retained = true
		return w, nil
	}
	w.v = state{ToolDigest: f.toolDigest(), RoomTools: f.tool != nil, Workspace: l.Workspace, Assignment: l.ToolEnv["TEAMX_ASSIGNMENT_ID"], Binding: l.ExecutionBinding, Account: account, Instructions: l.Instructions, Runtime: id.Binary, HostDigest: id.Host, Version: id.Version, Model: choice.Model, Effort: choice.Effort, ConfigDigest: hashText(choice.config(newSessionConfig())), AwaitingPage: true}
	if e = w.save(); e != nil {
		return nil, e
	}
	retained = true
	return w, nil
}

// Only the app-server inherits host network settings. Task commands use
// the separate shell_environment_policy in config.toml.
func appServerEnv(ctx context.Context, dir, home string) []string {
	env := []string{"PATH=/usr/bin:/bin", "HOME=" + dir, "CODEX_HOME=" + home}
	explicit, noProxy := false, false
	for _, key := range []string{
		"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY",
		"http_proxy", "https_proxy", "all_proxy", "no_proxy",
		"SSL_CERT_FILE", "SSL_CERT_DIR",
	} {
		if value := os.Getenv(key); value != "" {
			env = append(env, key+"="+value)
			switch strings.ToUpper(key) {
			case "NO_PROXY":
				noProxy = true
			case "HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY":
				explicit = true
			}
		}
	}
	if !explicit {
		env = append(env, systemProxy(ctx, noProxy)...)
	}
	return env
}

func (w *worker) appServerSettings(ctx context.Context, home string) (string, []string, error) {
	settings := config
	if w.usesFrameworkPython() {
		settings = pythonConfig()
	}
	settings = w.v.selection().config(settings)
	if w.tool != nil || w.inbox {
		settings = strings.Replace(settings, "[features]", "[features]\nshell_tool=false\nunified_exec=false\nimage_generation=false\nview_image=false", 1)
	}
	if w.unifiedDM || w.inbox || w.updates != nil {
		settings += "\n[features.code_mode]\nenabled=true\ndirect_only_tool_namespaces=[\"" + inboxNamespace + "\"]\n"
	}
	env := appServerEnv(ctx, w.dir, home)
	if runtime.GOOS == "linux" {
		// bwrap re-execs the pinned executable via Codex's arg0 helper.
		// Grant that file alone, never its parent or CODEX_HOME.
		real, err := filepath.EvalSymlinks(w.binary)
		if err != nil {
			return "", nil, err
		}
		path, err := json.Marshal(real)
		if err != nil {
			return "", nil, err
		}
		settings = strings.Replace(settings, `"`+pythonFramework+`" = "read"`+"\n", "", 1)
		settings = strings.ReplaceAll(settings, `":minimal" = "read"`, string(path)+` = "read"
":minimal" = "read"`)
		// Codex refuses to create helpers when its home is under TMPDIR.
		tmp := filepath.Join(home, "temp")
		if err := os.MkdirAll(tmp, 0700); err != nil {
			return "", nil, err
		}
		env = append(env, "TMPDIR="+tmp)
	}
	return settings, env, nil
}

func (w *worker) withServer(ctx context.Context, fn func(*server) error) error {
	if !w.v.AwaitingPage || w.v.Thread != "" || !w.usesFrameworkPython() {
		return w.runServer(ctx, fn)
	}
	// Probe before creating a thread. Only a failed optional interpreter
	// can select the original PATH, never a failed RPC or unsettled server.
	fallback := false
	err := w.runServer(ctx, func(s *server) error {
		ok, err := probePython(s)
		if err != nil {
			return err
		}
		if !ok {
			fallback = true
			return nil
		}
		return fn(s)
	})
	if err != nil || !fallback {
		return err
	}
	w.v.ConfigDigest = hashText(w.v.selection().config(config))
	if err := w.save(); err != nil {
		return err
	}
	return w.runServer(ctx, fn)
}

func (w *worker) runServer(ctx context.Context, fn func(*server) error) (err error) {
	if err := w.v.runtimeID().check(w.binary); err != nil {
		return err
	}
	data, account, e := w.login()
	if e != nil {
		return e
	}
	if account != w.v.Account {
		return errors.New("Codex account unavailable or changed")
	}
	home := filepath.Join(w.dir, "native")
	if e = os.MkdirAll(home, 0700); e != nil {
		return e
	}
	settings, env, e := w.appServerSettings(ctx, home)
	if e != nil {
		return e
	}
	if e = os.WriteFile(filepath.Join(home, "config.toml"), []byte(settings), 0600); e != nil {
		return e
	}
	auth := filepath.Join(home, "auth.json")
	if e = os.WriteFile(auth, data, 0600); e != nil {
		return e
	}
	defer func() { err = errors.Join(err, os.Remove(auth)) }()
	return w.serve(ctx, env, func(s *server, _ int) error {
		s.loginDigest = sha256.Sum256(data)
		return fn(s)
	})
}

func (w *worker) serve(ctx context.Context, env []string, fn func(*server, int) error) (err error) {
	started := time.Now()
	cmd := exec.CommandContext(ctx, w.binary, "app-server")
	group(cmd)
	cmd.Dir = w.v.Workspace
	cmd.Env = env
	in, e := cmd.StdinPipe()
	if e != nil {
		return e
	}
	defer in.Close()
	out, e := cmd.StdoutPipe()
	if e != nil {
		return e
	}
	defer out.Close()
	killGroup := cmd.Cancel
	var finished chan struct{}
	if w.v.Assignment != "" && (w.v.PendingWork || w.v.Ready) {
		// Native terminals can be in other process groups. On cancellation
		// give the writable app-server a chance to close them on stdin EOF.
		// A stuck server (or inherited stdout) must not block the reader.
		finished = make(chan struct{})
		cmd.Cancel = func() error {
			_ = in.Close()
			select {
			case <-finished:
				return nil
			case <-time.After(time.Second):
				return killGroup()
			}
		}
	}
	if e = cmd.Start(); e != nil {
		return e
	}
	s := &server{in: in, lines: bufio.NewScanner(out), observeTurn: w.observeTurn}
	defer func() {
		if finished != nil {
			close(finished)
		}
		_ = killGroup()
		_ = cmd.Wait()
		if w.v.Binding.Probe && ctx.Err() == context.DeadlineExceeded {
			err = probeTimeout(s.lastMethod)
		} else {
			err = errors.Join(err, ctx.Err())
		}
		if !settled(cmd.Process.Pid) {
			// Close may retry a group check, but that cannot settle a
			// missing command exit from another process group.
			if !errors.Is(err, ErrPending) {
				w.pending = cmd.Process.Pid
			}
			err = errors.Join(err, ErrPending)
		}
	}()
	s.lines.Buffer(nil, 16<<20)
	var response object
	if e = s.call("initialize", object{"clientInfo": object{"name": "teamx", "version": "1"}, "capabilities": object{"experimentalApi": true}}, &response); e != nil {
		return e
	}
	if e = s.send(object{"method": "initialized", "params": object{}}); e != nil {
		return e
	}
	if w.measure != nil {
		w.measure("startup", time.Since(started))
	}
	return fn(s, cmd.Process.Pid)
}

func sendTool() object {
	return object{"type": "function", "name": membertools.Send, "description": membertools.SendDescription, "inputSchema": object{"type": "object", "properties": object{"text": object{"type": "string"}}, "required": []string{"text"}, "additionalProperties": false}}
}

func (w *worker) attach(s *server, profile string) (thread, error) {
	if w.tool != nil {
		if len(w.tools) == 0 {
			return thread{}, errors.New("missing member tools")
		}
		tools := make([]object, 0, len(w.tools))
		titles := make(map[string]string, len(w.tools))
		for _, d := range w.tools {
			if d.Name == "" || d.Name == "collaboration" || d.Title == "" || titles[d.Name] != "" {
				return thread{}, errors.New("invalid or duplicate member tool")
			}
			titles[d.Name] = d.Title
			tools = append(tools, object{"type": "function", "name": d.Name, "description": d.Description, "inputSchema": json.RawMessage(d.Schema)})
		}
		// Resumed threads keep their native registration. Enforce the same
		// host-selected set on callbacks even when no tools go over the wire.
		// Dynamic tools can only be registered at thread creation. A later
		// batch may need a read even when the first request was injected.
		// Only receiveInbox installs the callback, never a work turn.
		if w.unifiedDM || w.inbox || w.inject && w.reuse && slices.Equal(w.tools, membertools.RoomTextV1()) {
			tools = append(tools, inboxTools())
		}
		s.memberTitles = titles
		// Recheck read-only permissions even when resuming a formerly
		// writable thread. Work enables Room callbacks on this same sandbox.
		return w.attachTools(s, "receive", tools)
	}
	if w.send != nil {
		return w.attachTools(s, profile, []object{sendTool()})
	}
	return w.attachTools(s, profile, []object{{
		"type": "function", "name": "collaboration",
		"description": "Bound TeamX collaboration CLI. Pass args after collaboration, and JSON input as stdin. Available only after host confirmation.",
		"inputSchema": object{
			"type": "object",
			"properties": object{
				"args":  object{"type": "array", "items": object{"type": "string"}},
				"stdin": object{"type": "string"},
			},
			"required": []string{"args"}, "additionalProperties": false,
		},
	}})
}

func (w *worker) attachTools(s *server, profile string, tools []object) (thread, error) {
	var r struct {
		Thread                                    thread
		Model, ModelProvider, Cwd, ApprovalPolicy string
		ActivePermissionProfile                   struct{ ID string }
		Sandbox                                   struct {
			Type                                                string
			NetworkAccess, ExcludeSlashTmp, ExcludeTmpdirEnvVar *bool
			WritableRoots                                       []string
		}
	}
	var account struct{ Account struct{ Type string } }
	// Discovery can finish after the server's first read times out.
	// Retry only that read on the same process, before starting or resuming a thread.
	readAccount := func() error { return s.call("account/read", object{"refreshToken": false}, &account) }
	start := time.Now()
	err := readAccount()
	if errors.Is(err, errRoutingTimeout) {
		if w.measure != nil {
			w.measure("account_retry", time.Since(start))
		}
		err = readAccount()
	}
	if err != nil {
		return thread{}, err
	}
	if w.measure != nil {
		w.measure("account", time.Since(start))
	}
	if account.Account.Type != "chatgpt" {
		return thread{}, ErrLogin
	}
	method := "thread/start"
	params := object{"cwd": w.v.Workspace, "permissions": profile, "approvalPolicy": "never", "developerInstructions": w.v.Instructions}
	if w.v.Thread != "" {
		method = "thread/resume"
		params["threadId"] = w.v.Thread
	} else if len(tools) > 0 {
		params["dynamicTools"] = tools
	}
	start = time.Now()
	if e := s.call(method, params, &r); e != nil {
		return thread{}, e
	}
	if w.measure != nil {
		w.measure("thread", time.Since(start))
	}
	b := r.Sandbox
	cwd, e := filepath.EvalSymlinks(r.Cwd)
	want, _ := filepath.EvalSymlinks(w.v.Workspace)
	if e != nil || cwd != want || r.Thread.ID == "" || w.v.Thread != "" && w.v.Thread != r.Thread.ID || r.Model != w.v.Model || r.ModelProvider != "openai" || r.ApprovalPolicy != "never" || r.ActivePermissionProfile.ID != profile || b.NetworkAccess == nil || *b.NetworkAccess || len(b.WritableRoots) != 0 || profile == "receive" && b.Type != "readOnly" || profile == "worker" && (b.Type != "workspaceWrite" || b.ExcludeSlashTmp == nil || !*b.ExcludeSlashTmp || b.ExcludeTmpdirEnvVar == nil || !*b.ExcludeTmpdirEnvVar) {
		return thread{}, errors.New("Codex thread, model or sandbox mismatch")
	}
	var mcp struct {
		Data       []object
		NextCursor string
	}
	if e = s.call("mcpServerStatus/list", object{}, &mcp); e != nil || len(mcp.Data) > 0 || mcp.NextCursor != "" {
		return thread{}, errors.New("unexpected Codex MCP configuration")
	}
	var flags struct {
		Data []struct {
			Name    string
			Enabled bool
		}
		NextCursor string
	}
	if e = s.call("experimentalFeature/list", object{"threadId": r.Thread.ID, "limit": 500}, &flags); e != nil || flags.NextCursor != "" {
		return thread{}, errors.New("cannot verify Codex features")
	}
	disabled := map[string]bool{}
	for _, f := range flags.Data {
		disabled[f.Name] = !f.Enabled
	}
	for _, name := range []string{"apps", "plugins", "hooks", "remote_plugin"} {
		if !disabled[name] {
			return thread{}, errors.New("unexpected Codex feature: " + name)
		}
	}
	return r.Thread, nil
}
func (w *worker) SupportsImages() bool {
	return w.inject && w.tool != nil && w.images && w.v.Model == w.choice.Model && slices.Equal(w.tools, membertools.RoomMaterialsV1())
}

func (w *worker) Close(ctx context.Context) error {
	if w.owner == nil {
		return nil
	}
	if w.pending != 0 {
		if !settled(w.pending) {
			return ErrPending
		}
		w.pending = 0
		w.v.Active = false
		if e := w.save(); e != nil {
			return e
		}
	}
	err := w.owner.Close()
	w.owner = nil
	return err
}

var ErrPending = fmt.Errorf("Codex process or command %w", agent.ErrExitPending)
