//go:build integration || e2e

package room

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/agent"
	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
	"github.com/go-aie/teamx/internal/collaboration/workerlink/server"
)

func (d remoteDM) postMaterial(t *testing.T, name string, data []byte, text string) PostReceipt {
	t.Helper()
	id := attachmentTestID(1)
	if strings.HasSuffix(name, ".txt") {
		id = "file_" + strings.TrimPrefix(attachmentTestID(2), "img_")
	}
	if _, err := d.svc.store.uploadAttachment(t.Context(), humanCaller.ID, id, name, bytes.NewReader(data)); err != nil {
		t.Fatal(err)
	}
	sent, err := d.svc.postMessage(t.Context(), PostMessage{RoomIdentity: d.id.RoomIdentity, Caller: humanCaller, ClientMessageID: rand.Text(), Text: text, Attachments: []RoomAttachmentInput{{id}}})
	if err != nil {
		t.Fatal(err)
	}
	return sent
}

func (d remoteDM) checkDownload(t *testing.T, name, want string) {
	t.Helper()
	snapshot, err := d.svc.store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	msg := snapshot.Messages[len(snapshot.Messages)-1]
	if len(msg.Attachments) != 1 || msg.Attachments[0].Name != name {
		t.Fatal("missing published file", msg.Seq, msg.Attachments)
	}
	id := msg.Attachments[0].ID
	ts := httptest.NewServer(fixtureHTTPHandler(d.m))
	defer ts.Close()
	path := "/v1/attachments/content?" + strings.Replace(attachmentQuery(d.svc.info, id), "caller_id="+humanOperator(), "caller_id="+d.svc.humanRead.operator, 1)
	for _, suffix := range []string{"", "&seq=1", fmt.Sprintf("&seq=%d", msg.Seq)} {
		status, b, h := roomAttachmentHTTP(t, ts, "GET", path+suffix, "", nil)
		if suffix == "" || suffix == "&seq=1" {
			if status == 200 {
				t.Fatal("unpublished or unrelated file accessible")
			}
			continue
		}
		if status != 200 || string(b) != want || !strings.HasPrefix(h.Get("Content-Disposition"), "attachment") {
			t.Fatalf("download %d %q", status, b)
		}
	}
	if _, _, err := d.svc.store.loadAttachmentContent(Caller{Author: Author{"agent", "other"}, MembershipID: "other"}, id, msg.Seq); err == nil {
		t.Fatal("other member downloaded file")
	}
}

func newMaterialDM(t *testing.T, images bool, execute link.Executor) remoteDM {
	t.Helper()
	report := codexMaterialReport()
	report.Model, report.Effort, report.Images = "gpt-6.1-sol", "low", images
	if images {
		report.Model = "gpt-6.3-astra"
	}
	return newRemoteInstance(t, false, "files", func(p *server.Proxy, key string, scope link.Scope) {
		ts := httptest.NewTLSServer(p)
		t.Cleanup(ts.Close)
		t.Cleanup(connectReportedExecutor(t, ts, p, key, rand.Text(), scope, 1, execute, report, "files"))
	})
}

