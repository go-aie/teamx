package workerlink

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

const PairAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

type BindingState string

const (
	BindingActive  BindingState = "active"
	BindingExpired BindingState = "expired"
	BindingRevoked BindingState = "revoked"
)

// ID identifies the web application, or the device fingerprint for a
// binding check. Both require the device's own key.
type PairRequest struct {
	Action, ID string
	// On binding checks only, correlate the existing device with the web
	// command that was run. This never selects or authorizes a candidate.
	PairID string `json:",omitempty"`
	Hello  Hello
}

type PairResult struct {
	ID       string
	Scope    Scope
	Expires  time.Time
	Approved bool
	Code     string       `json:",omitempty"`
	Binding  BindingState `json:",omitempty"`
}

var ErrPairDenied = errors.New("配对申请无效、已结束或已选择其他设备。请在「设置 → 协作」中重新添加设备")

// Pair retries only idempotent requests. After an ambiguous submission the caller checks
// the original application with the same device key.
func (c *Connector) Pair(ctx context.Context, q PairRequest, key string) (PairResult, error) {
	for delay := time.Second; ; delay = min(2*delay, 8*time.Second) {
		result, err := c.pairOnce(ctx, q, key)
		if err != errRetry || q.Action == "submit" {
			return result, err
		}
		select {
		case <-ctx.Done():
			return PairResult{}, ctx.Err()
		case <-time.After(delay):
		}
	}
}

func (c *Connector) pairOnce(ctx context.Context, q PairRequest, key string) (PairResult, error) {
	var result PairResult
	res, err := c.post(ctx, "pair", key, q)
	if err != nil {
		return result, err
	}
	// Older servers reject unknown JSON fields. Preserve their binding check
	// without the optional web hint, never retry a refusal as a new pairing.
	if res.StatusCode == http.StatusBadRequest && q.Action == "binding" && q.PairID != "" {
		res.Body.Close()
		q.PairID = ""
		return c.pairOnce(ctx, q, key)
	}
	defer res.Body.Close()
	if q.Action != "binding" && (res.StatusCode == http.StatusGone || res.StatusCode == http.StatusForbidden && q.Action != "status") {
		return result, ErrPairDenied
	}
	if res.StatusCode != 200 {
		return result, fmt.Errorf("Worker pairing HTTP %d", res.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&result); err != nil {
		if errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) {
			return result, errRetry
		}
		return result, ErrProtocol
	}
	if result.ID == "" || !result.Scope.Valid() || !result.Scope.Execution || q.ID != result.ID {
		return result, ErrProtocol
	}
	return result, nil
}
