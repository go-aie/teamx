package scion

import (
	"context"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/app/platformtools"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/scion"
	"github.com/go-aie/teamx/internal/platform/tool"
)

func processAdapter() *platforms.ProcessAdapter {
	return &platforms.ProcessAdapter{
		CodeArguments:             scion.CodeArguments,
		CodeVerificationArguments: scion.CodeVerificationArguments,
		WorkspaceArguments: func(args []string) (bool, error) {
			help, err := scion.WorkspaceArguments(args)
			if err != nil {
				return false, &platformtools.Diagnostic{Field: "args", Cause: err, Message: "use tools run ENTRY followed directly by native arguments, without an extra -- separator; -C, clone/import, login and configuration commands are unavailable"}
			}
			return help, nil
		},
		Program: func(e platforms.ConnectionEnvironment, d tool.Definition, _ bool) tool.Definition {
			execution, _ := (Accounts{}).Program(e, nil)
			return bindExecution(d, execution)
		},
		Arguments: func(args []string, restricted bool) (bool, error) {
			if !restricted {
				return scion.Help(args), nil
			}
			help, err := scion.RemoteArguments(args)
			if err != nil {
				return false, &platformtools.Diagnostic{Field: "args", Message: "shared-host Scion supports remote Issue/Review and repository reads; host paths and work-copy operations are unavailable; use --suggest - for stdin"}
			}
			return help, nil
		},
		Prepare: func(q platforms.ProcessRequest) (tool.Process, error) {
			e, p, a, profile, args, help := q.Environment, q.Process, q.Account, q.HelpProfile, q.Args, q.Help
			if q.Restricted {
				e.RequireIsolation, e.TempRoot = true, p.TempRoot
			}
			if help {
				var err error
				if profile != nil && scion.ValidProfile(*profile) {
					var execution tool.Definition
					execution, err = (Accounts{}).Program(e, profile)
					if err == nil {
						p.Definition = bindExecution(p.Definition, execution)
					}
				} else {
					p.Definition, err = isolateExecution(e, p.Definition)
				}
				return p, err
			}
			if a.CLIProfile == nil || !scion.ValidProfile(*a.CLIProfile) {
				return p, platform.ErrCredential
			}
			if err := scion.ValidateArguments(a.URL, args); err != nil {
				return p, &platformtools.Diagnostic{Field: "args", Message: "Scion destination must match the selected connection; login and CLI configuration are operator actions"}
			}
			profileValue := *a.CLIProfile
			execution, err := (Accounts{}).Program(e, &profileValue)
			if err != nil {
				return p, err
			}
			p.Definition = bindExecution(p.Definition, execution)
			a.CLIProfile = &profileValue
			p.Prepare = func(ctx context.Context, private string) (map[string]string, error) {
				return (Accounts{}).PrepareCredentials(ctx, e, a, execution, private)
			}
			return p, nil
		},
	}
}

func bindExecution(d, execution tool.Definition) tool.Definition {
	d.Executable, d.Dependencies, d.ProcessEnvironment = execution.Executable, execution.Dependencies, execution.ProcessEnvironment
	d.Execute, d.TempRoot = execution.Execute, execution.TempRoot
	return d
}