func TestRemoteMemberMaterialEnrollment(t *testing.T) {
	var reconnect func(bool)
	d := newRemoteDM(t, func(p *server.Proxy, key string, scope link.Scope) {
		ts := httptest.NewTLSServer(p)
		t.Cleanup(ts.Close)
		execute := func(context.Context, link.Job, link.Send) (agent.TurnResult, error) {
			return agent.TurnResult{}, ErrRequest
		}
		stop := connectControlledExecutor(t, ts, p, key, rand.Text(), scope, 1, execute)
		t.Cleanup(stop)
		reconnect = func(unified bool) {
			stop()
			report := codexMaterialReport()
			report.Capabilities.UnifiedDM = unified
			stop = connectReportedExecutor(t, ts, p, key, rand.Text(), scope, 1, execute, report)
			t.Cleanup(stop)
		}
	})
	// An old explicit text choice was persisted even though its Runner
	// is identical to the ordinary text-only device binding.
	legacy := directSelection(rand.Text())
	legacy.MemberDevice, legacy.MemberChoice = d.proxy.Status().Device, reportedChoice(d.proxy.Status())
	history, err := d.m.createPreparedRoom(legacy, func(sel roomSelection) (roomIndexEntry, error) {
		e, err := d.m.prepare(sel)
		e.Selection.MemberTextOnly = true
		return e, err
	})
	if err != nil {
		t.Fatal(err)
	}
	reconnect(true)
	d.reopenRecovery(t)
	legacy.MemberTextOnly = true
	if retry, err := d.m.create(legacy); err != nil || retry.RoomIdentity != history.RoomIdentity {
		t.Fatal("historical text create retry", err)
	}
	status := d.proxy.Status()
	if caps := status.MemberInput(); !caps.Materials || !caps.Images || !caps.RunningInput || !caps.CanTransfer(false, true) || !caps.NotificationSend {
		t.Fatal("reconnected device lost member protocols", caps)
	}
	sel := directSelection("remote-dm")
	sel.MemberDevice, sel.MemberChoice = status.Device, reportedChoice(status)
	again, err := d.m.create(sel)
	if err != nil || again.RoomIdentity != d.id.RoomIdentity || !d.svc.textOnly {
		t.Fatal("upgraded Worker changed an existing conversation", err)
	}
	sel.CreateID = rand.Text()
	fresh, err := d.m.create(sel)
	if err != nil {
		t.Fatal(err)
	}
	_, room := readManagedRoom(t, d.m, fresh)
	if !room.materialDM() || !room.Members[0].Runner.UnifiedDM {
		t.Fatal("new private conversation did not negotiate attachments")
	}
	f := d.m.remoteMemberFactory(room.Members[0].Runner, notificationMemberIdentity(room.RoomIdentity, room.Members[0]), sel.MemberChoice)
	if !f.ready() {
		t.Fatal("unified conversation not ready")
	}
	reconnect(false)
	if f.ready() || f.acceptsMaterial(false) {
		t.Fatal("downgraded worker accepted a unified thread")
	}
	if again, err := d.m.create(sel); err != nil || again.RoomIdentity != fresh.RoomIdentity {
		t.Fatal("downgrade changed create retry", err)
	}
	old := *f
	old.unifiedDM = false
	if !old.ready() || old.memberToolSet() != link.MemberMaterials || old.canSelect() {
		t.Fatal("legacy material registration changed")
	}
	text := sel
	text.CreateID = rand.Text()
	fallback, err := d.m.create(text)
	if err != nil {
		t.Fatal(err)
	}
	if _, saved := readManagedRoom(t, d.m, fallback); saved.materialDM() || saved.Members[0].Runner.UnifiedDM {
		t.Fatal("old Worker negotiated a new attachment thread")
	}
	sel.MemberTextOnly = true
	if _, err := d.m.create(sel); !errors.Is(err, ErrConflict) {
		t.Fatal("creation retry changed the requested tool set", err)
	}
	sel.CreateID = rand.Text()
	if _, err := d.m.create(sel); err == nil {
		t.Fatal("obsolete preference created a new room")
	}
	sel.MemberReads = true
	if validSelection(sel) {
		t.Fatal("accepted platform tools in text-only selection")
	}
}

func TestRemoteMemberMaterials(t *testing.T) {
	png := attachmentTestPNG(t, true)
	doc := "开头 <&>\r\n" + strings.Repeat("b", 7000) + "END"
	execute := func(ctx context.Context, j link.Job, send link.Send) (agent.TurnResult, error) {
		fail := func(a ...any) (agent.TurnResult, error) { t.Error(a...); return agent.TurnResult{}, ErrRequest }
		reply, e := send(ctx, link.Event{Kind: "page", Call: j.Call})
		p := reply.Page
		if e != nil || p == nil || j.Tools != link.UnifiedDMTools || j.Work == "" || j.Inbox != nil {
			return fail("material page", e, reply.Failure, j.Tools, j.Work)
		}
		bad := p.Body
		var q string
		if !j.Resume {
			if p.PNG != base64.StdEncoding.EncodeToString(png) || !strings.Contains(p.Body, "input.png") {
				return fail("wrong image")
			}
			q = `{"text":"image"}`
		} else {
			var body struct{ Entries []inputRoomBody }
			if p.PNG != "" || json.Unmarshal([]byte(p.Body), &body) != nil || len(body.Entries) != 1 || body.Entries[0].Seq != 3 || len(body.Entries[0].Attachments) != 1 || body.Entries[0].Attachments[0].Content != doc || strings.Contains(p.Body, "TEAMX_CLI") {
				return fail("document projection")
			}
			bad = strings.Replace(p.Body, "END", "", 1)
			q = `{"text":"file","file":{"name":"reply.txt","content":"END"}}`
		}
		if r, err := send(ctx, link.Event{Kind: "proof", Call: j.Call, Body: bad}); err == nil && r.Failure == "" {
			return fail("accepted incomplete proof")
		}
		if r, err := send(ctx, link.Event{Kind: "proof", Call: j.Call, Body: p.ReceiptBody()}); err != nil || r.Failure != "" {
			return fail("proof", r.Failure, err)
		}
		call := link.Event{Kind: "cli", Call: "reply", Args: []string{"send"}, Input: q}
		for range 2 {
			if r, err := send(ctx, call); err != nil || r.Failure != "" {
				return fail("publish", err, r.Failure)
			}
		}
		return agent.TurnResult{StopReason: "end_turn"}, nil
	}
	d := newMaterialDM(t, true, execute)
	d.check(t, time.Now(), d.postMaterial(t, "input.png", png, "读图"), "image", 10*time.Second)
	d.check(t, time.Now(), d.postMaterial(t, "input.txt", []byte(doc), "保存末尾"), "file", 10*time.Second)
	d.checkDownload(t, "reply.txt", "END")
}

