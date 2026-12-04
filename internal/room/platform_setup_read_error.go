package room

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/go-aie/teamx/internal/app/platformtools"
	"net/http"
)

func writePlatformSetupReadError(w http.ResponseWriter, err error) {
	var read *platformtools.ReadError
	if errors.As(err, &read) && read.Status >= 400 && read.Status <= 599 && json.Valid(read.Body) {
		w.WriteHeader(read.Status)
		_ = json.NewEncoder(w).Encode(read.Body)
		return
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		status, code := http.StatusRequestTimeout, "cancelled"
		if errors.Is(err, context.DeadlineExceeded) {
			status, code = http.StatusGatewayTimeout, "timeout"
		}
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(struct {
			Code string `json:"code"`
		}{code})
		return
	}
	writeAPIError(w, toolRuntimeError(err))
}
