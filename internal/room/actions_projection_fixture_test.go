package room

import builtingitlab "github.com/go-aie/teamx/internal/app/builtinplatforms/gitlab"

type agentGitlabTargetView = builtingitlab.ActionTargetView
type agentGitlabReceipt struct {
	builtingitlab.ActionReceipt
	Input ActionInput `json:"input"`
}

func projectActionTarget(v actionTargetView) any {
	return projectSelectedActionTarget(defaultPlatformCatalog(), v)
}
func projectActionReceipt(r referenceActionReceipt, q referenceActionRequest) any {
	return projectSelectedActionReceipt(defaultPlatformCatalog(), r, q)
}