func TestRemoteMemberMaterialReproof(t *testing.T) {
	var original link.Job
	var receipt string
	d := newMaterialDM(t, true, func(ctx context.Context, j link.Job, send link.Send) (agent.TurnResult, error) {
		var zero agent.TurnResult
		if !j.Resume {
			r, err := send(ctx, link.Event{Kind: "page", Call: j.Call})
			if err != nil || r.Page == nil || r.Page.PNG == "" || original.ID != "" {
				return zero, ErrIdentity
			}
			original, receipt = j, r.Page.ReceiptBody()
		} else if j.Call != original.Call || j.Binding != original.Binding || j.Recovery == nil || j.Recovery.Released ||
			j.Recovery.Operation != original.ID || j.Recovery.OriginalBody != link.Fingerprint(receipt) || j.Recovery.OriginalRole != link.Fingerprint(original.Instructions) {
			return zero, ErrIdentity
		}
		if r, err := send(ctx, link.Event{Kind: "proof", Call: j.Call, Body: receipt}); err != nil || r.Failure != "" {
			return zero, ErrIdentity
		}
		if !j.Resume {
			return zero, link.ErrMemberWorkPending
		}
		if r, err := send(ctx, link.Event{Kind: "authorize", Call: j.Call}); err != nil || r.Failure != "" {
			return zero, ErrIdentity
		}
		if r, err := send(ctx, link.Event{Kind: "cli", Call: "result", Args: []string{"send"}, Input: `{"text":"done"}`}); err != nil || r.Failure != "" {
			return zero, ErrIdentity
		}
		return agent.TurnResult{StopReason: "end_turn"}, nil
	})
	sent := d.postMaterial(t, "input.png", attachmentTestPNG(t, false), "读图")
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	pending := waitRemoteWorkPending(t, ctx, d)
	room, err := d.svc.store.LoadRoom()
	if err != nil || room.Members[0].ReadThrough != sent.Seq {
		t.Fatal("expected confirmed input", err)
	}
	if err := d.svc.checkMemberTransfer(d.id, room.Members[0].Runner, pending.CurrentGeneration, false, false); !errors.Is(err, errMaterialTransfer) {
		t.Fatal("expected attachment bound to original session", err)
	}
	resumeRemoteWork(t, d, 10*time.Second)
	d.check(t, time.Now(), sent, "done", 10*time.Second)
}

func TestRemoteMemberMaterialCorrection(t *testing.T) {
	for _, kind := range []string{"png", "txt"} {
		t.Run(kind, func(t *testing.T) {
			data := []byte("original document")
			if kind == "png" {
				data = attachmentTestPNG(t, false)
			}
			for _, mode := range []string{"before", "after", "restart-after", "wrong-call", "wrong-body"} {
				t.Run(mode, func(t *testing.T) {
					testRemoteMemberWork(t, mode, func(d remoteDM, question string) {
						d.postMaterial(t, "source."+kind, data, question)
					})
				})
			}
		})
	}
}

