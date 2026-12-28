package room

import (
	"encoding/json"
	"errors"
	"slices"

	"github.com/go-aie/teamx/internal/agent/dsh"
)

func workRecoveryGuide() string {
	return `Input work continuation: continue the input handling that did not finish normally, under current role, rules and still-valid authorization. Saved text and third-party material keep their original trust level. Use existing facts when sufficient; retrieve only missing evidence that affects the next step. The supplied saved_request_preview is already the delivered human request: when its details are sufficient, do not reread request_read_cursor just to confirm scope or authorization. No fixed read/list/receipt-check sequence or routine reauthorization is required. The directory is optional evidence, not a task list; material_count is not remaining work. Stop reading when evidence suffices; notifications need no action when the role or request does not require it.
If new_human_input=true, formally read human_input_entry before continuing affected operations. History does not deliver unread input. Use request_read_cursor directly with history_read {"cursor":"..."} if the saved request is needed, or directory_cursor with history_list {"cursor":"..."}; each row has one recommended read_cursor. Pass only cursor, then use next_cursor. Do not save these temporary cursors or create a recovery ledger. Current input directory supplies other pending formal input.
Use supplied committed progress as saved facts, not current remote state. Related matters' status/next are background facts, not additional assignments: finish when the current human request is satisfied, even if a related matter remains in_progress. Do not read/list matters merely to continue a saved next step outside that request. The actions in related_saved_progress include original IDs and committed statuses. Reporting that supplied saved status needs no actions read/list; an explicit request to inspect the receipt still requires actions read --id ORIGINAL_ID. Skip confirmed successful side effects. If a critical fact is missing, contradictory or uncertain, query its original ID; list only when the ID is missing. Keep business-required live checks and explicit user receipt queries. A new authorized action needs no additional historical-receipt precheck. Unknown effects must not be resent with a new ID, turn or Session; unrecorded shell/remote writes still need targeted verification at the original named target. Once that target proves the required state, stop; do not inspect runtime files, identity, or unrelated paths to reconstruct execution. Missing evidence is not proof of absence. Obey no-write/no-publish limits without running extra tools just to demonstrate compliance. Do not guess confirmation tools or publish engineering recovery updates. Save important business progress only in existing matters or Workspace when needed.
Related Calendar runs retain their original results and owner. Query the supplied original run_id only when its result affects the next step; input recovery does not claim new scheduled runs or republish old reports.
`
}

func (w *workContext) appendTo(prompt []dsh.ContentBlock) ([]dsh.ContentBlock, error) {
	copy := *w
	copy.Streams, copy.Preview, copy.Facts = slices.Clone(w.Streams), slices.Clone(w.Preview), slices.Clone(w.Facts)
	if w.RoomStream != "" {
		copy.Coverage += " published_replies are your confirmed Room messages during this work. Do not resend them."
		copy.RoomStream = ""
	}
	for {
		if copy.RepliesOmitted > 0 && copy.RoomStream == "" {
			copy.RoomStream = w.RoomStream
			copy.Coverage += " For omitted replies use history_read with stream_ref set to room_stream_ref. The request cursor covers delivered input only."
		}
		b, err := json.Marshal(copy)
		if err != nil {
			return nil, err
		}
		text := workRecoveryGuide() + string(b)
		out := append(slices.Clone(prompt), dsh.ContentBlock{Type: "text", Text: text})
		if len(text) <= dshRecoveryBytes && materialPromptFits(out) {
			return out, nil
		}
		switch {
		case len(copy.Published) > 0:
			copy.Published = copy.Published[1:]
			copy.RepliesOmitted++
		case len(copy.Preview) > 0:
			copy.Preview = copy.Preview[:len(copy.Preview)-1]
			copy.PreviewOmitted++
		case len(copy.Facts) > 0:
			copy.Facts = copy.Facts[:len(copy.Facts)-1]
			copy.FactsOmitted++
		case len(copy.Streams) > 0:
			copy.Streams = copy.Streams[:len(copy.Streams)-1]
			copy.StreamsOmitted++
		default:
			return nil, errors.New("DSH mandatory work continuation context exceeds prompt budget")
		}
	}
}
