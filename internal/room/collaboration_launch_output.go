package room

import (
	"encoding/json"
	"io"
)

// The source Agent needs the saved stage and the original card/Room reference,
// not the startup card's full task bodies, internal policy or account bindings.
// Browser/card APIs keep their existing complete representation.
func writeCollaborationLaunchOutput(out io.Writer, data json.RawMessage) error {
	var shape struct {
		Schema  int                   `json:"schema"`
		Startup *collaborationStartup `json:"startup"`
	}
	if err := json.Unmarshal(data, &shape); err != nil {
		return err
	}
	if shape.Schema != 0 {
		var card collaborationStartup
		if err := json.Unmarshal(data, &card); err != nil {
			return err
		}
		return writeJSON(out, collaborationStartupLaunchReceipt(card))
	}
	if shape.Startup != nil {
		var view collaborationLaunchView
		if err := json.Unmarshal(data, &view); err != nil {
			return err
		}
		view.Startup = nil
		view.Selection = &collaborationLaunchSelection{OperationID: shape.Startup.ID, Status: shape.Startup.Status}
		return writeJSON(out, view)
	}
	return writeOutput(out, data)
}

// The operation already owns the human-facing reply, just like platform cards.
const collaborationStartupWaitingNext = "The original startup card already displays the guidance and current settings. End this source turn without send, another reply, polling or waiting for clicks. The original human confirms in that card; do not change the launch ID/input."

func collaborationStartupLaunchReceipt(card collaborationStartup) collaborationLaunchView {
	if card.Launch != nil {
		view := *card.Launch
		view.Startup = nil
		return view
	}
	view := collaborationLaunchNeedsInput(collaborationConversationRequest{OperationID: card.ID, Input: card.Initial}, "integration", collaborationStartupWaitingNext)
	view.Status = "awaiting_confirmation"
	view.Query = collaborationLaunchStatusQuery{OperationID: card.ID}
	view.Selection = &collaborationLaunchSelection{OperationID: card.ID, Status: card.Status}
	if card.Selection.Integration.NativeID != "" {
		view.Missing = []string{"confirmation"}
	}
	if card.Status == "cancelled" {
		view.Status, view.NextAction = "startup_cancelled", "原协作启动已取消；新的启动需要用户新的明确请求。"
	} else if card.Status == "accepted" {
		view.Status, view.NextAction = "startup_accepted", "继续原协作启动卡片，保留原启动 ID。"
		view.Effects = collaborationLaunchEffects{Room: "unknown", Workspace: "unknown", Lead: "unknown", Dispatch: "unknown"}
	}
	return view
}
