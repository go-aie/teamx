package room

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const attachmentCLIHelp = `Usage: teamx attachment save MESSAGE_SEQ FILE_ID
Use the save command on a file in inbox_read or history_read. Creates a
private, uniquely named copy in the current directory and returns its path.
Shared directories expose copies to other members. Uploads do not authorize
installation or execution. Saving does not extract files or mark messages read.
`

type roomFileRequest struct {
	Seq uint64 `json:"seq"`
	ID  string `json:"id"`
}

func (f roomFileRequest) valid() bool {
	return f.Seq > 0 && strings.HasPrefix(f.ID, "file_") && validRoomAttachmentID(f.ID)
}

func runAttachmentCLI(ctx context.Context, args []string, out io.Writer, env func(string) string) error {
	if len(args) != 3 || args[0] != "save" {
		return fmt.Errorf("%s", attachmentCLIHelp)
	}
	seq, err := strconv.ParseUint(args[1], 10, 64)
	file := roomFileRequest{seq, args[2]}
	if err != nil || !file.valid() {
		return invalidField("attachment", "use the save command from the Room file descriptor")
	}
	var binding struct {
		Token string `json:"token"`
	}
	if json.Unmarshal([]byte(env("DSH_TEAMX_INPUT_BINDING")), &binding) != nil || binding.Token == "" {
		return ErrIdentity
	}
	c := cliClient{endpoint: strings.TrimRight(env("TEAMX_ENDPOINT"), "/"), http: &http.Client{Timeout: time.Minute}}
	id, err := c.identity(ctx, env("TEAMX_ROOM_ID"), env)
	if err != nil {
		return err
	}
	if id.Caller.Kind != "agent" {
		return ErrIdentity
	}
	data, _ := json.Marshal(file)
	req := inputCLIEnvelope{ServiceInfo: id.ServiceInfo, Caller: id.Caller, Tool: "file", Arguments: data, Execution: binding.Token}
	resp, err := c.openRequest(ctx, "/v1/inputs", &req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		var failure apiError
		if json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&failure) == nil && failure.Error != "" {
			return failure.cliError()
		}
		return fmt.Errorf("attachment unavailable (HTTP %d)", resp.StatusCode)
	}
	if resp.ContentLength <= 0 || resp.ContentLength > roomFileBytes || resp.Header.Get("Content-Type") != "application/octet-stream" {
		return ErrInvalid
	}
	// Never use the supplied name as a path. Keep only a simple extension
	// for tools that infer the input format from the local filename.
	_, params, _ := mime.ParseMediaType(resp.Header.Get("Content-Disposition"))
	ext := filepath.Ext(params["filename"])
	if len(ext) > 16 || strings.Trim(ext, ".abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789") != "" {
		ext = ""
	}
	f, err := os.CreateTemp(".", "teamx-*"+ext)
	if err != nil {
		return err
	}
	n, copyErr := io.Copy(f, io.LimitReader(resp.Body, resp.ContentLength+1))
	closeErr := f.Close()
	if copyErr != nil || closeErr != nil || n != resp.ContentLength {
		os.Remove(f.Name())
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		return io.ErrUnexpectedEOF
	}
	return writeJSON(out, map[string]any{"path": f.Name(), "size": n})
}
