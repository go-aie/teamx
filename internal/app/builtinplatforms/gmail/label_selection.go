package gmail

import (
	"context"
	"encoding/json"
	"reflect"
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"
	native "github.com/go-aie/teamx/internal/platform/gmail"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/tool"
)

const labelSelectionKind = "gmail_notification_labels"

// BaseConfig freezes settings other than the editable filter. It must have an
// empty filter; the original filter is copied into the initial native draft.
type labelSelectionContext struct {
	Version             int                   `json:"version"`
	SourceID            notification.SourceID `json:"source_id"`
	SubscriptionID      string                `json:"subscription_id"`
	SubscriptionVersion uint64                `json:"subscription_version"`
	BaseConfig          native.Config         `json:"base_config"`
}
type labelSelectionDraft struct {
	Version     int                `json:"version"`
	LabelFilter native.LabelFilter `json:"label_filter"`
}

func decodeLabelContext(in platforms.SelectionInput) (labelSelectionContext, bool) {
	var c labelSelectionContext
	if in.Context == nil || len(*in.Context) > platforms.MaxSelectionContextBytes || !platforms.DecodeSelectionValue(*in.Context, &c) || c.Version != 1 || c.SourceID != native.MessagesSourceID || c.BaseConfig.Version != 2 || c.BaseConfig.PlatformID != in.PlatformID || c.BaseConfig.Target.Mode != "inbox" || !c.BaseConfig.LabelFilter.Empty() || (c.SubscriptionID == "") != (c.SubscriptionVersion == 0) || c.SubscriptionID != "" && !tool.OpaqueID(c.SubscriptionID) {
		return c, false
	}
	cfg, err := native.NormalizeConfig(c.BaseConfig)
	if err != nil || !native.EqualConfig(cfg, c.BaseConfig) || c.SubscriptionID != "" && (c.BaseConfig.BackfillStart.IsZero() || c.BaseConfig.BackfillSeconds != 0) || c.SubscriptionID == "" && (!c.BaseConfig.BackfillStart.IsZero() || c.BaseConfig.BackfillSeconds != 0 || c.BaseConfig.IntervalSeconds != native.DefaultConfig(in.PlatformID).IntervalSeconds) {
		return c, false
	}
	return c, true
}
func decodeLabelDraft(raw *json.RawMessage) (labelSelectionDraft, bool) {
	var d labelSelectionDraft
	if raw == nil || len(*raw) > platforms.MaxSelectionNativeBytes || !platforms.DecodeSelectionValue(*raw, &d) || d.Version != 1 {
		return d, false
	}
	f, err := native.NormalizeLabelFilter(d.LabelFilter)
	d.LabelFilter = f
	return d, err == nil
}
func labelSelection() *platforms.Selection {
	return &platforms.Selection{ResultOperation: "member", Timeout: 30 * time.Second, Target: true,
		ValidInput: func(in platforms.SelectionInput) bool {
			_, ok := decodeLabelContext(in)
			return ok && in.Provider == "gmail" && in.Kind == labelSelectionKind && in.Origin == "" && in.Query == "" && tool.OpaqueID(in.PlatformID) && in.PlatformVersion > 0
		},
		ValidDraft: func(in platforms.SelectionInput, d platforms.SelectionDraft) bool {
			_, ok := decodeLabelDraft(d.Native)
			plain := d
			plain.Native = nil
			return ok && reflect.DeepEqual(plain, platforms.SelectionDraft{})
		},
		ValidResult: func(e platforms.SelectionEvidence) bool {
			return e.Project == nil && len(e.Chats) == 0 && e.Account.Provider == "gmail" && e.Account.Instance == native.Origin && native.ValidSubject(e.Account.ID)
		},
		Summary: func(e platforms.SelectionEvidence) string {
			if e.Status == "completed" {
				return "Gmail 邮件筛选选择已提交，通知保存结果请核对关联成员操作回执。"
			}
			return platforms.SelectionOutcome(e, "Gmail ", "邮件筛选")
		},
		Bind: func(platforms.ConnectionRuntime) platforms.SelectionQueryFunc {
			return func(ctx context.Context, a platforms.SelectionAccess, q platforms.SelectionQuery) (platforms.SelectionQueryResult, error) {
				c, ok := decodeLabelContext(q.Input)
				if !ok || c.BaseConfig.Target != a.Target {
					return platforms.SelectionQueryResult{}, registry.ErrRequest
				}
				if q.Submit {
					if _, ok := decodeLabelDraft(q.Draft.Native); !ok {
						return platforms.SelectionQueryResult{}, registry.ErrRequest
					}
					return platforms.SelectionQueryResult{}, nil
				}
				r, err := queryLabels(ctx, a, platforms.AccountQueryInput{Query: q.Query, PageToken: q.PageToken})
				return platforms.SelectionQueryResult{Candidates: r.Candidates}, err
			}
		},
	}
}
func labelSelectionConfig(e platforms.SelectionEvidence, target notification.Target) (platforms.NotificationSelectionConfig, error) {
	c, ok := decodeLabelContext(e.Input)
	d, valid := decodeLabelDraft(e.Draft.Native)
	if !ok || !valid || e.Status != "completed" || c.BaseConfig.Target != target {
		return platforms.NotificationSelectionConfig{}, notification.ErrRequest
	}
	cfg := c.BaseConfig
	cfg.LabelFilter = d.LabelFilter
	cfg, err := native.NormalizeConfig(cfg)
	return platforms.NotificationSelectionConfig{Config: cfg, SubscriptionID: c.SubscriptionID, Version: c.SubscriptionVersion}, err
}

