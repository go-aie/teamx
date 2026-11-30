// Package guidance declares local, read-only extension documentation. Values
// grant no access and never run code, read credentials or fetch remote content.
package guidance

// ToolText is a complete documentation variant. {{ENTRY}} is the only supported
// placeholder; the host replaces it with the caller's verified exact tool entry.
type ToolText struct {
	Skill      string
	Topics     map[string]string
	Workflow   string
	ActionHelp map[string]string // resolve or execute additions
}

// Tool supplies normal documentation and, when needed, a complete alternative
// for restricted execution. An absent Restricted variant uses Default.
type Tool struct {
	Default    ToolText
	Restricted *ToolText
}

// Onboarding contributes a button label and ordinary human request. The host
// sends Request through the normal conversation flow; it is never executable code.
type Onboarding struct {
	Label   string `json:"label"`
	Request string `json:"request"`
}

// Platform contributes a short capability description and supported setup tasks.
// Setup keys are connect, notifications, tools, selection and configuration.
// Metadata is readable before connecting and proves no readiness or authorization.
// Onboarding requires an implemented connection path; descriptions alone grant none.
type Platform struct {
	Label      string
	Summary    string
	Setup      map[string]string
	Onboarding *Onboarding
}
