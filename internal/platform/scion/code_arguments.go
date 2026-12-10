package scion

import "strings"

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
	return CodeArguments(args)
}

// CodeArguments applies only to the new code policy. Native argument knowledge
// remains here; ordinary Rooms and legacy collaboration keep their tool rules.
// Writes to branch pointers must use the durable collaboration publish owner.
func CodeArguments(args []string) error {
	deny := func() error { return failure("managed_code_write_required") }
	i := 0
	for ; i < len(args); i++ {
		switch args[i] {
		case "--json", "--quiet", "-q", "--no-pager":
			continue
		case "--help", "-h", "--version", "-V":
			if i == len(args)-1 {
				return nil
			}
			return deny()
		}
		break
	}
	if i == len(args) {
		return nil
	}
	command, rest := args[i], args[i+1:]
	// Destination overrides are disallowed even when placed after a command.
	for _, arg := range rest {
		key, _, _ := strings.Cut(arg, "=")
		if key == "--repo" || key == "--endpoint" || key == "--hub" || strings.HasPrefix(arg, "-C") {
			return deny()
		}
	}
	switch command {
	case "help":
		return nil // clap help cannot perform a native write
	case "status", "diff", "log", "show", "rev-parse", "merge-base", "show-ref", "for-each-ref", "blame", "grep", "shortlog", "describe", "whoami", "version":
		return nil
	case "land":
		// A status query is read-only, but never permits another land variant.
		if len(rest) == 2 && rest[0] == "--status" && !strings.HasPrefix(rest[1], "-") {
			return nil
		}
	case "branch":
		if len(rest) > 0 && (rest[0] == "ls" || rest[0] == "list") {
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
	return deny()
}
