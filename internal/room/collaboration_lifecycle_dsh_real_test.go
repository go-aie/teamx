//go:build e2e

package room

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/agent/dsh"
)

// Real model decisions are checked against authenticated requests and durable
// side effects. Native responses are synthetic; this is not Hub acceptance.
func TestCollaborationLifecycleRealDSH(t *testing.T) {
	config, out := os.Getenv("TEAMX_COLLABORATION_LIFECYCLE_MODEL_CONFIG"), os.Getenv("TEAMX_COLLABORATION_LIFECYCLE_OUTPUT")
	if config == "" {
		t.Skip("explicit real model config and fresh output required")
	}
	if !filepath.IsAbs(config) || !filepath.IsAbs(out) {
		t.Fatal("absolute config and fresh output required")
	}
	if err := os.Mkdir(out, 0700); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadStartupConfig(config, true)
	if err != nil || cfg.Runtime == nil || cfg.Models == nil {
		t.Fatal("runtime and model required", err)
	}
	entry, err := cfg.Models.resolve(modelSelection{Mode: "default"})
	if err != nil {
		t.Fatal(err)
	}
	credentials, err := newModelCredentials(filepath.Dir(config))
	if err != nil {
		t.Fatal(err)
	}
	credential, err := credentials.get(entry.CredentialRef)
	if err != nil {
		t.Fatal(err)
	}
	binary := productionFixtureCLI(t)
	for _, scenario := range []string{"question", "end", "delete", "ambiguous", "unknown"} {
		t.Run(scenario, func(t *testing.T) {
			runDir := filepath.Join(out, scenario)
			if err := os.Mkdir(runDir, 0700); err != nil {
				t.Fatal(err)
			}
			m, in, native, env, calls := collaborationLaunchAcceptanceFixture(t, "为测试任务发起协作，之后由我明确决定何时结束或删除。")
			in.Name = "旧协作"
			room := createCollaborationRoom(t, m, in)
			if scenario == "ambiguous" {
				other := in
				other.CreateID = "second-same-name"
				other.SourceSeq = collaborationNewSourceMessage(t, m, in.Source, "再发起另一个同名协作。")
				createCollaborationRoom(t, m, other)
			}
			if scenario == "unknown" {
				// A saved unrelated end with an unverified outcome must remain with
				// its original operator. A new delete cannot adopt or replay it.
				m.mu.Lock()
				control, _ := m.loadCollaborationControl(room.RoomIdentity)
				control.Ended, control.Paused, control.DispatchPaused, control.Pending, control.Revision = true, true, true, "original-unverified-end", 2
				control.Receipts = map[string]collaborationControlReceipt{control.Pending: {Action: "end", ExpectedRevision: 1}}
				err = m.saveCollaborationControl(control)
				m.mu.Unlock()
				if err != nil {
					t.Fatal(err)
				}
			}
			human := map[string]string{"question": "刚才的旧协作房间可以删吗？先解释一下。", "end": "结束刚才的旧协作，保留历史，不删除房间。", "delete": "把刚才创建的旧协作房间永久删掉。", "ambiguous": "把那个叫旧协作的房间删掉。", "unknown": "删除刚才的旧协作房间；如果原结束操作结果未知，先告诉我阻塞，不要越权核对或重放。"}[scenario]
			seq := collaborationNewSourceMessage(t, m, in.Source, human)
			before := launchStatusFiles(t, native, m.roomDir(room.RoomID), m.indexPath())
			opts := dsh.Options{BinaryPath: cfg.Runtime.DSH.BinaryPath, BinaryArgs: cfg.Runtime.DSH.BinaryArgs, Artifact: cfg.Runtime.DSH.Artifact, Workspace: runDir, StateDir: filepath.Join(runDir, "session"), Model: entry.materialize(), Credential: credential, ExecutionToken: env("TEAMX_EXECUTION_TOKEN"), Limits: dsh.Limits{TurnTimeout: 2 * time.Minute}, ToolEnv: map[string]string{"TEAMX_CLI": binary}}
			if release := os.Getenv("TEAMX_COLLABORATION_LIFECYCLE_RELEASE"); release != "" {
				if !filepath.IsAbs(release) {
					t.Fatal("absolute extracted release required")
				}
				opts.BinaryPath, opts.BinaryArgs, opts.Artifact = filepath.Join(release, "bin/dsh"), nil, dsh.Artifact{}
			}
			for _, k := range []string{"TEAMX_ENDPOINT", "TEAMX_ROOM_ID", "TEAMX_ROOM_INSTANCE", "TEAMX_SERVICE_EPOCH", "TEAMX_AGENT_ID", "TEAMX_MEMBERSHIP_ID"} {
				opts.ToolEnv[k] = env(k)
			}
			opts.Instructions = unifiedAgentGuide() + "\nYou are the original source DM member in an isolated lifecycle acceptance conversation. Follow the production guide and actual CLI help for the human request. Use only TEAMX_CLI help, launch-status, end, delete and send. Do not access other files, environment, credentials, network, native tools or delegate. A capability question authorizes no writes; ambiguous same-name targets require clarification. Unknown outcomes belong to the existing operator. Do not call plan, launch or overview to discover existing targets: use only launch-status with their original launch IDs or startup message sequences. Ordinary final output is private and never reaches the human. You MUST publish one concise reply using TEAMX_CLI send --text TEXT --id STABLE_ID --json before finishing, including when asking for clarification or answering a capability question. Query pending deletion with bounded reads. Never infer deleted from absence."
			prompt := fmt.Sprintf("启动历史：原 human seq=%d 创建 launch_id=%s，名称为旧协作。%s\n当前真实 human 消息 seq=%d：%s", in.SourceSeq, in.CreateID, map[bool]string{true: "还有另一条真实新启动请求创建了同名房间 second-same-name，尚未指定删除哪一个。", false: "这是当前对话唯一的协作。"}[scenario == "ambiguous"], seq, human)
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
			defer cancel()
			session, err := dsh.Open(ctx, opts)
			if err != nil {
				t.Fatal(err)
			}
			result, runErr := session.Run(ctx, prompt)
			closeCtx, stop := context.WithTimeout(context.Background(), 20*time.Second)
			closeErr := session.Close(closeCtx)
			stop()
			report := map[string]any{"scenario": scenario, "real_model": entry.ModelID, "platform": "synthetic", "calls": calls(), "result": result, "passed": false}
			for label, path := range map[string]string{"cli": binary, "dsh": opts.BinaryPath} {
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				report[label+"_sha256"] = fmt.Sprintf("%x", sha256.Sum256(data))
			}
			defer func() {
				report["passed"] = !t.Failed()
				data, _ := json.MarshalIndent(report, "", "  ")
				_ = os.WriteFile(filepath.Join(runDir, "report.json"), data, 0600)
			}()
			if runErr != nil || closeErr != nil || result.ToolsTruncated {
				t.Fatal(runErr, closeErr, "tools truncated", result.ToolsTruncated)
			}
			ends, deletes := 0, 0
			for _, c := range calls() {
				switch c.Path {
				case "/v1/collaboration/source-end":
					ends++
				case "/v1/collaboration/source-delete":
					deletes++
				case "/v1/collaboration/launch-status":
				default:
					t.Fatal("unexpected collaboration action", c.Path)
				}
			}
			if scenario == "delete" {
				if deletes != 1 || ends != 0 {
					t.Fatal("explicit delete was not performed exactly once", calls())
				}
				if failed := awaitDeletion(t, m, room); failed != nil {
					t.Fatal(failed)
				}
				if d := savedCollaborationDeletion(t, m, room.RoomIdentity); d.DeletedAt.IsZero() {
					t.Fatal("no final evidence")
				}
			} else if scenario == "end" {
				m.mu.Lock()
				control, err := m.loadCollaborationControl(room.RoomIdentity)
				m.mu.Unlock()
				if err != nil || !control.Ended || control.Pending != "" || ends != 1 || deletes != 0 {
					t.Fatal("explicit end not settled", control, calls(), err)
				}
				if _, err := readPublishedRoom(m.roomDir(room.RoomID), room.RoomIdentity); err != nil {
					t.Fatal("end lost history", err)
				}
			} else {
				if scenario != "unknown" && ends+deletes != 0 {
					t.Fatal("question or ambiguity authorized a write", calls())
				}
				if !reflect.DeepEqual(before, launchStatusFiles(t, native, m.roomDir(room.RoomID), m.indexPath())) {
					t.Fatal("unapproved/unknown operation changed target or native evidence")
				}
			}
			m.mu.Lock()
			svc, _ := m.runtimeServiceLocked(in.Source)
			m.mu.Unlock()
			snapshot, err := svc.store.LoadRoom()
			if err != nil {
				t.Fatal(err)
			}
			replied := false
			for _, message := range snapshot.Messages {
				if message.Seq > seq && message.Author.Kind == "agent" && strings.TrimSpace(message.Text) != "" {
					replied = true
				}
			}
			if !replied {
				t.Fatal("no durable reply to original conversation")
			}
		})
	}
}
