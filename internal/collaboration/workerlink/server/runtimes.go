package server

import link "github.com/go-aie/teamx/internal/collaboration/workerlink"

func validReport(r link.Report) bool {
	return len(r.Agent)+len(r.Model)+len(r.Effort)+len(r.Version)+len(r.Failure) <= 256 && r.Agent != "" && (r.Failure != "" || r.Version != "")
}

func validReports(list map[string]link.Report) bool {
	if len(list) > link.MaxRuntimes {
		return false
	}
	for id, r := range list {
		if !link.ValidRuntime(id) || !validReport(r) {
			return false
		}
		switch r.Agent {
		case "codex":
			if r.Failure == "" && (r.Model == "" || r.Effort == "") {
				return false
			}
		case link.Claude:
			if r.Effort != "" || r.EffortOverride || r.EffortFromFile || r.ModelFromFile || r.Failure == "" && r.Model == "" {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func (s snapshot) recorded() bool { return s.Report != nil || s.Runtimes != nil }
func (s snapshot) ready() bool {
	if s.Report != nil {
		return s.Report.Failure == ""
	}
	for _, r := range s.Runtimes {
		if r.Failure == "" {
			return true
		}
	}
	return false
}

func (s snapshot) report(id string) *link.Report {
	if id == "" {
		return s.Report
	}
	if r, ok := s.Runtimes[id]; ok {
		return &r
	}
	return nil
}

// ForRuntime keeps capacity and owner exclusion device-wide. Never substitute
// a named runtime for a pre-inventory binding, or vice versa.
func (v Status) ForRuntime(id string) Status {
	v.Runtime = id
	if id != "" || v.Runtimes != nil {
		v.Report = nil
		if r, ok := v.Runtimes[id]; ok {
			v.Report = &r
		}
	}
	return v
}

func (v Status) MemberInput() link.MemberInput {
	return v.offer.MemberInput(v.Report)
}

func (v Status) AllowsMemberInput(j link.Job) bool {
	return j.Runtime == v.Runtime && v.offer.AllowsInput(v.Report, j) &&
		(j.Recovery == nil || v.MemberExitMatches(j.Member, *j.Recovery))
}

func (v Status) MatchesRequest(operation, runtime, request string) bool {
	t, ok := v.turns[operation]
	return ok && t.Runtime == runtime && t.Request == request
}
