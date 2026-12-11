package scion

import (
	"strconv"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/platform/scion/settings"
)

func reviewURL(ref codeapi.ReviewRef) string {
	n, err := strconv.ParseInt(ref.NativeID, 10, 64)
	if err != nil || n <= 0 || strconv.FormatInt(n, 10) != ref.NativeID || ref.Provider != "scion" || !settings.ValidInstance(ref.Instance) || !validBindingProject(ref.Scope) {
		return ""
	}
	// Scion web's /src/ route retains the full repository namespace, including
	// user/ and names that conflict with top-level web routes.
	return ref.Instance + "/src/" + ref.Scope + "/reviews/" + ref.NativeID
}
