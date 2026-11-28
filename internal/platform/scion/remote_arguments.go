package scion

import (
	"strings"
)

// RemoteArguments admits the pinned CLI's hub operations without giving
// a shared-host caller filesystem access. Native scn still owns syntax, account
// permissions and output. In particular -C, clone, import, local work-copy
// commands and file-backed suggestions cannot escape the private process dir.
func RemoteArguments(args []string) (help bool, err error) {
	help = len(args) == 0
	family, verb := "", ""
	positional := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !positional && arg == "--" {
			positional = true
			continue
		}
		if !positional && strings.HasPrefix(arg, "-") && arg != "-" {
			key, value, equal := strings.Cut(arg, "=")
			switch key {
			case "--json", "--quiet", "-q", "--help", "-h", "--version":
				if equal || key == "--version" && family != "" {
					return false, failure("host_filesystem_unavailable")
				}
				if key == "--help" || key == "-h" || key == "--version" {
					help = true
				}
				continue
			case "--endpoint", "--hub", "--repo":
				// Destination validation remains in ValidateArguments.
			default:
				if !remoteValueOption(family, key) {
					if !equal && (family == "issue" && key == "--not-planned" || family == "review" && (key == "--reopen" || key == "--delete-branch") || family == "repo" && (key == "--deleted" || key == "--desc")) {
						continue
					}
					return false, failure("host_filesystem_unavailable")
				}
			}
			if !equal {
				i++
				if i >= len(args) {
					return false, failure("invalid_response")
				}
				value = args[i]
			}
			if key == "--suggest" && value != "-" {
				return false, failure("host_filesystem_unavailable")
			}
			continue
		}
		if family == "" {
			if arg == "help" {
				help = true
				continue
			}
			switch arg {
			case "issue", "review", "repo", "whoami", "version":
				family = arg
				if arg == "version" {
					help = true
				}
			default:
				return false, failure("host_filesystem_unavailable")
			}
		} else if verb == "" && (family == "issue" || family == "review" || family == "repo") {
			if arg == "help" {
				help = true
				continue
			}
			allowed := " ls show create comment edit close reopen "
			if family == "review" {
				allowed = " ls show create push update approve request-changes comment comments resolve request land close reopen "
			} else if family == "repo" {
				allowed = " ls info rules "
			}
			if !strings.Contains(allowed, " "+arg+" ") {
				return false, failure("host_filesystem_unavailable")
			}
			verb = arg
		}
	}
	return help, nil
}

func remoteValueOption(family, key string) bool {
	options := ""
	switch family {
	case "issue":
		options = " -b --body -l --label -a --assignee -m --milestone --state --author --query --limit --title --add-label --remove-label --add-assignee --remove-assignee "
	case "review":
		// --file names a path in the remote diff. Only --suggest reads a local
		// file; it is restricted to stdin above.
		options = " -t --title -d --description --target --state --author --limit -m --message --file --line --side --revision --end-line --suggest --reply "
	case "repo":
		options = " --limit --sort "
	}
	return strings.Contains(options, " "+key+" ")
}
