package dsh

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/go-aie/teamx/agent"
)

//go:embed credential_bridge.mjs
var credentialPlugin []byte

//go:embed sandbox_credential.mjs
var sandboxCredentialPlugin []byte

const (
	searchHost     = "api.deepseek.com"
	searchRef      = "DEEPSEEK_API_KEY"
	searchKeyLimit = 4096
)

// Only launchers that explicitly support the private channel may receive it.
// The host never adds a network grant in response to a credential request.
func sandboxCredentials(opts Options) bool {
	f, ok := opts.Execution.(interface{ SupportsCredentialChannel(string) bool })
	return ok && opts.ExecutionBinding.Direct && f.SupportsCredentialChannel(searchHost)
}

func supportsCredentials(opts Options) bool {
	_, native := selectedExecution(opts).(nativeExecution)
	return (native || sandboxCredentials(opts)) && !opts.ExecutionBinding.Probe && opts.ExecutionBinding.MembershipID != "" && opts.Model.APIKeyEnv == "OPENAI_API_KEY" && RunningInputEntry(opts) != ""
}

func credentialModule(opts Options) (string, []byte) {
	if sandboxCredentials(opts) {
		return filepath.Join("control", "credential_bridge.mjs"), sandboxCredentialPlugin
	}
	return filepath.Join("home", "credential_bridge.mjs"), credentialPlugin
}

// Only the backend and its child hold these descriptors. The ACP connection,
// tool arguments, environment and execution binding never carry the value.
type credentialPipe struct {
	mu            sync.Mutex
	send, receive *os.File
}

func openCredentialPipe() (*credentialPipe, []*os.File, error) {
	childIn, send, err := os.Pipe()
	if err != nil {
		return nil, nil, err
	}
	receive, childOut, err := os.Pipe()
	if err != nil {
		childIn.Close()
		send.Close()
		return nil, nil, err
	}
	return &credentialPipe{send: send, receive: receive}, []*os.File{childIn, childOut}, nil
}

func (p *credentialPipe) close() {
	p.send.Close()
	if p.receive != p.send {
		p.receive.Close()
	}
}

func (s *Session) Credential(ctx context.Context, ref, value string) (agent.CredentialInfo, error) {
	var info agent.CredentialInfo
	p := s.credentials
	if p == nil || ref != searchRef || len(value) > searchKeyLimit || strings.ContainsAny(value, " \t\r\n\x00") {
		return info, ErrUnavailable
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return info, err
	}
	if value != "" && sandboxCredentials(s.opts) {
		// Publish once outside the sandbox before activating the in-memory copy.
		// A lost acknowledgement leaves the original value available on resume.
		if err := saveSearchKey(s.opts.StateDir, value); err != nil {
			return info, ErrUnavailable
		}
	}
	return s.exchangeCredential(ctx, value)
}

// Called under the channel lock, or during the initial handshake.
func (s *Session) exchangeCredential(ctx context.Context, value string) (agent.CredentialInfo, error) {
	var info agent.CredentialInfo
	p := s.credentials
	if value != "" {
		s.AddRedactionSecret(value)
	}
	deadline := time.Now().Add(5 * time.Second)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	var reply [1]byte
	if p.send.SetWriteDeadline(deadline) != nil || p.receive.SetReadDeadline(deadline) != nil ||
		json.NewEncoder(p.send).Encode(value) != nil {
		p.close()
		return info, ErrUnavailable
	}
	if _, err := io.ReadFull(p.receive, reply[:]); err != nil {
		// Never let a late acknowledgement settle a later request.
		p.close()
		return info, ErrUnavailable
	}
	if reply[0] != '1' && (reply[0] != '0' || value != "") {
		return info, ErrUnavailable
	}
	return agent.CredentialInfo{
		Label:      "DeepSeek API Key",
		Purpose:    "供此成员的 DSH 联网搜索使用，可能产生费用。密钥以明文保存在服务端该成员的凭据文件中，后续会话可继续使用。",
		Configured: reply[0] == '1',
	}, nil
}

// StateDir names one generation. Its parent is owned by this membership and
// stays outside the sandbox, including across Session rotations.
const searchKeyFile = "member-search-key"

func readSearchKey(state string) (string, error) {
	path := filepath.Join(filepath.Dir(state), searchKeyFile)
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() < 1 || info.Size() > searchKeyLimit {
		return "", ErrUnavailable
	}
	f, err := os.Open(path)
	if err != nil {
		return "", ErrUnavailable
	}
	defer f.Close()
	current, err := f.Stat()
	if err != nil || !os.SameFile(current, info) {
		return "", ErrUnavailable
	}
	data, err := io.ReadAll(io.LimitReader(f, searchKeyLimit+1))
	if err != nil || int64(len(data)) != info.Size() || strings.ContainsAny(string(data), " \t\r\n\x00") {
		return "", ErrUnavailable
	}
	return string(data), nil
}

func saveSearchKey(state, value string) error {
	dir := filepath.Dir(state)
	f, err := os.CreateTemp(dir, ".search-key-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if _, err := f.WriteString(value); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	// A second submission or another generation must never replace a saved key.
	if err := os.Link(f.Name(), filepath.Join(dir, searchKeyFile)); err != nil {
		return err
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
