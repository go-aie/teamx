package gitlab

import (
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform/tool"
)

func processAdapter() *platforms.ProcessAdapter {
	return &platforms.ProcessAdapter{
		Program: func(e platforms.ConnectionEnvironment, d tool.Definition, restricted bool) tool.Definition {
			d.Executable, _ = (Accounts{}).Program(e)
			d = tool.BindProgramDependencies(d, e.BinDir, e.Environment)
			if restricted {
				d.Description = "GitLab API via the existing CLI; repositories and local-file input unavailable"
			}
			return d
		},
		Arguments: func(args []string, _ bool) (bool, error) { return tool.Help(args), nil },
		Prepare: func(q platforms.ProcessRequest) (tool.Process, error) {
			p := q.Process
			if q.Restricted {
				env := make(map[string]string, len(p.Definition.Environment)+1)
				for k, v := range p.Definition.Environment {
					env[k] = v
				}
				env["TEAMX_GITLAB_API_ONLY"] = "api_only"
				p.Definition.Environment = env
				p.Values["api_only"] = "1"
			}
			return p, nil
		},
	}
}
