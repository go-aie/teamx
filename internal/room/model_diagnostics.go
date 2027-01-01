package room

import (
	"errors"

	"github.com/go-aie/teamx/internal/agent/dsh"
)

// Only local constraint codes and authored messages cross the HTTP boundary.
// Never return upstream text, submitted URLs, credentials or private paths.
func modelConfigDiagnostic(err error) error {
	var field *dsh.ModelConfigError
	if !errors.As(err, &field) {
		return invalidField("", "模型运行环境配置无效，请检查部署机上的 DSH 配置。")
	}
	message := "请检查此项模型设置。"
	switch field.Field {
	case "auto_profile":
		message = routingDiagnostic(field)
	case "protocol":
		message = "请选择支持的接口协议：OpenAI 兼容或 DeepSeek Messages。"
	case "base_url":
		message = "接口地址必须是完整的 http:// 或 https:// 地址，且不能包含用户名、密码、查询参数或 # 片段。"
		if field.Reason == "required" {
			message = "OpenAI 兼容接口需要填写接口地址（Base URL）。"
		}
	case "model_id":
		message = "请填写服务商提供的模型 ID，长度不能超过 1024 字节。"
	case "reasoning_effort":
		message = "推理强度无效，请选择下拉列表中的选项或保留默认。"
		if field.Reason == "deepseek" {
			message = "DeepSeek 模型不支持 minimal、medium 或 xhigh 推理强度，请选择默认、关闭（off）、低（low）、高（high）或最高（max）。"
		}
	case "context_window":
		message = "上下文窗口必须为正整数，或留空使用默认值。"
		if field.Reason == "protocol" {
			message = "DeepSeek Messages 协议不支持自定义上下文窗口，请留空。"
		}
	case "max_tokens":
		message = "输出长度上限必须为正整数，或留空使用默认值。"
		if field.Reason == "context_window" {
			message = "输出长度上限不能超过上下文窗口，请减小输出上限或增大上下文窗口；留空的参数也会使用默认限制。"
		}
		if field.Reason == "compaction" {
			message = "上下文窗口还需容纳输入和压缩摘要，请减小输出上限或增大上下文窗口。"
		}
	case "input_modalities":
		message = "输入类型必须包含文本，且只能选择不重复的文本和图片。"
		if field.Reason == "protocol" {
			message = "DeepSeek Messages 协议不支持图片输入，请选择默认或文本。"
		}
	case "compat.supports_developer_role":
		message = "developer 指令兼容性仅适用于 OpenAI 兼容接口，请将此项恢复为默认。"
	}
	return invalidField(field.Field, message)
}

func routingDiagnostic(field *dsh.ModelConfigError) string {
	switch field.Reason {
	case "unavailable":
		return "当前版本未启用自动路由。请使用支持该功能的版本，或明确清除档位。"
	case "protocol":
		if field.Expected == "openai-completions" {
			return "自动路由需要 OpenAI 兼容接口。"
		}
		return "自动路由需要使用 " + field.Expected + " 接口。"
	case "model_id":
		return "自动路由需要模型 ID 为 " + field.Expected + "。"
	case "base_url":
		return "自动路由需要使用 " + field.Expected + "。"
	default:
		return "请选择有效的自动路由档位。"
	}
}

func setupProbeDiagnostic(probe *dsh.ProbeError) (field, message string) {
	if probe.Stage == "routing_handshake" && (probe.Code == "tool_acp" || probe.Code == "timeout") {
		return "auto_profile", "自动路由启动检查未完成，请检查 DSH 安装和路由插件是否兼容。"
	}
	switch probe.Code {
	case "validation_required":
		return "auto_profile", "自动路由尚未通过当前版本验证，请重新验证模型。"
	case "headers_missing":
		return "auto_profile", "网关未返回完整有效的路由标识，无法验证自动路由。"
	case "association_missing", "transport_bypassed":
		return "auto_profile", "无法确认自动路由已正确关联对话和工具结果，请检查 DSH 与路由插件。"
	case "redirect_rejected":
		return "base_url", "模型服务返回了重定向，已拒绝转发。请核对接口地址。"
	case "target_rejected":
		return "base_url", "推理地址与自动路由配置不一致，未发送请求。"
	case "authentication", "missing":
		return "api_key", "模型服务拒绝了身份验证，请检查 API Key 是否有效，以及是否有权访问所选模型。"
	case "dns", "connection":
		return "base_url", "无法连接模型服务，请检查接口地址和部署机的网络连接。"
	case "tls":
		return "base_url", "模型服务的 HTTPS 证书验证失败，请检查接口地址和证书配置。"
	case "route_model_access":
		return "model_id", "模型服务无法访问所选模型，请核对模型 ID、接口地址及账号权限。"
	case "rate_quota":
		return "", "模型服务限流或额度不足，请检查账号额度，稍后重试。"
	case "rate_limited":
		return "", "模型服务暂时限流，请稍后重试。"
	case "quota_exceeded":
		return "", "模型服务提示账号额度不足，请检查账号额度后重试。"
	case "upstream_5xx":
		return "", "模型服务暂时异常，请稍后重试。"
	case "timeout":
		if probe.Stage == "handshake" || probe.Stage == "local_identity" || probe.Stage == "local" {
			return "", "模型运行环境启动超时，请稍后重试；持续失败请联系部署管理员。"
		}
		return "", "模型验证超时，请检查模型服务和网络连接后重试。"
	case "parameters_roles":
		return "", "模型服务拒绝了请求参数或指令角色，请核对接口协议和高级设置；若接口不支持 developer，请调整对应兼容性选项。"
	case "busy":
		return "", "已有模型验证正在进行，请稍后重试。"
	}
	if probe.Stage == "local_identity" || probe.Stage == "local" || probe.Stage == "handshake" {
		return "", "模型运行环境检查失败，请联系部署管理员检查运行环境后重试。"
	}
	if probe.Stage == "tool" {
		return "", "工具调用验证未完成，请重试；持续失败请联系部署管理员查看验证日志。"
	}
	return "", "模型验证未完成，请重试；持续失败请联系部署管理员查看验证日志。"
}
