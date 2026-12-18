package main

import (
	"bytes"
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
	snapshot, err := link.Scan(root, false)
	if err != nil {
		t.Fatal(err)
	}
	turn := deviceTurn{base: snapshot.Files, dir: root, send: func(_ context.Context, e link.Event) (link.Reply, error) {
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
	for _, tc := range []struct {
		err  error
		code string
	}{
		{errors.Join(link.ErrSnapshotDownload, errors.New("private/path")), "worker_snapshot_download"},
		{errors.Join(link.ErrSnapshotDownload, link.ErrSource), "worker_snapshot_invalid"},
		{errors.Join(link.ErrWorkspacePreparation, link.ErrSource), "worker_workspace_failed"},
		{errors.New("private/path"), "worker_turn_failed"},
	} {
		r := receipt{Operation: "original", Done: true, Failed: true, Failure: link.TurnFailure(tc.err)}
		if err := writer.Save(filepath.Join(dir, "receipt.json"), r, 4096); err != nil {
			t.Fatal(err)
		}
		_, err := recoverTurn(root, "original", "author")
		if err == nil || r.Failure != tc.code || link.TurnFailure(err) != tc.code {
			t.Fatal(r.Failure, err)
		}
	}
}

func TestAssignmentBaseline(t *testing.T) {
	server := t.TempDir()
	workspace := filepath.Join(t.TempDir(), "workspace")
	writer := persistence.NewWriter(persistence.DefaultOperations())
	downloads := 0
	prepare := func(content string, broken bool) (deviceTurn, error) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(server, "file"), []byte(content), 0700); err != nil {
			t.Fatal(err)
		}
		snap, err := link.Scan(server, true)
		if err != nil {
			t.Fatal(err)
		}
		digest := link.Digest(snap.Files)
		turn := deviceTurn{dir: workspace, send: func(ctx context.Context, e link.Event) (link.Reply, error) {
			downloads++
			var b bytes.Buffer
			if err := snap.WriteArchive(ctx, &b); err != nil {
				t.Fatal(err)
			}
			if broken {
				if err := e.Receive(bytes.NewReader(b.Bytes()[:b.Len()-1])); !errors.Is(err, link.ErrSource) {
					t.Fatal("truncated archive accepted", err)
				}
				if paths, err := filepath.Glob(filepath.Join(filepath.Dir(workspace), "source-*")); err != nil || len(paths) != 0 {
					t.Fatal("partial download left on disk", paths, err)
				}
				if data, err := os.ReadFile(filepath.Join(workspace, "file")); err != nil || string(data) != "local" {
					t.Fatal("original lost", err)
				}
				downloads++
			}
			return link.Reply{}, e.Receive(&b)
		}}
		err = turn.prepare(t.Context(), link.Job{Parent: digest, SourceDigest: digest, Resume: downloads > 0}, writer)
		return turn, err
	}
	if _, err := prepare("initial", false); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(workspace, "file")
	if err := os.WriteFile(file, []byte("local"), 0700); err != nil {
		t.Fatal(err)
	}
	turn, err := prepare("initial", false)
	if err != nil || downloads != 1 {
		t.Fatal("duplicate download", err)
	}
	current, err := link.Scan(workspace, false)
	if err != nil {
		t.Fatal(err)
	}
	delta, err := turn.base.Diff(current)
	if err != nil || string(delta.Put["file"].Data) != "local" || !delta.Put["file"].Executable {
		t.Fatal("lost local edit", err)
	}
	if _, err = prepare("other", false); !errors.Is(err, link.ErrSource) || downloads != 1 {
		t.Fatal("dirty workspace replaced", err)
	}
	if _, err = prepare("local", false); err != nil || downloads != 1 {
		t.Fatal("delivered version downloaded again", err)
	}
	if _, err = prepare("other", true); err != nil || downloads != 3 {
		t.Fatal("retry failed", err)
	}
	if b, err := os.ReadFile(file); err != nil || string(b) != "other" {
		t.Fatal("wrong version", err)
	}
}