func validLabelSelectionReceipt(e platforms.SelectionEvidence, target notification.Target, value any, status string) bool {
	expected, err := labelSelectionConfig(e, target)
	got, ok := value.(native.Config)
	if err != nil || !ok {
		return false
	}
	want := expected.Config.(native.Config)
	if expected.SubscriptionID == "" && status != "failed" {
		if got.BackfillStart.IsZero() {
			return false
		}
		want.BackfillStart = got.BackfillStart
	}
	return native.EqualConfig(want, got)
}

const labelSelectionSkill = `Gmail notification label selection (personal account; read-only Google access).
When a human needs clickable label choices, create a gmail_notification_labels card in the original conversation. Do not ask them to type label IDs or substitute a directory JSON dump. Reuse the exact verified Gmail connection and current member. Do not reconnect, enable mail tools or change Gmail mailbox labels/rules.
1. Observe platforms member get --platform-id ID --platform-version V. Freeze its notification.subscription_id / subscription_version and complete notification.config. Preserve enabled, interval and frozen backfill_start for an existing subscription, including paused intent. If absent, use Gmail Config v2 defaults (INBOX, 60s, backfill_seconds 0, exact inbox target); enabled reflects the original explicit human intent. First start is assigned by the server when actually saved.
2. Copy the original label_filter into native draft {"version":1,"label_filter":{"include_any":[],"exclude_any":[]}} (replace arrays with the observed selections). In a separate base_config copy clear label_filter to both empty arrays, preserving every other field. Immutable context is {"version":1,"source_id":{"provider":"gmail","channel":"messages"},"subscription_id":"OBSERVED_OR_EMPTY","subscription_version":OBSERVED_OR_0,"base_config":BASE_CONFIG}. Context max 8 KiB, native draft max 16 KiB; entire selection request max 32 KiB. IDs obey the notification filter limits. Do not guess IDs from names; optional preselection requires a complete directory, exact unique name and the human's intended replace/append semantics. Preserve unrelated exclusions.
3. Run platforms selection start --provider gmail --kind gmail_notification_labels --platform-id ID --platform-version V --context CONTEXT_JSON --native NATIVE_JSON --operation-id OPAQUE --source-seq ORIGINAL_HUMAN_SEQ --notify inbox [--message SHORT_GUIDANCE]. End the turn after the start receipt. No polling for clicks. The card owns search, groups, multi-select, refresh, draft save, clear, cancellation and full-settings navigation. Selection update --native JSON replaces only the editable native filter, never context or enable intent. Closing a page does not cancel.
4. When user_selection arrives, formally read it. result_ref platforms/selection/PICK_ID is a resource reference: extract only its final 32-hex PICK_ID for --operation-id and --from-selection; never pass the full resource path as an ID. Use platforms selection status --operation-id PICK_ID. Waiting, cancelled or expired do not authorize configuration. For completed/result_version 1, use the confirmed-selection command below with the exact result ID/version and original human source sequence.
5. {{CONFIRMED_SELECTION_COMMAND}}
The CLI reads the immutable selection, uses the provider's frozen context and confirmed native filter to construct the original complete member request, and checks the existing application receipt. Do not assemble configuration JSON, override platform/operation IDs, enabled, filters or observed versions, read a newer version or merge newer settings. Existing completed, failed or unknown receipts are returned without another configuration submission. The original deterministic application ID, member, account, source and selection binding remain intact; no second human confirmation is needed. On a lost response, query platforms member status --operation-id APPLICATION_ID from selection.application.operation_id before any further action; never change the ID to replay.
6. Read the actual member receipt before claiming saved. completed with result.status applied/preserved means this operation saved settings. A conflict means "通知设置已变化，请载入最新设置后重新确认"; stop rather than refreshing the frozen version. failed/unknown/pending and continuation handled/consumed are distinct from saved. Do not automatically replay. Acknowledge the exact selection result version after reconciling the receipt, including a reported failure or unknown; acknowledgement applies no configuration. Historical receipts describe that operation, not necessarily current settings.
The Settings > current member > Gmail > 邮件筛选 path uses the same filter and final writer. Either entry can make the other draft stale. Reopen explicitly with latest observed settings after a conflict; never silently merge and resubmit. Both arrays empty means all INBOX new messages. Deleted include IDs never widen to all; deleted exclusions may stop excluding. Directory failure does not clear selections or prove deletion. Rules apply to unprocessed candidates, preserve pending/progress and never replay old mail. Gmail mail search and notifications are independent. No previews that fetch extra mail, writes, attachments or Linux multi-user.
`
