package room

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"
)

func accessConfigFlag(flags *flag.FlagSet) *string {
	var path string
	flags.Func("config", "指定部署的 config.toml，默认从当前 teamx 的安装登记读取", func(value string) error {
		if value == "" {
			return errors.New("--config 需要文件路径")
		}
		path = value
		return nil
	})
	return &path
}

func accessConfigPath(explicit string) (string, error) {
	if explicit != "" {
		return explicit, nil
	}
	executable, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("无法定位当前程序，请用 --config FILE 指定 config.toml（%w）", err)
	}
	path, err := installedAccessConfig(executable, os.Geteuid())
	if err != nil {
		return "", fmt.Errorf("无法确定部署配置，请核对安装和服务账号，或用 --config FILE 指定 config.toml（%w）", err)
	}
	return path, nil
}

func (app Application) readAccessConfig(explicit string) (startupConfig, error) {
	path, err := accessConfigPath(explicit)
	if err != nil {
		return startupConfig{}, err
	}
	c, err := app.readDeployment(path, true, false)
	if err == nil && c.Deployment.Mode == "multi-user" {
		err = checkDeploymentRoot(c)
	}
	return c, err
}

func (app Application) runUserManagement(args []string, stdout, stderr io.Writer) error {
	action := "list"
	if len(args) > 0 && (args[0] == "list" || args[0] == "disable" || args[0] == "enable" || args[0] == "create" || args[0] == "reset" || args[0] == "delete") {
		action = args[0]
		args = args[1:]
	}
	flags := flag.NewFlagSet("access users", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() {
		fmt.Fprintln(stderr, "Usage: teamx access users <list | disable --user ID | enable --user ID | create --name NAME | reset --user ID | delete --user ID --name NAME> [--config FILE]")
		fmt.Fprintln(stderr, "仅内置账号支持 create、reset 和 delete。初始密码只显示一次。删除需用账号名确认，永久清除已停用用户及其空间。")
		flags.PrintDefaults()
	}
	path := accessConfigFlag(flags)
	user := flags.String("user", "", "access users list 返回的稳定用户 ID")
	name := flags.String("name", "", "唯一账号名（1–64 位小写字母、数字、点、下划线或连字符，以字母或数字开头）")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 || action != "create" && action != "delete" && *name != "" {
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
		case "delete":
			if !validLocalName(*name) {
				return errors.New("delete requires --name NAME to confirm the disabled account")
			}
			input.Action, input.Name = action, *name
		case "reset":
			input.Action = action
		case "enable":
			input.Status = "active"
		case "disable":
			input.Status = "disabled"
		}
	}
	c, err := app.readAccessConfig(*path)
	if err != nil {
		return err
	}
	if c.Deployment.Mode != "multi-user" {
		return errors.New("user management requires a multi-user deployment")
	}
	issuing := action == "create" || action == "reset"
	if input.Action != "" && c.login.Local == nil {
		return errors.New("create, reset and delete require local authentication")
	}
	method := http.MethodGet
	var body io.Reader
	if action != "list" {
		data, _ := json.Marshal(input)
		body = bytes.NewReader(data)
		method = http.MethodPost
	}
	uncertain := errors.New("credential delivery uncertain. Check access users list and auth_version first. If requires_restart is true, restart and check again. For an existing account with a lost token, explicitly reset --user ID")
	var deliveryError error
	if issuing {
		deliveryError = uncertain
	}
	if action == "delete" {
		deliveryError = errors.New("deletion not confirmed. Check access users list and service state. If deleting, retry with the same ID and name")
	}
	status, data, err := localManagementRequest(c, method, "/v1/deployment/users", body, deliveryError)
	if err != nil {
		return err
	}
	if issuing {
		if status == http.StatusServiceUnavailable {
			var failure apiError
			if json.Unmarshal(data, &failure) == nil && failure.Code == "credential_changed_settlement_pending" {
				return errors.New("credential changed, but previous work has not settled. Check access users list and service state before explicitly resetting the lost token")
			}
		}
		if status == http.StatusConflict && action == "create" {
			return errors.New("account name already exists. Check access users list. To replace a lost token, use reset --user ID")
		}
		if status >= 400 && status < 500 {
			return fmt.Errorf("credential request rejected (HTTP %d). Check deployment, account and access users list", status)
		}
		var credential localCredential
		if status != http.StatusOK || json.Unmarshal(data, &credential) != nil || !validAccessToken(credential.Token) || !validOperatorID(credential.ID) || action == "create" && credential.Name != *name || action == "reset" && credential.ID != *user {
			return uncertain
		}
	}
	if action == "delete" {
		if status == http.StatusConflict {
			var failure apiError
			if json.Unmarshal(data, &failure) == nil && failure.Code == "busy" {
				return errors.New("account still in use. Check space locks and outstanding work before retrying deletion")
			}
			return errors.New("check access users list for the disabled account ID and matching name")
		}
		var result struct{ Deleted string }
		if status != 200 || json.Unmarshal(data, &result) != nil || result.Deleted != *user {
			return deliveryError
		}
	}
	if status != 200 {
		return fmt.Errorf("user management did not complete (HTTP %d); retry or inspect local state", status)
	}
	err = writeOutput(stdout, data)
	if issuing && err != nil {
		return uncertain
	}
	return err
}

