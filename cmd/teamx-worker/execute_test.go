package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/go-aie/teamx/agent"
	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
	"github.com/go-aie/teamx/internal/persistence"
)

func TestDeviceCheckAndUpload(t *testing.T) {
	root := t.TempDir()
	base := link.Tree{"file": {Data: []byte("before")}}
	if e := base.Materialize(root); e != nil {
		t.Fatal(e)
	}
	events := []link.Event{}
	turn := deviceTurn{base: base, dir: root, send: func(_ context.Context, e link.Event) (link.Reply, error) {
		events = append(events, e)
		return link.Reply{Revision: 42}, nil
	}}
	check := func(args []string) (string, int, error) {
		return "", 0, os.WriteFile(filepath.Join(root, "file"), []byte("after"), 0600)
	}
	if _, err := turn.cli(t.Context(), []string{"status", "--check", "--", "test"}, "", check); err == nil || len(events) != 1 || events[0].Kind != "observe" {
		t.Fatal("changed inputs were certified")
	}
	if _, err := turn.cli(t.Context(), []string{"submit_delivery", "--id", "original"}, "{}", nil); err != nil || len(events) != 3 || events[1].Kind != "upload" || events[2].Kind != "cli" || string(events[1].Delta.Put["file"].Data) != "after" {
		t.Fatal("upload not bound", err)
	}
}
func TestRecoverOnlyJoinedTurn(t *testing.T) {
	root := t.TempDir()
	writer := persistence.NewWriter(persistence.DefaultOperations())
	dir := filepath.Join(root, link.Fingerprint("author"))
	if err := link.PrivateDirectory(dir); err != nil {
		t.Fatal(err)
	}
	for _, done := range []bool{false, true} {
		r := receipt{Operation: "original", Done: done, Result: agent.TurnResult{Text: "receipt"}}
		if err := writer.Save(filepath.Join(dir, "receipt.json"), r, 4096); err != nil {
			t.Fatal(err)
		}
		if _, err := recoverTurn(root, "different", "author"); !errors.Is(err, link.ErrUnsettled) {
			t.Fatal("wrong operation settled")
		}
		if _, err := recoverTurn(root, "original", "peer"); !errors.Is(err, link.ErrUnsettled) {
			t.Fatal("wrong assignment settled")
		}
		result, err := recoverTurn(root, "original", "author")
		if done && (err != nil || result.Text != "receipt") || !done && !errors.Is(err, link.ErrUnsettled) {
			t.Fatal(err)
		}
	}
}
