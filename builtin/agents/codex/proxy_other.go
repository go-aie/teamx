//go:build !darwin

package codex

import "context"

func systemProxy(context.Context, bool) []string { return nil }