func TestRemoteMemberMaterialContinuation(t *testing.T) {
	for _, name := range []string{"source.txt", "source.png"} {
		t.Run(name, func(t *testing.T) {
			var first link.Job
			var proof link.WorkExit
			file := `{"text":"已交付","file":{"name":"receipt.txt","content":"original"}}`
			execute := func(ctx context.Context, j link.Job, send link.Send) (agent.TurnResult, error) {
				var zero agent.TurnResult
				event := func(e link.Event) link.Reply {
					r, err := send(ctx, e)
					if err != nil || r.Failure != "" {
						t.Errorf("%s: %v %s", e.Kind, err, r.Failure)
					}
					return r
				}
				if j.Recovery == nil && first.ID != "" {
					t.Error("duplicate formal delivery")
					return zero, ErrIdentity
				}
				p := event(link.Event{Kind: "page", Call: j.Call}).Page
				if p == nil {
					return zero, ErrIdentity
				}
				event(link.Event{Kind: "proof", Call: j.Call, Body: p.ReceiptBody()})
				event(link.Event{Kind: "authorize", Call: j.Call})
				result := event(link.Event{Kind: "cli", Call: rand.Text(), Args: []string{"send"}, Input: file})
				if j.Recovery == nil {
					first = j
					proof = link.WorkExit{Work: j.Work, Call: j.Call, Body: link.Fingerprint(p.ReceiptBody())}
					return zero, &proof
				}
				if !j.Resume || j.Binding != first.Binding || !j.Recovery.Released || *j.Recovery.WorkExit() != proof || j.Call == first.Call || p.PNG != "" || strings.Contains(p.Body, "original document") || !strings.Contains(p.Body, name) || result.Output != "Already published at seq 2." {
					t.Error("wrong recovery", result.Output)
				}
				return agent.TurnResult{StopReason: "end_turn"}, nil
			}
			d := newMaterialDM(t, name == "source.png", execute)
			data := []byte("original document")
			if name == "source.png" {
				data = attachmentTestPNG(t, false)
			} else {
				limits := d.svc.store.attachmentStorage().currentLimits()
				if limits.MaxImages != 0 || len(limits.MIMETypes) != 0 || limits.FileBytes != memberTextBytes {
					t.Fatal("wrong limits for a text model", limits)
				}
				if _, err := d.svc.store.uploadAttachment(t.Context(), humanCaller.ID, attachmentTestID(1), "image.png", bytes.NewReader(attachmentTestPNG(t, false))); err == nil {
					t.Fatal("model without image input accepted PNG")
				}
			}
			d.postMaterial(t, name, data, "生成回执")
			ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
			defer cancel()
			status := waitMember(t, ctx, d.svc.target(d.id.MembershipID), d.id, func(s MemberStatus) bool { return !s.Active && s.Agent != nil && s.Agent.TurnNumber > 0 })
			if status.Agent.Turn.EndKind != memberWorkInterrupted {
				t.Fatal("no verified interruption", status.Error, status.Agent.Turn.EndKind)
			}
			d.elapseWorkBackoff(t)
			d.reopenRecovery(t)
			status = waitMember(t, ctx, d.svc.target(d.id.MembershipID), d.id, func(s MemberStatus) bool { return !s.Active && (s.Paused || s.Agent != nil && s.Agent.TurnNumber >= 2) })
			room, err := d.svc.store.LoadRoom()
			if err != nil || status.Paused || status.WorkContinuation != nil || room.LatestSeq != 2 || room.Members[0].ReadThrough != 1 {
				t.Fatal("work not settled", status.Error, status.WorkContinuation, room.LatestSeq, err)
			}
			d.checkDownload(t, "receipt.txt", "original")
		})
	}
}

func TestRemoteMemberMaterialRequiresCurrentAccessAndContent(t *testing.T) {
	for _, fault := range []string{"changed", "revoked"} {
		t.Run(fault, func(t *testing.T) {
			ready := make(chan struct{})
			checked := make(chan error, 1)
			var d remoteDM
			check := func(ctx context.Context, j link.Job, send link.Send) error {
				<-ready
				if fault == "changed" {
					id := "file_" + strings.TrimPrefix(attachmentTestID(2), "img_")
					if err := os.WriteFile(filepath.Join(d.svc.store.attachmentPath(id), "data"), []byte("modified"), 0600); err != nil {
						return err
					}
				}
				r, err := send(ctx, link.Event{Kind: "page", Call: j.Call})
				if err != nil {
					return err
				}
				if fault == "changed" {
					if r.Page != nil || !strings.Contains(r.Failure, "TXT") {
						return fmt.Errorf("changed document: %v %q", r.Page != nil, r.Failure)
					}
					return nil
				}
				if r.Page == nil || !strings.Contains(r.Page.Body, "original") {
					return fmt.Errorf("missing input: %s", r.Failure)
				}
				if err := d.proxy.Revoke(); err != nil {
					return err
				}
				if r, err := send(ctx, link.Event{Kind: "proof", Call: j.Call, Body: r.Page.ReceiptBody()}); err == nil && r.Failure == "" {
					return fmt.Errorf("accepted proof after revocation")
				}
				return nil
			}
			d = newMaterialDM(t, false, func(ctx context.Context, j link.Job, send link.Send) (agent.TurnResult, error) {
				checked <- check(ctx, j, send)
				return agent.TurnResult{}, ErrIdentity
			})
			close(ready)
			d.postMaterial(t, "input.txt", []byte("original"), "读取附件")
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			select {
			case err := <-checked:
				if err != nil {
					t.Fatal(err)
				}
			case <-ctx.Done():
				t.Fatal("missing material attempt")
			}
			// The executor reports the refusal before the Worker returns its exit.
			// Inspect the durable cursor only after the member has settled.
			waitMember(t, ctx, d.svc.target(d.id.MembershipID), d.id, func(s MemberStatus) bool { return !s.Active })
			room, err := d.svc.store.LoadRoom()
			if err != nil || room.LatestSeq != 1 || room.Members[0].ReadThrough != 0 {
				t.Fatal("input consumed or reply published", room.LatestSeq, err)
			}
		})
	}
}
