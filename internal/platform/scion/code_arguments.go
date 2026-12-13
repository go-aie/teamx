package scion

import (
	"errors"
	"strings"
)

// The verifier may detach its own clean copy at a full immutable version. A
// branch name, create/force flag, destination override or chained action never
// passes this exception. Authors retain CodeArguments' fixed-branch rules.
func CodeVerificationArguments(args []string) error {
	i := 0
	for i < len(args) && (args[i] == "--json" || args[i] == "--quiet" || args[i] == "-q" || args[i] == "--no-pager") {
		i++
	}
	if len(args)-i == 3 && args[i] == "switch" && args[i+1] == "--detach" && validObjectID(args[i+2]) {
		return nil
	}
	err := CodeArguments(args)
	var diagnostic *CodeArgumentError
	if len(args)-i >= 2 && args[i] == "switch" && args[i+1] == "--detach" && errors.As(err, &diagnostic) && diagnostic.Reason == "managed_code_write_required" {
		return codeArgumentFailure("managed_verification_arguments", "args")
	}
	return err
}

// CodeArguments applies only to the new code policy. Native argument knowledge
// remains here; ordinary Rooms and legacy collaboration keep their tool rules.
// Writes to branch pointers must use the durable collaboration publish owner.
func CodeArguments(args []string) error {
	deny := func() error { return codeArgumentFailure("managed_code_write_required", "args") }
	// Inspect the complete argv before granting the help exception.
	for _, arg := range args {
		key, _, _ := strings.Cut(arg, "=")
		if key == "--repo" || key == "--endpoint" || key == "--hub" || strings.HasPrefix(arg, "-C") || strings.HasPrefix(arg, "-") && !strings.HasPrefix(arg, "--") && strings.Contains(arg, "C") {
			if strings.HasPrefix(key, "--") {
				return codeArgumentFailure("managed_repository_override", "args."+key)
			}
			return codeArgumentFailure("managed_repository_override", "args.-C")
		}
	}
	if _, ok := CodeHelpPath(args); ok {
		return nil
	}
	for _, arg := range args {
		if arg == "help" || arg == "--help" || arg == "-h" {
			return codeArgumentFailure("managed_help_arguments", "args")
		}
	}
	i := 0
	for ; i < len(args); i++ {
		switch args[i] {
		case "--json", "--quiet", "-q", "--no-pager":
			continue
		}
		break
	}
	if i == len(args) {
		return nil
	}
	command, rest := args[i], args[i+1:]
	switch command {
	case "status", "diff", "log", "show", "rev-parse", "merge-base", "show-ref", "for-each-ref", "blame", "grep", "shortlog", "describe", "whoami":
		return nil
	case "land":
		// A status query is read-only, but never permits another land variant.
		if len(rest) == 2 && rest[0] == "--status" && !strings.HasPrefix(rest[1], "-") {
			return nil
		}
	case "branch":
		if len(rest) > 0 && rest[0] == "ls" {
			rest = rest[1:]
		}
		for _, arg := range rest {
			switch arg {
			case "--json", "-q", "--quiet", "-v", "--verbose", "-a", "--all", "--show-current", "--help", "-h":
			default:
				return deny()
			}
		}
		return nil
	case "remote":
		if len(rest) == 0 || len(rest) == 1 && rest[0] == "-v" {
			return nil
		}
	case "review":
		if len(rest) == 2 && rest[0] == "diff" && len(rest[1]) > 0 && strings.Trim(rest[1], "0123456789") == "" {
			return nil
		}
		if len(rest) == 2 && rest[0] == "op-status" && rest[1] != "" && !strings.HasPrefix(rest[1], "-") {
			return nil
		}
		if len(rest) > 0 {
			switch rest[0] {
			case "show", "ls", "list", "--help", "-h":
				return nil
			}
		}
	case "issue", "repo":
		if len(rest) > 0 {
			switch rest[0] {
			case "show", "ls", "list", "ready", "tree", "graph", "workbench", "--help", "-h":
				return nil
			}
		}
	case "update":
		return codeArgumentFailure("managed_code_write_required", "args.update")
	case "commit":
		for j := 0; j < len(rest); j++ {
			arg := rest[j]
			if arg == "--" {
				return nil
			}
			if !strings.HasPrefix(arg, "-") {
				continue
			}
			key, _, equal := strings.Cut(arg, "=")
			switch key {
			case "--message", "--author", "--trailer", "-m":
				if !equal {
					j++
					if j == len(rest) {
						return deny()
					}
				}
			case "--amend", "-a", "--all", "--help", "-h", "--json", "-q", "--quiet":
				if equal {
					return deny()
				}
			default:
				return deny()
			}
		}
		return nil
	case "restore", "resolve":
		// File restoration/conflict handling stays available in the bound copy.
		return nil
	}
	if command == "op-status" || command == "repo" {
		return codeArgumentFailure("managed_command_unavailable", "args")
	}
	return deny()
}

