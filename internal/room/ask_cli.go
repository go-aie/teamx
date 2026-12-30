package room

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"
)

const askHelp = `Usage: teamx ask --confirm "Question"
       teamx ask "Question" --options "First,Second" [--multiple]
       teamx ask --credential NAME

Use teamx send for open-ended questions. Wait for one card at a time, up to
5 minutes (allow a longer shell timeout). An answered value is a boolean,
one choice or an array of choices. Required approvals still apply.
Only use --credential with a backend that supports the named credential
in direct chat. DSH does not accept credential cards. Never request a
secret in chat. Only configuration status is returned.

On cancelled, respect the user's choice. On expired, stop waiting, continue
independent work and briefly explain in chat what is missing and how to
resume. Never resend automatically. If the user resumes, use any clear
answer they gave. Request another card only if input is still needed.
A new topic does not resume the previous task.
`

const askTimeout = 5 * time.Minute

type askQuestion struct {
	Kind       string   `json:"kind"`
	Question   string   `json:"question,omitempty"`
	Options    []string `json:"options,omitempty"`
	Credential string   `json:"credential,omitempty"`
}

type askResult struct {
	Status string `json:"status"`
	Value  any    `json:"value,omitempty"`
}

func (q askQuestion) valid() bool {
	if q.Kind == "credential" {
		return q.Question == "" && len(q.Options) == 0 && validText(q.Credential) && len(q.Credential) <= 128
	}
	if !validText(q.Question) || len(q.Question) > 2048 || q.Credential != "" {
		return false
	}
	switch q.Kind {
	case "confirm":
		return len(q.Options) == 0
	case "single", "multiple":
		if len(q.Options) < 2 || len(q.Options) > 20 {
			return false
		}
		seen := map[string]bool{}
		for _, v := range q.Options {
			if !validText(v) || len(v) > 256 || seen[v] {
				return false
			}
			seen[v] = true
		}
		return true
	}
	return false
}

func parseAsk(args []string) (askQuestion, error) {
	invalid := func() (askQuestion, error) {
		return askQuestion{}, invalidField("ask", "use --confirm, --options or --credential NAME. For open-ended questions use teamx send")
	}
	var q askQuestion
	if len(args) == 2 && args[0] == "--credential" {
		q.Kind, q.Credential = "credential", args[1]
	} else {
		var multiple bool
		for i := 0; i < len(args); i++ {
			switch args[i] {
			case "--options":
				i++
				if i == len(args) || q.Kind != "" {
					return invalid()
				}
				q.Kind = "single"
				for _, v := range strings.Split(args[i], ",") {
					q.Options = append(q.Options, strings.TrimSpace(v))
				}
			case "--multiple":
				if multiple {
					return invalid()
				}
				multiple = true
			case "--confirm":
				if q.Kind != "" {
					return invalid()
				}
				q.Kind = "confirm"
			default:
				if strings.HasPrefix(args[i], "-") || q.Question != "" || !validText(args[i]) {
					return invalid()
				}
				q.Question = strings.TrimSpace(args[i])
			}
		}
		if multiple {
			if q.Kind != "single" {
				return invalid()
			}
			q.Kind = "multiple"
		}
	}
	if !q.valid() {
		return invalid()
	}
	return q, nil
}

func runAskCLI(ctx context.Context, args []string, out io.Writer, env func(string) string) error {
	q, err := parseAsk(args)
	if err != nil {
		return err
	}
	var binding struct {
		Token string `json:"token"`
	}
	if json.Unmarshal([]byte(env("DSH_TEAMX_INPUT_BINDING")), &binding) != nil || binding.Token == "" || env("TEAMX_AGENT_ID") == "" {
		return ErrIdentity
	}
	c := cliClient{endpoint: strings.TrimRight(env("TEAMX_ENDPOINT"), "/"), http: &http.Client{Timeout: askTimeout + 10*time.Second}}
	id, err := c.identity(ctx, env("TEAMX_ROOM_ID"), env)
	if err != nil {
		return err
	}
	data, _ := json.Marshal(q)
	req := inputCLIEnvelope{ServiceInfo: id.ServiceInfo, Caller: id.Caller, Tool: "ask", Arguments: data, Execution: binding.Token}
	var result askResult
	if err := c.request(ctx, "/v1/inputs", &req, &result); err != nil {
		return err
	}
	return writeJSON(out, result)
}
