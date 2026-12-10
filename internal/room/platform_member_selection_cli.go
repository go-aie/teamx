package room

import (
	"context"
	"encoding/json"
	"reflect"

	"github.com/go-aie/teamx/internal/app/platforms"
)

// This adapter uses only the existing selection read, pure provider codecs and
// member receipt read. The caller submits its ordinary complete request through
// the original member route; no server mode or durable state is added.
func platformMemberFromSelection(ctx context.Context, client cliClient, catalog *platforms.Catalog, req platformMemberRequest, id string, version uint64) (platformMemberRequest, json.RawMessage, error) {
	s, err := readMemberSelection(ctx, client, req, id, version)
	if err != nil {
		return req, nil, err
	}
	return platformMemberFromNativeSelection(ctx, client, catalog, req, s, id, version)
}

// CLI conveniences read the same immutable, original-human result. This is
// a client check; only Gmail's existing full-config protocol binds it on server.
func readMemberSelection(ctx context.Context, client cliClient, req platformMemberRequest, id string, version uint64) (platformSelectionView, error) {
	var s platformSelectionView
	if err := client.request(ctx, "/v1/platforms/selection/status", platformSelectionRequest{ServiceInfo: req.ServiceInfo, Caller: req.Caller, OperationID: id}, &s); err != nil {
		return s, err
	}
	if s.ID != id || s.MemberIdentity != req.member() || s.SourceSeq != req.SourceSeq || s.Source.Seq != req.SourceSeq || s.Source.Author != s.SourceAuthor || s.SourceAuthor.Kind != "human" || s.SourceAuthor.ID == "" {
		return s, ErrIdentity
	}
	switch s.Status {
	case "waiting", "cancelled", "expired":
		return s, &requestDiagnostic{cause: ErrRequest, Field: "selection", Reason: "selection_not_completed", Outcome: "not_applied", Message: "selection is " + s.Status + "; no configuration is authorized"}
	case "completed":
	default:
		return s, ErrInvalid
	}
	if s.ResultActor != s.SourceAuthor {
		return s, ErrIdentity
	}
	if s.ResultVersion != version {
		return s, versionConflict("result-version", version, s.ResultVersion, "Use the exact confirmed result; do not retry with guessed versions.")
	}
	return s, nil
}

func platformMemberFromNativeSelection(ctx context.Context, client cliClient, catalog *platforms.Catalog, req platformMemberRequest, s platformSelectionView, id string, version uint64) (platformMemberRequest, json.RawMessage, error) {
	handler, ok := catalog.Selection(s.Account.Provider)
	if !ok || handler.ResultOperation != "member" || !handler.ValidInput(s.Input) || !handler.ValidDraft(s.Input, s.Draft) || !handler.ValidResult(s.evidence()) {
		return req, nil, unsupportedMemberSelection()
	}
	// Only sources with the existing complete native selection adapter qualify.
	// Partial repository/range choices and account choices cannot be converted.
	var app *platforms.NotificationApplication
	channel := ""
	for _, d := range catalog.Definitions() {
		if d.Type.Provider != s.Account.Provider {
			continue
		}
		for _, source := range d.Sources {
			if a := source.Application; a != nil && a.SelectionConfig != nil && a.Settings != nil {
				if app != nil {
					return req, nil, unsupportedMemberSelection()
				}
				app, channel = a, source.ID.Channel
			}
		}
	}
	if app == nil {
		return req, nil, unsupportedMemberSelection()
	}
	cfg, err := app.SelectionConfig(s.evidence(), platformMemberTarget(req.member()))
	if err != nil {
		return req, nil, notificationRoomError(err)
	}
	// Encode the provider's typed configuration, then use its strict settings
	// codec. No filter, subscription or baseline semantics live in this adapter.
	raw, err := json.Marshal(cfg.Config)
	if err != nil {
		return req, nil, err
	}
	if _, err := app.Settings.Decode(raw); err != nil {
		return req, nil, notificationRoomError(err)
	}
	req.OperationID = selectionApplicationID(id, version)
	req.Input = &platformMemberInput{PlatformID: s.Input.PlatformID, PlatformVersion: s.Input.PlatformVersion, NotificationVersion: cfg.Version, Selection: &platforms.SelectionResultReference{OperationID: id, ResultVersion: version}, Notification: &memberNotificationSettings{Channel: channel, Config: raw}}
	if s.Application == nil || s.Application.OperationID != req.OperationID {
		return req, nil, invalidField("application", "the service did not return the original selection binding; check CLI/service modules, without removing the selection reference")
	}
	// The existing selection projection has already looked up the deterministic
	// member ID. pending means absent, not permission to replay an unknown record.
	if s.Application.State == "pending" && s.Application.ResultVersion == 0 {
		return req, nil, nil
	}
	var status struct {
		Operations []json.RawMessage `json:"operations"`
	}
	if err := client.request(ctx, "/v1/platforms/member/status", platformMemberRequest{ServiceInfo: req.ServiceInfo, Caller: req.Caller, OperationID: req.OperationID}, &status); err != nil {
		return req, nil, err
	}
	var op platformMemberOperation
	if len(status.Operations) != 1 || json.Unmarshal(status.Operations[0], &op) != nil {
		return req, nil, ErrInvalid
	}
	if op.Schema != 6 || op.ID != req.OperationID || op.MemberIdentity != req.member() || op.Source.Seq != req.SourceSeq || op.Source.Author != s.SourceAuthor || op.Account != s.Account || op.Kind != "notifications" || !reflect.DeepEqual(normalizePlatformMemberInput(&op.Input), normalizePlatformMemberInput(req.Input)) {
		return req, nil, operationConflict("operation_id", req.OperationID, "original member receipt differs from the confirmed selection input")
	}
	if op.Status != "completed" && op.Status != "failed" && op.Status != "unknown" {
		return req, nil, ErrInvalid
	}
	return req, status.Operations[0], nil
}

