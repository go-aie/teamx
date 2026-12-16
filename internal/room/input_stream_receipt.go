package room

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
)

// The client hashes the final rendered business body. Canonicalization ignores
// object key order/whitespace while preserving all values and array order.
func inputBodyDigest(data []byte) (string, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var body any
	if err := decoder.Decode(&body); err != nil {
		return "", err
	}
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(body); err != nil {
		return "", err
	}
	sum := sha256.Sum256(bytes.TrimSuffix(buffer.Bytes(), []byte("\n")))
	return hex.EncodeToString(sum[:]), nil
}

// A client timeout can precede server preparation cleanup. Close admission and
// join accepted reads before inspecting their final durable delivery state.
// The member's later terminal checkpoint repeats this idempotent join.
func (s *inputSession) finishDelivery() error {
	s.storage.store.finishMCPTurn(s.storage.id, s.execution.Turn)
	return s.confirmationError()
}

// Preserve preparation and receipt failures alongside the pending-page barrier so
// terminal diagnostics explain why the page could not settle.
func (s *inputSession) confirmationError() error {
	barrier := s.storage.barrier(s.execution)
	if barrier == nil {
		return nil
	}
	s.receiptMu.Lock()
	receiptErr, readErr := s.receiptErr, s.readErr
	s.receiptMu.Unlock()
	if receiptErr != nil {
		return errors.Join(readErr, fmt.Errorf("input result receipt confirmation failed: %w", receiptErr), barrier)
	}
	return errors.Join(readErr, barrier)
}

func (s *inputSession) receiveGroupBodies(ctx context.Context, group string, digests []string) (err error) {
	defer func() {
		s.receiptMu.Lock()
		s.receiptErr = err
		s.receiptMu.Unlock()
	}()
	if len(digests) > 256 {
		return ErrRequest
	}
	proof := map[string]bool{}
	for _, digest := range digests {
		if len(digest) != 64 {
			return ErrRequest
		}
		proof[digest] = true
	}
	state, err := s.inputState(ctx)
	if err != nil {
		return err
	}
	calls := []string{}
	for call, binding := range state.Calls {
		if call != group && !strings.HasPrefix(call, group+"/") {
			continue
		}
		var page string
		for _, a := range state.Attempts {
			if a.Request == binding.Request && (a.Phase == "awaiting_confirmation" || a.Phase == "settled") {
				page = a.ID
				break
			}
		}
		if page == "" {
			// Binding can precede a safe failure before any result exists.
			continue
		}
		data, err := s.inputResult(ctx, page)
		if err != nil {
			return err
		}
		var saved inputPageResult
		if err = json.Unmarshal(data, &saved); err != nil {
			return err
		}
		rendered, err := saved.mcpResult()
		if err != nil {
			return err
		}
		body, ok := rendered.Content[0].(mcp.TextContent)
		if !ok {
			return ErrInvalid
		}
		expected, err := inputBodyDigest([]byte(body.Text))
		if err != nil {
			return err
		}
		if !proof[expected] {
			return ErrRequest
		}
		calls = append(calls, call)
	}
	// Once the entire proof is verified, a disconnected HTTP waiter must
	// not interrupt settlement. receiveCall still checks the original turn,
	// access and shutdown gates and joins the admitted read.
	ctx = context.WithoutCancel(ctx)
	for _, call := range calls {
		if err = s.receiveCall(ctx, call); err != nil {
			return err
		}
	}
	return nil
}
