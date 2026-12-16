package room

import "github.com/go-aie/teamx/internal/app/platforms"

// Summaries are visible to the Room, unlike the operator-only card details.
// Use only the persisted business outcome; never resolve private object names.
func connectResultSummaryWithCatalog(catalog *platforms.Catalog, op platformConnectOperation) string {
	if app := catalog.ProfileAuthorization(op.Input.Provider); app != nil {
		return connectionOutcomeSummary(op, app.Label)
	}
	for _, d := range catalog.Definitions() {
		if d.Type.Provider == op.Input.Provider && d.Guidance != nil {
			return connectionOutcomeSummary(op, d.Guidance.Label+" ")
		}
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
		if op.Schema == loginConnectSchema && op.Connection.Version > 0 {
			return platform + "连接操作已取消，已保存的连接仍保留"
		}
		return platform + step + "已取消"
	case "expired":
		return platform + step + "已过期"
	case "failed":
		if op.Connection.Status == "connected" {
			switch op.ErrorCode {
			case "member_tool_incomplete":
				return platform + "账号已连接，工具尚未启用"
			case "member_notifications_incomplete":
				return platform + "账号已连接，通知配置未完成"
			}
		}
		return platform + "账号" + step + "失败"
	default:
		if op.Schema == loginConnectSchema && op.Connection.Version > 0 {
			return platform + "连接已保存，请在设置中核对账号状态"
		}
		return platform + step + "结果待确认"
	}
}
