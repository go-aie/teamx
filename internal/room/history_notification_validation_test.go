package room

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/lark"
)

func TestHistoryValidatesSavedNotificationWithProvider(t *testing.T) {
	for _, attempt := range []bool{false, true} {
		t.Run(map[bool]string{false: "resolution", true: "last_attempt"}[attempt], func(t *testing.T) {
			h, p, svc, id := platformReaderFixture(t)
			item := ownLarkItem("history-native", "om_saved", false)
			item.Route = storedGitLab(id, "route", "events", "7", "42", "").Route
			receivePlatform(t, p, item)
			svc.referenceResolver = func(_ context.Context, _ MemberIdentity, source platform.SourceRef) (platform.TargetResolution, platform.AccessContext, error) {
				return lark.ResolveNotification(source, time.Now().UTC()), platform.AccessContext{}, nil
			}
			s := startPlatformReader(t, h, p, svc, 1)
			ref := streamFor(t, s, item.Text)
			page := deliverPlatform(t, s, ref, "formal")
			if len(page.Entries) != 1 {
				t.Fatal(page)
			}
			link, err := h.store.readFollowupSource(id, 0, page.Entries[0].Source.Ref)
			if err != nil || link.Resolution.EvidenceSource != lark.NotificationEvidence {
				t.Fatal(link, err)
			}
			path := h.store.inputEventPath(InboxEntry{MemberIdentity: id, Location: link.Location, sourceRef: link.SourceRef})
			if attempt {
				link.LastAttempt = &followupResolutionAttempt{Resolution: link.Resolution}
				if err := h.store.save(path, link, followupBytes); err != nil {
					t.Fatal(err)
				}
			}
			before := historyTree(t, h.store.dir)
			body, _ := historyRead(t, s, "valid", ref, 20)
			if len(body.Entries) != 1 || !reflect.DeepEqual(before, historyTree(t, h.store.dir)) {
				t.Fatal("history changed consumption or saved facts", body)
			}
			// A provider mismatch must still fail closed on a fresh history query.
			if attempt {
				link.LastAttempt.Resolution.Account.ID.Value = "ou_foreign"
			} else {
				link.Resolution.Account.ID.Value = "ou_foreign"
			}
			if err := h.store.save(path, link, followupBytes); err != nil {
				t.Fatal(err)
			}
			_, err = s.historyCall(h.ctx, "tampered", "history_read", mustJSON(t, historyReadRequest{Stream: ref}))
			if !errors.Is(err, platform.ErrReference) {
				t.Fatal("provider mismatch escaped validation", err)
			}
		})
	}
}
