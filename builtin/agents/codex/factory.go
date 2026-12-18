package codex

import (
	"bufio"
	"context"
	"crypto/rand"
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
	"strings"
	"sync/atomic"
	"time"

	"github.com/go-aie/teamx/agent"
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
	binary, auth   string
	expected       runtimeID
	checkedAccount string
	bind           func(agent.Launch) CLI
}

func NewFactory(binary, auth string, bind func(agent.Launch) CLI) agent.Factory {
	return factory{binary: binary, auth: auth, bind: bind}
}
func (f factory) OpenSession(ctx context.Context, h agent.Host, resume bool) (*agent.Session, error) {
	return agent.OpenSession(ctx, f, h, resume)
}
func (factory) Reference(h agent.Checkpoints, id agent.MemberIdentity, path string) (agent.Reference, bool, error) {
	return agent.SessionReference(h, id, path)
}

type state struct {
	Thread, Workspace, Account, Assignment, Instructions, Runtime string
	Version, HostDigest                                           string
	Model, ConfigDigest                                           string
	// Receipt metadata never substitutes for the Room owner's confirmation.
	Turn, Call, BodySHA256 string
	Ready                  bool
	// A pause may settle the receive process before the first work turn.
	// Recheck the confirmed page on the original thread before enabling tools.
	PendingWork bool
	// A newly opened session has no native thread until the first formal page.
	AwaitingPage bool `json:",omitempty"`
	Binding      agent.ExecutionBinding
	Active       bool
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
	if v.Active || (!v.AwaitingPage && v.Thread == "") || !v.runtimeID().valid() || v.Model != Model || !validConfigDigest(v.ConfigDigest) || v.Binding.Generation != filepath.Base(dir) {
		return v, errors.New("Codex session incomplete or execution unsettled; inspect original thread")
	}
	return v, nil
}
func hashText(text string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(text))) }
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
	return v.runtimeID().check(f.binary)
}

