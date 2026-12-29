package dsh

import (
	"context"
	_ "embed"
	"encoding/json"
	"io"
	"os"
	"sync"
	"time"

	"github.com/go-aie/teamx/agent"
)

//go:embed credential_bridge.mjs
var credentialPlugin []byte

// Local DSH reserves the model reference separately. Unknown launchers,
// sandbox transports and existing frozen sessions retain their original profile.
func supportsCredentials(opts Options) bool {
	_, native := selectedExecution(opts).(nativeExecution)
	return native && opts.ExecutionBinding.MembershipID != "" && opts.Model.APIKeyEnv == "OPENAI_API_KEY" && RunningInputEntry(opts) != ""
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
	p.receive.Close()
}

func (s *Session) Credential(ctx context.Context, ref, value string) (agent.CredentialInfo, error) {
	var info agent.CredentialInfo
	p := s.credentials
	if p == nil || ref != "DEEPSEEK_API_KEY" || len(value) > 4096 {
		return info, ErrUnavailable
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return info, err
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
	return agent.CredentialInfo{Label: "DeepSeek API Key", Purpose: "供此成员的 DSH 联网搜索使用，可能产生费用。密钥以明文保存在服务端该成员的 DSH 凭据文件中，后续会话可继续使用。", Configured: reply[0] == '1'}, nil
}
