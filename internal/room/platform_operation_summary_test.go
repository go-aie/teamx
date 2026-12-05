package room

import (
	"github.com/go-aie/teamx/internal/app/builtinplatforms/gmail"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform/lark"
	"strings"
	"testing"
)

func TestPlatformOperationSummariesDescribeOnlyBusinessOutcomes(t *testing.T) {
	nativeCatalog, err := platforms.NewCatalog(gmail.Definition)
	if err != nil {
		t.Fatal(err)
	}
	for _, provider := range []string{"lark", "gitlab", "gmail", "unknown"} {
		catalog := defaultPlatformCatalog()
		if provider == "gmail" {
			catalog = nativeCatalog
		}
		platform := map[string]string{"lark": "飞书", "gitlab": "GitLab ", "gmail": "Gmail ", "unknown": "平台"}[provider]
		for _, intent := range []string{"connect", "authorize"} {
			step := "连接"
			if intent == "authorize" {
				step = "补权"
			}
			for _, status := range []string{"completed", "cancelled", "expired", "failed", "unknown"} {
				t.Run(provider+"/"+intent+"/"+status, func(t *testing.T) {
					op := platformConnectOperation{Input: platformConnectInput{Provider: provider, Intent: intent, Name: "private-name", AccountUsername: "private-user"}, Status: status, Connection: onboardingStep{Status: "connected"}}
					got := connectResultSummaryWithCatalog(catalog, op)
					want := platform + step + map[string]string{"cancelled": "已取消", "expired": "已过期", "unknown": "结果待确认"}[status]
					if status == "completed" {
						want = platform + "账号已连接"
						if intent == "authorize" {
							want = platform + "账号补权已完成"
						}
					}
					if status == "failed" {
						want = platform + "账号" + step + "失败"
					}
					if got != want || strings.Contains(got, "private") {
						t.Fatal(got, want)
					}
					if status == "completed" {
						op.Connection.Status = "unknown"
						if strings.Contains(connectResultSummaryWithCatalog(catalog, op), "已连接") {
							t.Fatal("unverified connection shown as success")
						}
					}
				})
			}
		}
	}
	for code, detail := range map[string]string{"member_tool_incomplete": "工具尚未启用", "member_notifications_incomplete": "通知配置未完成"} {
		op := platformConnectOperation{Input: platformConnectInput{Provider: "gmail"}, Status: "failed", ErrorCode: code, Connection: onboardingStep{Status: "connected"}}
		if got := connectResultSummaryWithCatalog(nativeCatalog, op); got != "Gmail 账号已连接，"+detail {
			t.Fatal(got)
		}
	}
	for _, tc := range []struct{ provider, kind, object string }{
		{"lark", "account", "飞书账号"}, {"lark", "groups", "飞书群"},
		{"gitlab", "account", "GitLab 账号"}, {"gitlab", "projects", "GitLab 项目"},
		{"scion", "account", "Scion 账号"}, {"scion", "repositories", "Scion 仓库"},
	} {
		// Provider and object are adjacent in Chinese, with a space after Latin names.
		object := tc.object
		for _, status := range []string{"completed", "cancelled", "expired"} {
			s := platformSelection{Input: platformSelectionInput{Provider: tc.provider, Kind: tc.kind}, Status: status, Chats: selectionChats([]lark.Chat{{ID: "private-chat", Name: "private-group"}}), Draft: platformSelectionDraft{Name: "private-name", ProjectPath: "private-project", ChatIDs: []string{"private-chat"}}}
			got := selectionTestSummary(s)
			want := "已选择 " + object
			if status != "completed" {
				want = object + "选择" + map[string]string{"cancelled": "已取消", "expired": "已过期"}[status]
			}
			if tc.kind == "groups" && status == "completed" {
				want = "已选择 1 个飞书群"
			}
			if got != want || strings.Contains(got, "private") || strings.Contains(got, "通知") {
				t.Fatal(got, want)
			}
		}
	}
}