// A settled generation can be retired after uninstalling its runtime.
func (factory) CheckReset(dir string) error {
	_, err := settledState(dir)
	return err
}
func (f factory) CheckResumeConfig(l agent.Launch) error {
	v, e := read(l.StateDir)
	if e != nil {
		return e
	}
	if l.ExecutionBinding != v.Binding || l.Workspace != v.Workspace || l.ToolEnv["TEAMX_ASSIGNMENT_ID"] != v.Assignment || l.Instructions != v.Instructions {
		return errors.New("Codex frozen session changed")
	}
	return nil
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
	if !filepath.IsAbs(l.Workspace) || !filepath.IsAbs(l.StateDir) || l.ExecutionBinding.Generation != filepath.Base(l.StateDir) || l.ToolEnv["TEAMX_ASSIGNMENT_ID"] == "" || f.bind == nil {
		return nil, errors.New("Codex requires bound local assignment")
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
	w := &worker{factory: f, observe: l.ObserveActivity, dir: l.StateDir, timeout: l.TurnTimeout, cli: f.bind(l), writer: persistence.NewWriter(persistence.DefaultOperations())}
	if w.timeout <= 0 {
		w.timeout = 5 * time.Minute
	}
	if !resume {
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
	w.v = state{Workspace: l.Workspace, Assignment: l.ToolEnv["TEAMX_ASSIGNMENT_ID"], Binding: l.ExecutionBinding, Account: account, Instructions: l.Instructions, Runtime: id.Binary, HostDigest: id.Host, Version: id.Version, Model: Model, ConfigDigest: hashText(newSessionConfig()), AwaitingPage: true}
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
	w.v.ConfigDigest = hashText(config)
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
	if e = cmd.Start(); e != nil {
		return e
	}
	s := &server{in: in, lines: bufio.NewScanner(out)}
	defer func() {
		_ = cmd.Cancel()
		_ = cmd.Wait()
		if w.v.Binding.Probe && ctx.Err() == context.DeadlineExceeded {
			err = probeTimeout(s.lastMethod)
		} else {
			err = errors.Join(err, ctx.Err())
		}
		if !settled(cmd.Process.Pid) {
			w.pending = cmd.Process.Pid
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
	return fn(s)
}
func (w *worker) attach(s *server, profile string) (thread, error) {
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
	err := readAccount()
	if errors.Is(err, errRoutingTimeout) {
		err = readAccount()
	}
	if err != nil {
		return thread{}, err
	}
	if account.Account.Type != "chatgpt" {
		return thread{}, ErrLogin
	}
	method := "thread/start"
	params := object{"cwd": w.v.Workspace, "permissions": profile, "approvalPolicy": "never", "developerInstructions": w.v.Instructions}
	if w.v.Thread != "" {
		method = "thread/resume"
		params["threadId"] = w.v.Thread
	} else {
		params["dynamicTools"] = []object{{"type": "function", "name": "collaboration", "description": "Bound TeamX collaboration CLI. Pass args after collaboration, and JSON input as stdin. Available only after host confirmation.", "inputSchema": object{"type": "object", "properties": object{"args": object{"type": "array", "items": object{"type": "string"}}, "stdin": object{"type": "string"}}, "required": []string{"args"}, "additionalProperties": false}}}
	}
	if e := s.call(method, params, &r); e != nil {
		return thread{}, e
	}
	b := r.Sandbox
	cwd, e := filepath.EvalSymlinks(r.Cwd)
	want, _ := filepath.EvalSymlinks(w.v.Workspace)
	if e != nil || cwd != want || r.Thread.ID == "" || w.v.Thread != "" && w.v.Thread != r.Thread.ID || r.Model != Model || r.ModelProvider != "openai" || r.ApprovalPolicy != "never" || r.ActivePermissionProfile.ID != profile || b.NetworkAccess == nil || *b.NetworkAccess || len(b.WritableRoots) != 0 || profile == "receive" && b.Type != "readOnly" || profile == "worker" && (b.Type != "workspaceWrite" || b.ExcludeSlashTmp == nil || !*b.ExcludeSlashTmp || b.ExcludeTmpdirEnvVar == nil || !*b.ExcludeTmpdirEnvVar) {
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
func (*worker) SupportsImages() bool { return false }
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

var ErrPending = errors.New("Codex process group still active")

func (w *worker) RunPrompt(ctx context.Context, p []agent.ContentBlock) (agent.TurnResult, error) {
	return w.RunPage(ctx, p, nil)
}
func (w *worker) RunPage(ctx context.Context, p []agent.ContentBlock, page *agent.RoomPage) (r agent.TurnResult, err error) {
	if w.owner == nil || w.pending != 0 || w.v.Active {
		return r, errors.New("Codex session unavailable")
	}
	a := &turnActivity{observe: w.observe}
	w.activity.Store(a)
	defer w.activity.Store(nil)
	ctx, cancel := context.WithTimeout(ctx, w.timeout)
	defer cancel()
	var prompt strings.Builder
	for _, b := range p {
		if b.Type != "text" {
			return r, errors.New("Codex requires text input")
		}
		prompt.WriteString(b.Text)
		prompt.WriteString("\n")
	}
	if page == nil && !w.v.Ready && !w.v.PendingWork {
		return r, errProof
	}
	if page != nil {
		if page.Confirm == nil || page.Call == "" || page.Read == nil {
			return r, errProof
		}
		w.v.Ready, w.v.PendingWork = false, false
	}
	w.v.Active = true
	if err = w.save(); err != nil {
		return r, err
	}
	defer func() {
		if w.pending == 0 {
			w.v.Active = false
			err = errors.Join(err, w.save())
		}
	}()
	id := w.v.Thread
	if page != nil {
		var turn string
		var content agent.PageContent
		err = w.withServer(ctx, func(s *server) error {
			native, e := w.attach(s, "receive")
			if e != nil {
				return e
			}
			if w.v.AwaitingPage {
				// Persist the native identity before sending input. An interrupted
				// turn may only be recovered against this exact thread.
				id = native.ID
				w.v.Thread, w.v.AwaitingPage = id, false
				if e = w.save(); e != nil {
					return e
				}
			}
			content, e = page.Read(ctx)
			if e != nil {
				return e
			}
			if content.Body == "" {
				return errProof
			}
			turn, _, e = s.run(ctx, id, "receive", page.Call, content.Body, nil)
			return e
		})
		if err != nil {
			return r, err
		}
		err = w.withServer(ctx, func(s *server) error {
			var read struct{ Thread thread }
			if e := s.call("thread/read", object{"threadId": id, "includeTurns": true}, &read); e != nil {
				return e
			}
			return w.confirmPage(ctx, read.Thread, turn, page, content)
		})
		if err != nil || content.More {
			return r, err
		}
	}
	err = w.withServer(ctx, func(s *server) error {
		native, e := w.attach(s, "worker")
		if e != nil {
			return e
		}
		if e = w.v.beginWork(native); e != nil {
			return e
		}
		if e := w.save(); e != nil {
			return e
		}
		s.activity = a
		_, result, e := s.run(ctx, id, "worker", rand.Text(), "Host confirmed input. Work is now enabled.\n"+prompt.String(), w.cli)
		r = result
		snapshot := a.snapshot()
		r.Events, r.EventsTruncated = snapshot.Events, snapshot.EventsTruncated
		return e
	})
	return r, err
}

func (w *worker) confirmPage(ctx context.Context, native thread, turn string, page *agent.RoomPage, content agent.PageContent) error {
	if err := native.verify(w.v.Thread, turn, page.Call, content.Body); err != nil {
		return err
	}
	w.v.Turn, w.v.Call, w.v.BodySHA256 = turn, page.Call, hashText(content.Body)
	if err := w.save(); err != nil {
		return err
	}
	if err := page.Confirm(ctx, page.Call, content.Body); err != nil {
		return err
	}
	w.v.PendingWork = !content.More
	return nil
}

func (v *state) beginWork(native thread) error {
	if v.PendingWork {
		body, err := native.receipt(v.Thread, v.Turn, v.Call)
		if err != nil || hashText(body) != v.BodySHA256 {
			return errProof
		}
		v.PendingWork, v.Ready = false, true
	}
	if !v.Ready {
		return errProof
	}
	return nil
}
