package browser

import "github.com/go-aie/teamx/internal/computer"

// WithDesktop combines separately verified native contracts. Runtime state is
// deliberately excluded: disconnecting must never change a Session's tools.
func WithDesktop(desktop computer.Contract) (computer.Contract, error) {
	if desktop.Provider != "local" || len(desktop.Tools) != 3 {
		return computer.Contract{}, computer.Fail(computer.ContractMismatch, "Invalid desktop contract")
	}
	for _, name := range []string{"cua_get_api_reference", "cua_run_code", "cua_reset"} {
		t, ok := desktop.Tool(name)
		if !ok || t.NativeName != name || t.ReadOnly != (name == "cua_get_api_reference") {
			return computer.Contract{}, computer.Fail(computer.ContractMismatch, "Invalid desktop tool")
		}
	}
	web := FullContract()
	versions := map[string]string{"desktop": desktop.Digest, "browser": web.Digest}
	for key, value := range desktop.Versions {
		versions["desktop/"+key] = value
	}
	tools := append(desktop.Clone().Tools, web.Tools...)
	return computer.NewContract("local", versions, tools)
}
