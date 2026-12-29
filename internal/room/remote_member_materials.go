package room

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/go-aie/teamx/agent"
	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
	"github.com/go-aie/teamx/internal/collaboration/workerlink/server"
	"github.com/go-aie/teamx/internal/inputstream"
)

var errMaterialTransfer = errors.New("附件工作只能在原设备的原会话续办，请保留原会话和附件。")

func hasMemberFiles(messages []agentRoomMessage) bool {
	for _, m := range messages {
		if len(m.Attachments) != 0 {
			return true
		}
	}
	return false
}

const (
	memberPNGBytes  = 256 << 10
	memberTextBytes = 8 << 10
)

func (m *roomManager) memberMaterialsAvailable() bool {
	return m.remoteDirectEnabled() && !m.config.hostTools.restricted && m.config.access.config.Deployment.Mode != "multi-user"
}

func (f remoteFactory) materialsReady(st server.Status) bool {
	return f.manager != nil && f.manager.memberMaterialsAvailable() && memberDeviceIssue(st) == "" && st.MemberInput().Materials && (!f.unifiedDM || st.MemberInput().UnifiedDM) && reportedChoice(st) == f.choice
}

func (f remoteFactory) acceptsMaterial(image bool) bool {
	if !f.materials || f.proxy == nil {
		return false
	}
	st := f.status()
	return f.accepts(st) && (!image || st.MemberInput().Images)
}

func memberMaterialLimits(c imageMaterialConfig) roomAttachmentLimits {
	l := attachmentLimits(c)
	l.Materials = true
	l.MaxAttachments = 1
	l.MaxImages = min(1, l.MaxImages)
	l.ImageBytes = min(l.ImageBytes, memberPNGBytes)
	l.TotalBytes = l.ImageBytes
	l.FileBytes = memberTextBytes
	l.MIMETypes = []string{"image/png"}
	return l
}

func (s RoomSnapshot) validMemberAttachments(m RoomMessage) bool {
	if !s.materialDM() || len(m.Attachments) != 1 {
		return false
	}
	if m.Author.Kind == "agent" && (s.Members[0].AgentID != m.Author.ID || s.Members[0].MembershipID != m.AuthorMembershipID) {
		return false
	}
	a := m.Attachments[0]
	if a.Kind == "file" {
		return a.Size <= memberTextBytes && strings.HasSuffix(strings.ToLower(a.Name), ".txt")
	}
	return m.Author.Kind == "human" && a.Kind == "image" && a.Size <= memberPNGBytes && a.MIMEType == "image/png"
}

func memberTextFile(name, data string) bool {
	return name == cleanAttachmentName(name) && strings.HasSuffix(strings.ToLower(name), ".txt") && len(data) > 0 && len(data) <= memberTextBytes && utf8.ValidString(data) && !strings.ContainsRune(data, 0)
}

// The same immutable object is checked again when reconstructing a confirmed
// Work. No file path or draft ID is accepted from the device.
func (s *service) memberDocument(id MemberIdentity, m *agentRoomMessage) error {
	a := &m.Attachments[0]
	meta, data, err := s.store.loadAttachmentContent(agentCallerIdentity(id), a.ID, m.Seq)
	if err != nil || meta.Attachment.Name != a.Name || meta.Attachment.Size != a.Size || !memberTextFile(a.Name, string(data)) {
		return &inputSourceUnavailable{Reason: fmt.Sprintf("Room #%d 的 TXT 附件缺失、已变更或格式不支持，未确认接收。请核对原文件和访问权限。", m.Seq)}
	}
	a.Save = ""
	a.Content = string(data)
	return nil
}

