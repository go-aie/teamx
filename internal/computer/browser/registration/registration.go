// Package registration pins the same Chrome identity in TeamX and its native relay.
package registration

// Set only after the Chrome Web Store listing is live. Empty selects local loading.
const StoreID = ""
const LocalID = "lecldnppbjlpldknihppgdpeflojlpda"
const Worktab = "2"
const Presence = "status-v3.lock"
const Compatible = "status-worktab-" + Worktab + ".lock"
const Probe = "teamx-worktab-status"

func Origin(id string) string {
	if id == "" {
		id = LocalID
	}
	return "chrome-extension://" + id + "/"
}
