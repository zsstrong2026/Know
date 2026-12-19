// notify_im.go 把 SOP 运行的「必须知道」事件（终态 + 待审批）回传创建者的 IM 渠道。
//
// 降噪口径（Spec §3.3）：只推终态与待审批，节点级细粒度事件一律不推。
// 站内通知仍是主通道（NotificationService），IM 推送是它的补充：绑定缺失、
// 平台拒绝、令牌过期都只记日志，绝不反过来影响运行与站内通知。
package sop

import (
	"context"
	"strings"

	"github.com/Tencent/WeKnora/internal/approvalnotice"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// IM 推送的事件类型（与引擎 Notify 回调的 kind 同名）。
const (
	notifyKindRunFinished      = "sop_run_finished"
	notifyKindRunFailed        = "sop_run_failed"
	notifyKindApproval         = "sop_approval"
	notifyKindApprovalEscalate = "sop_approval_escalation"
)

// IPusher 是 IM 主动推送的窄接口（正式实现为 im.PushService）。
// 未绑定、平台不可用时实现侧自行 no-op；令牌过期折叠成错误返回。
// 终态走进展通道（受免打扰约束），待审批走审批通道（可穿透免打扰）。
type IPusher interface {
	PushProgress(ctx context.Context, tenantID uint64, platform, imUserID, text string) error
	PushApproval(ctx context.Context, tenantID uint64, platform, imUserID, text string) error
	// 带来源引用的版本：审计页据此回溯到具体运行。
	PushProgressWithRef(ctx context.Context, tenantID uint64, platform, imUserID, text string, ref types.PushRef) error
	PushApprovalWithRef(ctx context.Context, tenantID uint64, platform, imUserID, text string, ref types.PushRef) error
}

// NotifyInput 是一次回传所需的全部上下文。
type NotifyInput struct {
	TenantID  uint64
	CreatorID string // 运行创建者（run.CreatedBy），收件人只可能是他本人
	Kind      string
	Title     string
	Body      string
	RefID     string // 运行 ID，用来拼网页深链
}

// NotifyIM 把运行终态/待审批事件推到创建者当前 active 的 IM 绑定上。
//
// 任何一步失败都静默返回（只记日志）：IM 是补充通道，不能拖累主流程。
func NotifyIM(ctx context.Context, pushes IPusher, bindings interfaces.IMBindingRepository, in NotifyInput) {
	if pushes == nil || bindings == nil || in.CreatorID == "" {
		return
	}
	text, ok := notifyIMText(in.Kind, in.Title, in.Body, in.RefID)
	if !ok {
		return
	}
	b, err := bindings.FindActiveBindingByUser(ctx, in.TenantID, in.CreatorID)
	if err != nil || b == nil || b.Platform == "" || b.IMUserID == "" {
		return
	}
	ref := types.PushRef{SourceType: "sop_run", SourceID: in.RefID}
	push := pushes.PushProgressWithRef
	if in.Kind == notifyKindApproval || in.Kind == notifyKindApprovalEscalate {
		// 审批（含超时升级）必须能穿透夜间免打扰：用户不处理，运行会一直卡着。
		push = pushes.PushApprovalWithRef
	}
	if perr := push(ctx, in.TenantID, b.Platform, b.IMUserID, text, ref); perr != nil {
		logger.Warnf(ctx, "[SOP] IM push failed: run=%s kind=%s err=%v", in.RefID, in.Kind, perr)
	}
}

// notifyIMText 把事件渲染成一句 IM 文案；ok=false 表示这类事件不该推。
func notifyIMText(kind, title, body, refID string) (string, bool) {
	switch kind {
	case notifyKindRunFinished:
		return "✅ SOP 运行成功：" + title, true
	case notifyKindRunFailed:
		if body == "" {
			return "❌ SOP 运行失败：" + title, true
		}
		return "❌ SOP 运行失败：" + title + "（" + body + "）", true
	case notifyKindApproval:
		return approvalnotice.SOPApprovalText(title, refID), true
	case notifyKindApprovalEscalate:
		return approvalnotice.SOPEscalationText(title, refID), true
	case "sop_action":
		text := "🔔 " + title
		if body = strings.TrimSpace(body); body != "" {
			text += "：" + body
		}
		if link := approvalnotice.WebLink("/platform/sop/runs/" + refID); refID != "" && link != "" {
			text += "：" + link
		}
		return text, true
	default:
		return "", false
	}
}
