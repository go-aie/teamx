// Package registration pins the same Chrome identity in TeamX and its native relay.
package registration

// Set only after the Chrome Web Store listing is live. Empty selects local loading.
const StoreID = ""
const LocalID = "lecldnppbjlpldknihppgdpeflojlpda"
const Probe = "teamx-worktab-status"

func Origin(id string) string {
	if id == "" {
		id = LocalID
	}
	return "chrome-extension://" + id + "/"
}
