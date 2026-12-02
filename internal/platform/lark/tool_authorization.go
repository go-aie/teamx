package lark

import "github.com/go-aie/teamx/internal/platform/larkauth"

func ToolAuthorizationRequired(check PermissionCheck, operations []string) bool {
	return larkauth.ToolAuthorizationRequired(check, operations)
}
