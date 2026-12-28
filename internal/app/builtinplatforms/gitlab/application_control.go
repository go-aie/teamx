package gitlab

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform/gitlaboauth"
	"github.com/go-aie/teamx/internal/platform/registry"
	"io"
)

func applicationControl() *platforms.OAuthApplications {
	return &platforms.OAuthApplications{Provider: "gitlab", GrantProvider: func(stored string) bool { return stored == "" || stored == "gitlab" }, Path: "/v1/deployment/gitlab-applications", Command: "gitlab-applications", Help: "  access gitlab-applications       管理托管 OAuth 应用（list、configure、settle）\n", StorageFile: "gitlab-applications.json", CallbackPath: CallbackPath, Open: openApplicationCatalog, Prepare: prepareServiceApplication, ParseCommand: parseApplicationCommand, PrepareCommand: prepareApplicationCommand, Decode: decodeApplicationUpdate}
}
func parseApplicationCommand(args []string, stderr io.Writer) (platforms.ApplicationCommand, error) {
	action := "list"
	if len(args) > 0 && (args[0] == "list" || args[0] == "configure" || args[0] == "settle") {
		action = args[0]
		args = args[1:]
	}
	flags := flag.NewFlagSet("access gitlab-applications", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() {
		fmt.Fprintln(stderr, "Usage: teamx access gitlab-applications [list|configure|settle] [--config FILE] [--input FILE|--application ID]")
		flags.PrintDefaults()
	}
	var path string
	flags.Func("config", "指定部署的 config.toml，默认从当前 teamx 的安装登记读取", func(value string) error {
		if value == "" {
			return errors.New("--config 需要文件路径")
		}
		path = value
		return nil
	})
	inputPath := flags.String("input", "", "private 0600 application JSON file (configure)")
	id := flags.String("application", "", "application ID (settle)")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return platforms.ApplicationCommand{Help: true}, nil
		}
		return platforms.ApplicationCommand{}, err
	}
	if flags.NArg() != 0 || action != "list" && action != "configure" && action != "settle" {
		return platforms.ApplicationCommand{}, platforms.ErrApplicationRequest
	}

	return platforms.ApplicationCommand{Action: action, ConfigPath: path, InputPath: *inputPath, ApplicationID: *id}, nil
}
func prepareApplicationCommand(command platforms.ApplicationCommand, data []byte, redirect string, newID func() (string, error)) ([]byte, error) {
	var err error
	if command.Action == "configure" {
		var input struct {
			Application registry.Application `json:"application"`
			Version     uint64               `json:"version"`
		}
		d := json.NewDecoder(bytes.NewReader(data))
		d.DisallowUnknownFields()
		if d.Decode(&input) != nil || d.Decode(new(any)) != io.EOF {
			return nil, platforms.ErrApplicationRequest
		}
		if input.Application.ID == "" && input.Version == 0 {
			input.Application.ID, err = newID()
			if err != nil {
				return nil, err
			}
		}
		input.Application = prepareServiceApplication(input.Application, redirect)
		data, err = json.Marshal(input)
		if err != nil {
			return nil, err
		}
	} else if command.Action == "settle" {
		if !validApplicationID(command.ApplicationID) {
			return nil, platforms.ErrApplicationRequest
		}
		data, _ = json.Marshal(map[string]any{"settle": true, "application": map[string]string{"id": command.ApplicationID}})
	}

	return data, nil
}
func validApplicationID(id string) bool {
	if len(id) != 32 {
		return false
	}
	for _, c := range id {
		if !(c >= 'a' && c <= 'f' || c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}
func decodeApplicationUpdate(data []byte, redirect string) (platforms.ApplicationUpdate, error) {
	var input platforms.ApplicationUpdate
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if d.Decode(&input) != nil || d.Decode(new(any)) != io.EOF {
		return input, platforms.ErrApplicationRequest
	}
	if input.Settle {
		if !validApplicationID(input.Application.ID) {
			return input, platforms.ErrApplicationRequest
		}
	} else if input.Application.RedirectURI != redirect {
		return input, platforms.ErrApplicationRequest
	}
	return input, nil
}

func openApplicationCatalog(store registry.ApplicationStore) (registry.OAuthApplicationCatalog, error) {
	return gitlaboauth.Open(store)
}