// Local deployment credentials never go through a proxy or follow redirects.
func localManagementRequest(c startupConfig, method, route string, body io.Reader, deliveryError error) (int, []byte, error) {
	token, err := readAdminToken(adminTokenPath(c))
	if err != nil {
		return 0, nil, err
	}
	listen := "127.0.0.1:8088"
	if c.Server.Listen != nil {
		listen = *c.Server.Listen
	}
	req, err := http.NewRequest(method, internalAccessEndpoint(listen)+route, body)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	client := &http.Client{Timeout: 40 * time.Second, Transport: &http.Transport{Proxy: nil}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		if deliveryError == nil {
			deliveryError = errors.New("local deployment management endpoint unavailable")
		}
		return 0, nil, deliveryError
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil && deliveryError != nil {
		err = deliveryError
	}
	return resp.StatusCode, data, err
}

func (app Application) runWebAdmin(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("access web-admin", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() {
		fmt.Fprintln(stderr, "Usage: teamx access web-admin <init | reset> [--config FILE]")
		fmt.Fprintln(stderr, "仅限内置账号部署。init 首次发放管理员令牌，reset 更换令牌并撤销全部管理会话。请保存仅显示一次的令牌，在 /admin 登录。")
		flags.PrintDefaults()
	}
	path := accessConfigFlag(flags)
	action := ""
	if len(args) > 0 && (args[0] == "init" || args[0] == "reset") {
		action, args = args[0], args[1:]
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 || action == "" {
		flags.Usage()
		return ErrRequest
	}
	c, err := app.readAccessConfig(*path)
	if err != nil {
		return err
	}
	if c.Deployment.Mode != "multi-user" || c.login.Local == nil {
		return errors.New("web-admin requires a multi-user deployment with local authentication")
	}
	uncertain := errors.New("Web administrator token delivery uncertain. Check service status and restart if required. Initialization never replaces an existing token. Use web-admin reset explicitly if the token was lost")
	status, data, err := localManagementRequest(c, http.MethodPost, "/v1/deployment/web-admin/"+action, nil, uncertain)
	if err != nil {
		return err
	}
	if status == http.StatusConflict {
		if action == "init" {
			return errors.New("Web administrator already initialized. Use web-admin reset to replace the token and revoke all administrator sessions")
		}
		return errors.New("Web administrator not initialized. Use web-admin init first")
	}
	if status >= 400 && status < 500 {
		return fmt.Errorf("Web administrator request rejected (HTTP %d). Check deployment and local access", status)
	}
	var credential struct {
		Token string `json:"token"`
	}
	if status != http.StatusOK || json.Unmarshal(data, &credential) != nil || !validAccessToken(credential.Token) || writeJSON(stdout, credential) != nil {
		return uncertain
	}
	return nil
}
