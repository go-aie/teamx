package scion

import "strings"

// WorkspaceArguments admits native development commands only after the host has
// bound one managed copy. SRT enforces file access; CLI directory overrides and
// repository preparation remain outside the member tool contract.
func WorkspaceArguments(args []string) (bool, error) {
	for _, arg := range args {
		key, _, _ := strings.Cut(arg, "=")
		if key == "-C" || strings.HasPrefix(arg, "-") && !strings.HasPrefix(arg, "--") && strings.Contains(arg, "C") {
			return false, failure("host_filesystem_unavailable")
		}
	}
	// Consume only the native global options before identifying the command.
	for i := 0; i < len(args); i++ {
		arg := args[i]
		key, _, equal := strings.Cut(arg, "=")
		switch key {
		case "--endpoint", "--hub", "--repo":
			if !equal {
				i++
				if i == len(args) {
					return false, failure("invalid_response")
				}
			}
			continue
		case "--json", "--quiet", "-q", "--help", "-h", "--version":
			if equal {
				return false, failure("invalid_response")
			}
			continue
		}
		switch arg {
		case "status", "diff", "log", "show", "commit", "branch", "switch", "cherry-pick", "land", "sync", "rebase", "resolve", "restore", "rev-parse", "issue", "review", "repo", "whoami", "version", "help":
			return Help(args), nil
		default:
			return false, failure("host_filesystem_unavailable")
		}
	}
	return Help(args), nil
}
