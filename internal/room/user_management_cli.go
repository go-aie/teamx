package room

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"time"
)

func runUserManagement(args []string, stdout, stderr io.Writer) error {
	action := "list"
	if len(args) > 0 && (args[0] == "list" || args[0] == "disable" || args[0] == "enable" || args[0] == "create" || args[0] == "reset") {
		action = args[0]
		args = args[1:]
	}
	flags := flag.NewFlagSet("access users", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() {
		fmt.Fprintln(stderr, "Usage: teamx access users <list | disable --user ID | enable --user ID | create --name NAME | reset --user ID> --config FILE")
		fmt.Fprintln(stderr, "Only local accounts support create and reset. Save the returned token securely. It is displayed once.")
		flags.PrintDefaults()
	}
	path := flags.String("config", "", "deployment config.toml")
	user := flags.String("user", "", "stable local user ID")
	name := flags.String("name", "", "unique local account name (1-64 lowercase letters, digits, dots, underscores or hyphens, starting with a letter or digit)")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 || *path == "" || action != "create" && *name != "" {
		return ErrRequest
	}
	var input userManagementInput
	switch action {
	case "list":
		if *user != "" {
			return ErrRequest
		}
	case "create":
		if *user != "" || !validLocalName(*name) {
			return errors.New("create requires --name matching [a-z0-9][a-z0-9._-]{0,63}")
		}
		input.Action, input.Name = action, *name
	default:
		if !validOperatorID(*user) {
			return errors.New("use --user with the stable ID from access users list")
		}
		input.UserID = *user
		switch action {
		case "reset":
			input.Action = action
		case "enable":
			input.Status = "active"
		case "disable":
			input.Status = "disabled"
		}
	}
	c, err := readStartupConfig(*path, true, false)
	if err != nil {
		return err
	}
	if c.Deployment.Mode != "multi-user" {
		return errors.New("user management requires a multi-user deployment")
	}
	issuing := input.Action != ""
	if issuing && !c.Deployment.Authentication.local() {
		return errors.New("create and reset require local authentication")
	}
	token, err := readAdminToken(adminTokenPath(c))
	if err != nil {
		return err
	}
	listen := "127.0.0.1:8088"
	if c.Server.Listen != nil {
		listen = *c.Server.Listen
	}
	method := http.MethodGet
	var body io.Reader
	if action != "list" {
		data, _ := json.Marshal(input)
		body = bytes.NewReader(data)
		method = http.MethodPost
	}
	req, err := http.NewRequest(method, internalAccessEndpoint(listen)+"/v1/deployment/users", body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	client := &http.Client{Timeout: 40 * time.Second, Transport: &http.Transport{Proxy: nil}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	uncertain := errors.New("credential delivery uncertain. Check access users list and auth_version first. If requires_restart is true, restart and check again. For an existing account with a lost token, explicitly reset --user ID")
	resp, err := client.Do(req)
	if err != nil {
		if issuing {
			return uncertain
		}
		return errors.New("local deployment management endpoint unavailable")
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		if issuing {
			return uncertain
		}
		return err
	}
	if issuing {
		if resp.StatusCode == http.StatusServiceUnavailable {
			var failure apiError
			if json.Unmarshal(data, &failure) == nil && failure.Code == "credential_changed_settlement_pending" {
				return errors.New("credential changed, but previous work has not settled. Check access users list and service state before explicitly resetting the lost token")
			}
		}
		if resp.StatusCode == http.StatusConflict && action == "create" {
			return errors.New("account name already exists. Check access users list. To replace a lost token, use reset --user ID")
		}
		if resp.StatusCode >= 400 && resp.StatusCode < 500 {
			return fmt.Errorf("credential request rejected (HTTP %d). Check deployment, account and access users list", resp.StatusCode)
		}
		var credential localCredential
		if resp.StatusCode != http.StatusOK || json.Unmarshal(data, &credential) != nil || !validAccessToken(credential.Token) || !validOperatorID(credential.ID) || action == "create" && credential.Name != *name || action == "reset" && credential.ID != *user {
			return uncertain
		}
	}
	if resp.StatusCode != 200 {
		return fmt.Errorf("user management did not complete (HTTP %d); retry or inspect local state", resp.StatusCode)
	}
	err = writeOutput(stdout, data)
	if issuing && err != nil {
		return uncertain
	}
	return err
}
