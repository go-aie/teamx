package room

// Summaries are visible to the Room, unlike the operator-only card details.
// Use only the persisted business outcome; never resolve private object names.
func connectResultSummary(op platformConnectOperation) string {
	switch op.Input.Provider {
	case "lark":
		return larkConnectResultSummary(op)
	case "gitlab":
		return gitlabConnectResultSummary(op)
	}
	return connectionOutcomeSummary(op, "平台")
}
func connectionOutcomeSummary(op platformConnectOperation, platform string) string {
	step := "连接"
	if op.Input.Intent == "authorize" {
		step = "补权"
	}
	switch op.Status {
	case "completed":
		if op.Connection.Status == "connected" {
			if step == "补权" {
				return platform + "账号补权已完成"
			}
			return platform + "账号已连接"
		}
		return platform + step + "结果待确认"
	case "cancelled":
		return platform + step + "已取消"
	case "expired":
		return platform + step + "已过期"
	case "failed":
		return platform + "账号" + step + "失败"
	default:
		return platform + step + "结果待确认"
	}
}

func selectionResultSummary(s platformSelection) string {
	switch selectionProvider(s.Input) {
	case "lark":
		return larkSelectionResultSummary(s)
	case "gitlab":
		return gitlabSelectionResultSummary(s)
	case "scion":
		return scionSelectionResultSummary(s)
	}
	return selectionOutcomeSummary(s, "平台", "")
}
func selectionOutcomeSummary(s platformSelection, platform, object string) string {
	if s.Status == "completed" {
		return "已选择 " + platform + object
	}
	result := map[string]string{"cancelled": "已取消", "expired": "已过期"}[s.Status]
	if result == "" {
		result = "结果待确认"
	}
	return platform + object + "选择" + result
}
