package settings

type MemberPatch struct {
	Enabled, TodosEnabled, EventsEnabled *bool
	ProjectID                            int64
	ProjectPath                          string
	EventsFilter                         *EventsFilter
	TodosFilter                          *TodosFilter
}
