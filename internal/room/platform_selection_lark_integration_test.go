//go:build integration || e2e

package room

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPlatformSelectionGroupCandidatesRecheckDraftAfterNativeRead(t *testing.T) {
	h, member := platformMemberHarness(t)
	id, _ := newOpaqueID()
	req := platformSelectionRequest{ServiceInfo: member.ServiceInfo, Caller: member.Caller, OperationID: id, SourceSeq: member.SourceSeq, Input: &platformSelectionInput{Kind: "groups", PlatformID: h.c.ID, PlatformVersion: h.c.Version}}
	v := selectionCall(t, h.m, "start", req, false)
	bin := filepath.Join(h.dir, "lark-cli")
	script, err := os.ReadFile(bin)
	if err != nil {
		t.Fatal(err)
	}
	const hook = "if a[:2]==['im','+chat-list']:"
	block := `if a[:2]==['im','+chat-list']:
 open(os.path.join(os.path.dirname(__file__),'selection-read-started'),'w').close()
 deadline=__import__('time').monotonic()+5
 while not os.path.exists(os.path.join(os.path.dirname(__file__),'selection-read-release')):
  assert __import__('time').monotonic()<deadline
  __import__('time').sleep(0.01)
`
	text := strings.Replace(string(script), hook, block, 1)
	if text == string(script) {
		t.Fatal("chat-list fixture hook missing")
	}
	if err := os.WriteFile(bin, []byte(text), 0700); err != nil {
		t.Fatal(err)
	}
	release := filepath.Join(h.dir, "selection-read-release")
	defer os.WriteFile(release, nil, 0600)
	done := make(chan int, 1)
	go func() {
		done <- managerHTTP(h.m, "/v1/platforms/selection-interactions/candidates", selectionQuery(req, true)).Code
	}()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(filepath.Join(h.dir, "selection-read-started")); err == nil {
			break
		}
		select {
		case code := <-done:
			t.Fatalf("read returned before block: %d", code)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("native read did not start")
		}
		time.Sleep(10 * time.Millisecond)
	}
	edit := selectionQuery(req, true)
	edit.Version, edit.Draft = v.Version, &platformSelectionDraft{ChatIDs: []string{"oc_group_one"}, GroupMessageMode: "mentions"}
	updated := selectionCall(t, h.m, "update", edit, true)
	if err := os.WriteFile(release, nil, 0600); err != nil {
		t.Fatal(err)
	}
	select {
	case code := <-done:
		if code != 409 {
			t.Fatal("stale candidates returned", code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("read did not finish")
	}
	q := selectionQuery(req, true)
	q.Version = updated.Version
	receipt := selectionCall(t, h.m, "submit", q, true)
	if receipt.Status != "completed" || receipt.ResultActor != q.Caller.Author || len(receipt.Chats) != 1 || selectionChat(receipt.Chats[0]).ID != "oc_group_one" || receipt.Draft.GroupMessageMode != "mentions" {
		t.Fatal(receipt)
	}
}
