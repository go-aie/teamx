package scion

import (
	"encoding/json"
	"fmt"
)

// NativeErrorCode exposes only recognized codes, never remote diagnostic text.
func NativeErrorCode(exit int, output []byte) string {
	var failure struct {
		Schema string `json:"schema"`
		Reason string `json:"reason"`
		Exit   int    `json:"exit_code"`
	}
	if exit == 5 && json.Unmarshal(output, &failure) == nil &&
		failure.Schema == "scion.cli.error/v1" && failure.Reason == "PERMISSION_DENIED" && failure.Exit == exit {
		return "permission_denied"
	}
	return fmt.Sprintf("native_exit_%d", exit)
}
