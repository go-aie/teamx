package collaboration

// BusinessCompleted reports the saved completion outcome, independently of
// physical settlement and fresh source/version verification by consumers.
func (e Execution) BusinessCompleted() bool { return e.Phase == "completed" }

// CanArchive requires both an ended responsibility and physical settlement.
// A submitted legacy attempt still owns a submission and occupies its slot.
// Released/rejected attempts can retire without claiming business success.
func (e Execution) CanArchive() bool {
	return (e.BusinessCompleted() || e.Phase == "released" || e.Phase == "rejected") && e.LocalSettled
}
