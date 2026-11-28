package room

// Guidance belongs to the operation, not a second Room message. Empty guidance
// preserves existing callers and saved operations; new text uses Room's limit.
func validInteractionMessage(message string) bool {
	return message == "" || len(message) <= maxTextBytes && validText(message)
}