// Recompute the exact original receipt from the retained Room object. The
// Worker checks the original native thread separately. Never inject a second
// image or treat metadata on a replacement thread as the original input.
func (s *service) confirmedMaterial(id MemberIdentity, page inputPageContent, resultDigest, proofDigest string) ([]agentRoomMessage, error) {
	m := &page.roomEntries[0]
	a := m.Attachments[0]
	var result inputPageResult
	var native agent.PageContent
	if a.Kind == "file" {
		if err := s.memberDocument(id, m); err != nil {
			return nil, err
		}
	} else {
		_, data, err := s.store.loadAttachmentContent(agentCallerIdentity(id), a.ID, m.Seq)
		if err != nil {
			return nil, err
		}
		native.PNG = base64.StdEncoding.EncodeToString(data)
		source := fmt.Sprintf("Room #%d", m.Seq)
		page.images = []streamImageCoverage{{Source: source, Positions: []int{1}, Status: "supplied"}}
		result.Images = []streamImageData{{Source: source, Positions: []int{1}, MIME: a.MIMEType, Local: true, Data: native.PNG}}
	}
	body, err := marshalInputBody(projectInputBody(page))
	if err != nil {
		return nil, err
	}
	result.Body = body
	native.Body = string(body)
	encoded, err := marshalPageJSON(result)
	if err != nil || inputstream.Digest(encoded) != resultDigest || link.Fingerprint(native.ReceiptBody()) != proofDigest {
		return nil, errors.New("原附件与已确认的输入不一致，无法续办。")
	}
	// The original thread retains the complete content. Only the source is
	// needed in the continuation, alongside any already published replies.
	m.Attachments[0].Content = ""
	return page.roomEntries, nil
}

type memberFile struct {
	Name    string `json:"name"`
	Content string `json:"content"`
}

// The last proof in a selection may belong to a notification. Recheck
// the original directly delivered Room page against its own native digest.
func (t *remoteTurn) checkDirectReceipt(p *memberCheckpoint, w workContinuation) error {
	if !t.unifiedDM || len(w.Pages) == 0 {
		return nil
	}
	first := w.Pages[0]
	if first.Kind != "room" || first.Segment != nil || first.Through != first.Snapshot.Through || len(first.Locations) != 1 {
		return nil
	}
	digest := p.Body
	if len(w.Pages) > 1 {
		digest = p.FirstBody
	}
	if digest == "" {
		return ErrIdentity
	}
	s := t.input().service
	room, err := s.store.LoadRoom()
	if err != nil {
		return err
	}
	_, err = s.confirmedRoomMessages(room, w.MemberIdentity, first, true, digest)
	return err
}

func (t *remoteTurn) samePublishedFile(p agentRoomMessage, file *memberFile) bool {
	if file == nil {
		return len(p.Attachments) == 0
	}
	if len(p.Attachments) != 1 || p.Attachments[0].Name != file.Name {
		return false
	}
	store := t.input().service.store
	meta, err := store.attachmentMeta(p.Attachments[0].ID)
	return err == nil && meta.SHA256 == link.Fingerprint(file.Content)
}

func (t *remoteTurn) uploadMemberFile(ctx context.Context, call string, file memberFile) (RoomAttachmentInput, error) {
	if !t.materials || !memberTextFile(file.Name, file.Content) {
		return RoomAttachmentInput{}, errors.New("Nothing published. Supply one UTF-8 .txt file up to 8192 bytes without a path.")
	}
	if err := t.memberAuthorized(ctx); err != nil {
		return RoomAttachmentInput{}, err
	}
	id := "file_" + call[:32]
	caller := agentCallerIdentity(t.member)
	_, err := t.input().service.store.uploadAttachment(ctx, attachmentOwner(caller.Author, caller.MembershipID), id, file.Name, strings.NewReader(file.Content))
	if err != nil {
		return RoomAttachmentInput{}, fmt.Errorf("File upload not confirmed. Nothing published: %w", err)
	}
	if err := t.memberAuthorized(ctx); err != nil {
		return RoomAttachmentInput{}, err
	}
	return RoomAttachmentInput{ID: id}, nil
}
