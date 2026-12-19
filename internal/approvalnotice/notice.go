// Package approvalnotice 统一审批中心各类待办的 IM 推送文案与网页深链。
//
// 事件驱动推送（SOP 引擎、自动化、智能体挂起）与审批中心巡检兜底必须生成
// 完全一致的文案：推送幂等键包含文案摘要，文案不一致会把同一件事推两遍。
package approvalnotice

import (
	"encoding/json"
	"net/url"
	"os"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
)

// WebLink 用 APP_EXTERNAL_URL 拼网页深链；未配置时返回空串（调用方省略链接）。
func WebLink(path string) string {
	base := strings.TrimRight(strings.TrimSpace(os.Getenv("APP_EXTERNAL_URL")), "/")
	path = strings.TrimSpace(path)
	if base == "" || path == "" {
		return ""
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return base + path
}

// SOPApprovalText 是 SOP 审批节点进入等待审批时的 IM 文案。
// 口径与历史 notifyIMText 保持一致，避免同一条待审批因文案变化重复推送。
func SOPApprovalText(title, runID string) string {
	title = firstNonEmpty(title, "审批步骤")
	text := "⏳ SOP 待审批：" + title + "，请在网页处理"
	if link := WebLink("/platform/sop/runs/" + strings.TrimSpace(runID)); link != "" {
		text += "：" + link
	}
	return text
}

// SOPEscalationText 是 SOP 审批超时升级通知的 IM 文案。
func SOPEscalationText(title, runID string) string {
	title = firstNonEmpty(title, "审批步骤")
	text := "⏳ SOP 审批已升级：" + title + "，请在网页处理"
	if link := WebLink("/platform/sop/runs/" + strings.TrimSpace(runID)); link != "" {
		text += "：" + link
	}
	return text
}

// AutomationApprovalText 是自动化运行等待人工审批时的 IM 文案。
func AutomationApprovalText(name, automationID, runID string) string {
	name = firstNonEmpty(name, "自动化任务")
	text := "⏳ 自动化待审批：" + name + "，请在网页处理"
	path := "/platform/automations/" + url.PathEscape(strings.TrimSpace(automationID))
	if strings.TrimSpace(runID) != "" {
		path += "?run=" + url.QueryEscape(strings.TrimSpace(runID))
	}
	if link := WebLink(path); link != "" {
		text += "：" + link
	}
	return text
}

// AgentPromptApprovalText 是智能体挂起等待人工确认（ask_user / 工具审批等）时的 IM 文案。
func AgentPromptApprovalText(p *types.AgentPrompt) string {
	summary := promptSummary(p)
	text := "⏳ 智能体待确认"
	if summary != "" {
		text += "：" + summary
	}
	text += "，请在网页处理"
	if p != nil && strings.TrimSpace(p.SessionID) != "" {
		if link := WebLink("/platform/chat/" + url.PathEscape(strings.TrimSpace(p.SessionID))); link != "" {
			text += "：" + link
		}
	}
	return text
}

// UserIDFromPrompt 把 AgentPrompt.UserID（Principal.StorageID）还原为平台用户 id。
// 只认 web_user:<id> 与 user:<id>；IM/嵌入访客等非账号主体返回空串（无法推送到账号绑定）。
func UserIDFromPrompt(raw string) string {
	raw = strings.TrimSpace(raw)
	for _, prefix := range []string{"web_user:", "user:"} {
		if strings.HasPrefix(raw, prefix) {
			return strings.TrimSpace(strings.TrimPrefix(raw, prefix))
		}
	}
	return ""
}

func promptSummary(p *types.AgentPrompt) string {
	if p == nil {
		return ""
	}
	var req map[string]any
	_ = json.Unmarshal(p.Request, &req)
	for _, key := range []string{"question", "title", "mcp_tool_name", "tool_name", "summary"} {
		if raw, ok := req[key].(string); ok && strings.TrimSpace(raw) != "" {
			return clipRunes(strings.TrimSpace(raw), 60)
		}
	}
	switch p.Kind {
	case types.AgentPromptKindAskUser:
		return "智能体需要你补充信息"
	case types.AgentPromptKindToolApproval:
		return "工具调用待审批"
	case types.AgentPromptKindMCPOAuth:
		return "MCP 授权待确认"
	default:
		return "人工确认待处理"
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func clipRunes(s string, max int) string {
	if max <= 0 {
		return s
	}
	rs := []rune(s)
	if len(rs) <= max {
		return s
	}
	return string(rs[:max]) + "…"
}
