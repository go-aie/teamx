//go:build e2e && (darwin || linux)

package room

import (
	"crypto/rand"
	"os"
	"testing"
	"time"
)

type memberExchange struct{ question, answer string }

func memberDialogue() []memberExchange {
	return dialogueWithCode(rand.Text()[:7])
}

func dialogueWithCode(code string) []memberExchange {
	return []memberExchange{
		{"请记住本次对话的代号 " + code + "，现在只公开回复「收到」，不含引号。", "收到"},
		{"刚刚约定的代号是什么？只公开回复代号。", code},
		{"请再公开回复一次最初的代号，前面加上「确认-」，不含引号。", "确认-" + code},
	}
}

func TestRemoteCodexMemberDSH(t *testing.T) {
	config := os.Getenv("TEAMX_R0A_DSH_CONFIG")
	if config == "" {
		t.Skip("requires isolated real DSH comparison")
	}
	t.Setenv("USER", humanCaller.ID)
	profile := settingsRealProfile(t, config, t.TempDir())
	profile.Instructions += "\n隔离测试。仅可使用 TeamX 收发私信，不访问外部资源、项目、平台、凭据或环境。"
	m, _, _, _ := builtinRoomFixture(t)
	m.config.unifiedInputs = true
	m.toolCatalog = nil
	ensureAssistant(t, m)
	room := assistantSummary(t, m)
	_, state := readManagedRoom(t, m, room)
	server := browserTestServer(t, m)
	svc, _, post, _ := startScionRealAssistant(t, m, room, state.Members[0], profile, server.URL)
	t.Log("DSH model", profile.Model.ModelID)
	for i, step := range memberDialogue() {
		start := time.Now()
		user := post(step.question)
		snapshot, err := svc.store.LoadRoom()
		if err != nil || !snapshot.IsDirect || snapshot.LatestSeq != user.Seq+1 || user.Seq != uint64(2*i+1) {
			t.Fatalf("turn %d, seq=%d err=%v", i+1, snapshot.LatestSeq, err)
		}
		reply := snapshot.Messages[user.Seq]
		t.Logf("turn=%d reply_ms=%d settled_ms=%d", i+1, reply.CreatedAt.Sub(start).Milliseconds(), time.Since(start).Milliseconds())
		if reply.Author.Kind != "agent" || reply.Text != step.answer || snapshot.Members[0].ReadThrough < user.Seq {
			t.Fatal("wrong reply or cursor")
		}
	}
}
