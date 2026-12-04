package notification

// Legacy range patch wire values. Native meaning, validation and CLI parameters
// belong to the selected notification application.
type GroupRangePatch struct {
	Enabled *bool     `json:"enabled,omitempty"`
	Scope   string    `json:"scope,omitempty"`
	ChatIDs *[]string `json:"chat_ids,omitempty"`
	AtMe    *bool     `json:"at_me,omitempty"`
	AtAll   *bool     `json:"at_all,omitempty"`
}
type PrivateRangePatch struct {
	Enabled *bool     `json:"enabled,omitempty"`
	Scope   string    `json:"scope,omitempty"`
	ChatIDs *[]string `json:"chat_ids,omitempty"`
}
