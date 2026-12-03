// Package platform contains tool declarations and immutable platform identity values.
package platform

import "github.com/go-aie/teamx/guidance"

// Tool declares an accountless executable. Executable is a server-side program
// name or path, resolved only at runtime. Registration grants no member access.
// The tool receives arguments and stdin through TeamX's existing process runner.
type Tool struct {
	Guidance    *guidance.Tool
	Name        string
	Description string
	Version     string
	Executable  string
}
