package scion

import (
	"context"
	"errors"
	"io"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/app/platformtools"
	"github.com/go-aie/teamx/internal/execution/command"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/scion"
	"github.com/go-aie/teamx/internal/platform/tool"
)

func processAdapter() *platforms.ProcessAdapter {
	return &platforms.ProcessAdapter{
		CodeArguments:             func(args []string) error { return codeArgumentsDiagnostic(scion.CodeArguments(args)) },
		CodeVerificationArguments: func(args []string) error { return codeArgumentsDiagnostic(scion.CodeVerificationArguments(args)) },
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
				if path, pure := scion.CodeHelpPath(args); q.ManagedCode && pure && len(path) > 0 && scion.CodeArguments(path) != nil {
					// A managed write's help explains its actual TeamX entry.
					// No native process, account or credentials are needed.
					p.Definition.Dependencies = nil
					p.Definition.Execute = func(_ context.Context, request command.Request) command.Result {
						_, err := io.WriteString(request.Stdout, managedNativeHelp(path, q.Entry))
						result := command.Result{Settled: true}
						if err != nil {
							result.ExitCode = 1
						}
						return result
					}
					return p, nil
				}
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

func codeArgumentsDiagnostic(err error) error {
	var d *scion.CodeArgumentError
	if !errors.As(err, &d) {
		return err
	}
	message, hint := "This native write is owned by the managed collaboration.", "Use collaboration submit_delivery --help for a new worker delivery, or merge --help for the Lead; legacy saved operations retain publish/review help; native branch-pointer and Review writes are unavailable."
	switch d.Reason {
	case "managed_repository_override":
		message, hint = "This collaboration is already bound to its repository and Workspace.", "Remove --repo, --endpoint, --hub and -C; query with tools run ENTRY review ls. Do not switch targets."
	case "managed_help_arguments":
		message, hint = "Help must contain only a command path and its help marker.", "Use tools run ENTRY review create --help or tools run ENTRY help review create, without execution options, paths or repository overrides."
	case "managed_command_unavailable":
		message, hint = "This command is unavailable in the managed code entry.", "Use tools run ENTRY review ls; Review operation queries use review op-status ORIGINAL_ID. Read tools skill ENTRY --topic managed-code."
	case "managed_verification_arguments":
		message, hint = "The frozen Lead's verification switch requires an exact immutable version and no extra switch arguments.", "Use tools run ENTRY --json switch --detach FULL_OBJECT_ID, with --json before switch. Use the exact version from the original delivery or merge receipt; omit force, branch creation and destination options. This local rejection saved no write intent."
	}
	return &platformtools.Diagnostic{Cause: err, Reason: d.Reason, Field: d.Field, Outcome: "not_applied", Message: message, Hint: hint}
}
