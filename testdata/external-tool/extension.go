// Package localtool is an external tool author fixture: only public TeamX APIs.
package localtool

import (
	"github.com/go-aie/teamx/extension"
	"github.com/go-aie/teamx/guidance"
	"github.com/go-aie/teamx/platform"
)

func Extension() extension.Extension {
	return extension.Extension{Name: "local-example", Tools: []platform.Tool{{
		Name: "local-echo", Description: "Echo arguments and stdin without network access", Version: "1",
		Executable: "teamx-fixture-echo",
		Guidance: &guidance.Tool{Default: guidance.ToolText{
			Skill:    "# Local echo\nUse tools run {{ENTRY}} with literal arguments and stdin. Read the known task directly; no account or Workspace is needed. Tool access grants no external-write authority.",
			Topics:   map[string]string{"stdin-example": "# Literal stdin\nUse tools run {{ENTRY}} with stdin; never expand shell variables in literal arguments."},
			Workflow: "Use tools skill {{ENTRY}} --topic stdin-example directly when guidance is missing; reuse it once read.",
		}},
	}}}
}
