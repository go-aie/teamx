package scion

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-aie/teamx/internal/platform"
)

// InspectTokenIssuer uses the official read-only WhoAmI RPC because pinned scn
// omits its scoped/principal_kind fields. Only an authenticated unscoped human
// may issue the same-subject exact-target credential. This is not an RPC tool.
func InspectTokenIssuer(ctx context.Context, origin, subject string, values map[string]string, transport http.RoundTripper) error {
	secret, err := preparedScionCredential(origin, values)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, origin+"/scion.v1.AuthService/WhoAmI", bytes.NewReader([]byte{0, 0, 0, 0, 0}))
	if err != nil {
		return ErrTaskRequest
	}
	req.Header.Set("Authorization", "Bearer "+secret)
	req.Header.Set("Content-Type", "application/grpc-web+proto")
	req.Header.Set("X-Grpc-Web", "1")
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	r, err := client.Do(req)
	if err != nil {
		return ErrTaskUnavailable
	}
	defer r.Body.Close()
	b, err := io.ReadAll(io.LimitReader(r.Body, 65537))
	if err != nil || len(b) > 65536 || r.StatusCode != 200 || r.Header.Get("Content-Type") != "application/grpc-web+proto" {
		return ErrTaskResponse
	}
	var message []byte
	trailers := false
	for len(b) > 0 {
		if len(b) < 5 {
			return ErrTaskResponse
		}
		flags, n := b[0], int(binary.BigEndian.Uint32(b[1:5]))
		b = b[5:]
		if n > len(b) {
			return ErrTaskResponse
		}
		switch flags {
		case 0:
			if message != nil || trailers {
				return ErrTaskResponse
			}
			message = append([]byte{}, b[:n]...)
		case 128:
			if trailers || message == nil {
				return ErrTaskResponse
			}
			lines := strings.Split(string(b[:n]), "\r\n")
			status := ""
			for _, line := range lines {
				if strings.HasPrefix(strings.ToLower(line), "grpc-status:") {
					if status != "" {
						return ErrTaskResponse
					}
					status = strings.TrimSpace(strings.SplitN(line, ":", 2)[1])
				}
			}
			if status != "0" {
				return ErrTaskPermission
			}
			trailers = true
		default:
			return ErrTaskResponse
		}
		b = b[n:]
	}
	if !trailers {
		return ErrTaskResponse
	}
	fields := map[uint64][]byte{}
	numbers := map[uint64]uint64{}
	for len(message) > 0 {
		key, n := binary.Uvarint(message)
		if n <= 0 || key>>3 == 0 {
			return ErrTaskResponse
		}
		message = message[n:]
		field := key >> 3
		switch key & 7 {
		case 0:
			value, n := binary.Uvarint(message)
			if n <= 0 {
				return ErrTaskResponse
			}
			message = message[n:]
			if _, ok := numbers[field]; ok {
				return ErrTaskResponse
			}
			numbers[field] = value
		case 2:
			size, n := binary.Uvarint(message)
			if n <= 0 || size > uint64(len(message)-n) {
				return ErrTaskResponse
			}
			message = message[n:]
			if field != 2 {
				if _, ok := fields[field]; ok {
					return ErrTaskResponse
				}
				fields[field] = append([]byte{}, message[:int(size)]...)
			}
			message = message[int(size):]
		default:
			return ErrTaskResponse
		}
	}
	if string(fields[1]) != subject || numbers[3] != 1 || numbers[5] != 0 || string(fields[8]) != "human" || len(fields[10]) == 0 || numbers[4] != 0 && numbers[4] <= uint64(time.Now().UnixMilli()) {
		return ErrTaskPermission
	}
	return nil
}

type RestrictedReviewLand struct {
	Number          int64
	RequestID, Head string
	Revision        uint32
	Lease           TaskLease
}

// RestrictedReviewLandHTTP is the one official REST mutation needed by the
// managed adapter. The selected transport and Call still own physical I/O.
func RestrictedReviewLandHTTP(ctx context.Context, origin, repo, token string, q RestrictedReviewLand, transport http.RoundTripper) (TaskHTTPResponse, error) {
	if !validInstance(origin) || !validRepository(repo) || !platform.ValidCredential(token) || q.Number <= 0 || q.RequestID == "" || len(q.RequestID) > 128 || !validObjectID(q.Head) || q.Revision == 0 || !q.Lease.valid(repo) {
		return TaskHTTPResponse{}, ErrTaskRequest
	}
	for _, c := range q.RequestID {
		if c < 32 || c > 126 {
			return TaskHTTPResponse{}, ErrTaskRequest
		}
	}
	body, _ := json.Marshal(map[string]any{"requestId": q.RequestID, "expectedRevision": q.Revision, "expectedHead": q.Head, "deleteBranch": false, "strategy": "MERGE_STRATEGY_MERGE_COMMIT", "issueGuard": map[string]any{"issueNumber": strconv.FormatInt(q.Lease.Number, 10), "runId": q.Lease.RunID, "fencingToken": strconv.FormatUint(q.Lease.FencingToken, 10)}})
	path := strings.TrimSuffix(taskAPIPath(repo), "/issues") + "/reviews/" + strconv.FormatInt(q.Number, 10) + "/land"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, origin+path, bytes.NewReader(body))
	if err != nil {
		return TaskHTTPResponse{}, ErrTaskRequest
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	r, err := client.Do(req)
	if err != nil {
		return TaskHTTPResponse{}, ErrTaskUnknown
	}
	defer r.Body.Close()
	b, err := io.ReadAll(io.LimitReader(r.Body, MaxNotificationOutput+1))
	if err != nil || len(b) > MaxNotificationOutput || ctx.Err() != nil {
		return TaskHTTPResponse{}, ErrTaskUnknown
	}
	return TaskHTTPResponse{Status: r.StatusCode, Data: b}, nil
}