func platformMemberFromScionSelection(ctx context.Context, client cliClient, catalog *platforms.Catalog, req platformMemberRequest, id string, version uint64) (platformMemberRequest, error) {
	s, err := readMemberSelection(ctx, client, req, id, version)
	if err != nil {
		return req, err
	}
	h, ok := catalog.Selection("scion")
	if !ok || s.Account.Provider != "scion" || !h.ValidInput(s.Input) || !h.ValidDraft(s.Input, s.Draft) || !h.ValidResult(s.evidence()) {
		return req, unsupportedScionMemberSelection()
	}
	app := scionMemberSelectionApplication(catalog)
	if app == nil {
		return req, unsupportedScionMemberSelection()
	}
	patch, err := app.SelectionPatch(s.evidence())
	if err != nil {
		return req, notificationRoomError(err)
	}
	// Only the provider decodes repository evidence. All other fields retain
	// their original typed flag values and original server validation.
	if req.Input.Scion != nil {
		options := *req.Input.Scion
		options.Repository = patch.Repository
		patch = &options
	}
	if !app.ValidPatch(*patch) {
		return req, invalidField("scion", "use issue only, a valid interval and one reception start")
	}
	req.OperationID = selectionApplicationID(id, version)
	req.Input.PlatformID, req.Input.PlatformVersion = s.Input.PlatformID, s.Input.PlatformVersion
	req.Input.Scion = patch
	return req, nil
}

func unsupportedScionMemberSelection() error {
	return &requestDiagnostic{cause: ErrRequest, Field: "scion-from-selection", Reason: "unsupported_operation", Outcome: "not_applied", Message: "this command requires a confirmed Scion repository selection and its compiled repository patch adapter", Hint: "Account choices only select an account. Read platforms skill --provider scion --topic configuration for the supported follow-on command."}
}

func scionMemberSelectionApplication(catalog *platforms.Catalog) *platforms.RepositoryMemberApplication {
	for _, d := range catalog.Definitions() {
		if d.Type.Provider == "scion" {
			for _, source := range d.Sources {
				if a := source.Application; a != nil && a.LegacyMember != nil && a.LegacyMember.SelectionPatch != nil {
					return a.LegacyMember
				}
			}
		}
	}
	return nil
}