// CodeArgumentError is authored local feedback, never native stderr. The
// application adapter supplies the transport diagnostic before any Call starts.
type CodeArgumentError struct{ Reason, Field string }

func (e *CodeArgumentError) Error() string           { return e.Reason }
func codeArgumentFailure(reason, field string) error { return &CodeArgumentError{reason, field} }

// CodeHelpPath accepts only a command path and a help marker, without command
// values, paths, repository overrides or executable options. A help flag must
// terminate the path; `help ...` accepts only plain command words.
func CodeHelpPath(args []string) ([]string, bool) {
	i := 0
	for i < len(args) && (args[i] == "--json" || args[i] == "--quiet" || args[i] == "-q" || args[i] == "--no-pager") {
		i++
	}
	args = args[i:]
	if len(args) == 0 {
		return nil, true
	}
	if len(args) == 1 && (args[0] == "version" || args[0] == "--version" || args[0] == "-V") {
		return nil, true
	}
	if args[0] == "help" {
		args = args[1:]
	} else if args[len(args)-1] == "--help" || args[len(args)-1] == "-h" {
		args = args[:len(args)-1]
	} else {
		return nil, false
	}
	if len(args) == 0 {
		return nil, true
	}
	if len(args) == 1 {
		// No arguments or paths can be interpreted as part of a command.
		switch args[0] {
		case "status", "diff", "log", "show", "commit", "branch", "switch", "checkout", "cherry-pick", "land", "push", "sync", "pull", "rebase", "reset", "merge", "resolve", "restore", "rev-parse", "merge-base", "show-ref", "for-each-ref", "blame", "grep", "shortlog", "describe", "whoami", "version", "pr", "review", "issue", "repo", "remote", "clone", "init", "import", "checkpoint", "undo", "op":
			return args, true
		}
		return nil, false
	}
	if len(args) == 3 {
		if args[0] == "issue" && args[1] == "claim" {
			switch args[2] {
			case "complete", "heartbeat", "release":
				return args, true
			}
		}
		return nil, false
	}
	if len(args) != 2 {
		return nil, false
	}
	var children string
	switch args[0] {
	case "pr":
		children = " list show diff "
	case "review":
		children = " show diff ls list create push edit update close approve land op-status comments comment checks verdict "
	case "issue":
		children = " show ls list ready tree graph workbench create edit close reopen claim submit "
	case "repo":
		children = " show ls list info rules create edit "
	case "branch":
		children = " ls list create rm delete "
	case "remote":
		children = " add remove set-url "
	case "checkpoint", "op":
		children = " show ls restore "
	}
	if args[1] == "" || strings.ContainsAny(args[1], " \t\r\n") {
		return nil, false
	}
	if strings.Contains(children, " "+args[1]+" ") {
		return args, true
	}
	return nil, false
}
