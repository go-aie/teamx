package guidance

import "strings"

// Command renders trusted declaration argv for CLI help and task guidance.
func (e MemberExample) Command() string {
	args := []string{"teamx", "platforms", "member", e.Action}
	for _, arg := range e.Args {
		if arg == "" || strings.ContainsAny(arg, " \t\r\n\v\f'\"`$\\;|&()<>*?{}[]#!~") {
			arg = "'" + strings.ReplaceAll(arg, "'", "'\"'\"'") + "'"
		}
		args = append(args, arg)
	}
	return strings.Join(args, " ")
}

func (e MemberExample) Markdown() string {
	return "\n" + e.Summary + "\n\n```sh\n" + e.Command() + "\n```\n"
}