func larkMemberSelectionApplication(catalog *platforms.Catalog) *platforms.RangeNotification {
	for _, d := range catalog.Definitions() {
		if d.Type.Provider == "lark" {
			for _, source := range d.Sources {
				if a := source.Application; a != nil && a.Range != nil && a.Range.SelectionPatch != nil {
					return a.Range
				}
			}
		}
	}
	return nil
}

func platformMemberFromLarkSelection(ctx context.Context, client cliClient, catalog *platforms.Catalog, req platformMemberRequest, id string, version uint64, mode string) (platformMemberRequest, error) {
	s, err := readMemberSelection(ctx, client, req, id, version)
	if err != nil {
		return req, err
	}
	h, ok := catalog.Selection("lark")
	app := larkMemberSelectionApplication(catalog)
	if !ok || app == nil || s.Account.Provider != "lark" || s.Input.Kind != "groups" || !h.ValidInput(s.Input) || !h.ValidDraft(s.Input, s.Draft) || !h.ValidResult(s.evidence()) {
		return req, &requestDiagnostic{cause: ErrRequest, Field: "lark-from-selection", Reason: "unsupported_operation", Outcome: "not_applied", Message: "this command requires a confirmed Feishu group selection and its compiled range patch adapter"}
	}
	patch, err := app.SelectionPatch(s.evidence(), mode)
	if err != nil {
		return req, notificationRoomError(err)
	}
	// Decode into the original typed options so omitted private/mention switches
	// stay omitted. Only the provider interprets IDs, mode and replacement scope.
	if json.Unmarshal(patch, req.Input) != nil {
		return req, ErrInvalid
	}
	raw, err := json.Marshal(req.Input)
	if err != nil || !app.ValidPatch(raw) {
		return req, invalidField("lark-from-selection", "use compatible group switches with the explicit add or replace intent")
	}
	req.OperationID = selectionApplicationID(id, version)
	req.Input.PlatformID, req.Input.PlatformVersion = s.Input.PlatformID, s.Input.PlatformVersion
	return req, nil
}

func unsupportedMemberSelection() error {
	return &requestDiagnostic{cause: ErrRequest, Field: "from-selection", Reason: "unsupported_operation", Outcome: "not_applied", Message: "this selection does not supply a complete native notification config", Hint: "Use the provider's existing complete edit workflow from platforms skill --provider PROVIDER --topic configuration. Account choices only select an account; partial scope choices require the original observed versions and business fields."}
}

func gitlabMemberSelectionApplication(catalog *platforms.Catalog) *platforms.NotificationGroup {
	g := catalog.NotificationGroup("gitlab")
	if g != nil && g.SelectionPatch != nil {
		return g
	}
	return nil
}

func platformMemberFromGitLabSelection(ctx context.Context, client cliClient, catalog *platforms.Catalog, req platformMemberRequest, id string, version uint64) (platformMemberRequest, error) {
	s, err := readMemberSelection(ctx, client, req, id, version)
	if err != nil {
		return req, err
	}
	h, ok := catalog.Selection("gitlab")
	app := gitlabMemberSelectionApplication(catalog)
	if !ok || app == nil || s.Account.Provider != "gitlab" || s.Input.Kind != "projects" || !h.ValidInput(s.Input) || !h.ValidDraft(s.Input, s.Draft) || !h.ValidResult(s.evidence()) {
		return req, &requestDiagnostic{cause: ErrRequest, Field: "gitlab-from-selection", Reason: "unsupported_operation", Outcome: "not_applied", Message: "this command requires a confirmed GitLab project selection and its compiled member patch adapter"}
	}
	patch, err := app.SelectionPatch(s.evidence())
	if err != nil {
		return req, notificationRoomError(err)
	}
	if json.Unmarshal(patch, req.Input) != nil {
		return req, ErrInvalid
	}
	raw, err := json.Marshal(req.Input)
	if err != nil || !app.ValidateMemberInput(raw) {
		return req, invalidField("gitlab-from-selection", "use compatible GitLab source and filter switches")
	}
	req.OperationID = selectionApplicationID(id, version)
	req.Input.PlatformID, req.Input.PlatformVersion = s.Input.PlatformID, s.Input.PlatformVersion
	return req, nil
}
