package room

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"
)

// Secret-bearing configuration is read from a private file, never a flag or a
// response. Administration uses the same local-only token gate as user status.
func (app Application) runApplicationManagement(args []string, stdout, stderr io.Writer, control *platforms.OAuthApplications) error {
	if control == nil {
		return ErrRequest
	}
	command, err := control.ParseCommand(args, stderr)
	if err != nil {
		return err
	}
	if command.Help {
		return nil
	}
	c, err := app.readAccessConfig(command.ConfigPath)
	if err != nil {
		return err
	}
	if c.Deployment.Mode != "multi-user" || !deploymentApplicationEnabled(c, control.Provider) {
		return errors.New("managed application provider is not selected")
	}
	token, err := readAdminToken(adminTokenPath(c))
	if err != nil {
		return err
	}
	var input []byte
	if command.Action == "configure" {
		info, e := os.Lstat(command.InputPath)
		if e != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() > 32<<10 {
			return errors.New("application input requires a private 0600 regular file")
		}
		input, err = os.ReadFile(command.InputPath)
		if err != nil {
			return err
		}
		if len(input) > 32<<10 {
			return ErrRequest
		}
	}
	data, err := control.PrepareCommand(command, input, c.Server.PublicBaseURL+control.CallbackPath, newOpaqueID)
	if err != nil {
		return err
	}
	listen := "127.0.0.1:8088"
	if c.Server.Listen != nil {
		listen = *c.Server.Listen
	}
	method := http.MethodGet
	var body io.Reader
	if data != nil {
		method = http.MethodPost
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, internalAccessEndpoint(listen)+control.Path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 40 * time.Second, Transport: &http.Transport{Proxy: nil}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("local application management endpoint unavailable")
	}
	defer resp.Body.Close()
	response, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != 200 {
		return fmt.Errorf("application management did not complete (HTTP %d); inspect list and settle before retrying", resp.StatusCode)
	}
	_, err = stdout.Write(append(response, '\n'))
	return err
}
