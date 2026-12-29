// approval_history.go 是审批中心的「历史」只读聚合：把已处理的智能体提示、
// SOP 人工决定与自动化审批运行并成一张时间倒序的列表。
//
// 口径与待办列表互补：
//   - 待办只看「还开放着、还能操作」的记录；历史只看已闭合的记录；
//   - 同一件事不重复出现：SOP 节点会话里的提示归 SOP 决定，自动化会话里的
//     提示归自动化运行，普通会话的提示才以 agent_prompt 身份出现；
//   - 只读，不改任何业务表。
package sop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

// ApprovalHistoryEntry 是审批中心「历史」里的一条已处理记录。
type ApprovalHistoryEntry struct {
	ID   string `json:"id"`
	Kind string `json:"kind"` // sop | agent_prompt | automation
	// RefID 指向来源主键：agent_prompt 是 prompt id，automation 是运行 id，
	// sop 是事项活动 id。
	RefID        string     `json:"ref_id"`
	Title        string     `json:"title"`
	Question     string     `json:"question,omitempty"`
	Answer       string     `json:"answer,omitempty"`
	Outcome      string     `json:"outcome"` // approved|rejected|reworked|terminated|answered|failed|canceled|expired|superseded
	CloseReason  string     `json:"close_reason,omitempty"`
	SessionID    string     `json:"session_id,omitempty"`
	SessionTitle string     `json:"session_title,omitempty"`
	ProjectName  string     `json:"project_name,omitempty"`
	ItemTitle    string     `json:"item_title,omitempty"`
	Actor        string     `json:"actor,omitempty"`
	WaitingSince time.Time  `json:"waiting_since"`
	ResolvedAt   *time.Time `json:"resolved_at,omitempty"`
}

// ListHistory 列某租户最近的已处理审批记录（时间倒序）。
//
// kind 为空返回三类全部；limit 默认 50、最大 200。
func (s *ApprovalService) ListHistory(
	ctx context.Context, tenantID uint64, kind string, limit int,
) ([]ApprovalHistoryEntry, error) {
	if s == nil {
		return nil, errors.New("审批服务未就绪：服务未构造")
	}
	if tenantID == 0 {
		return nil, errors.New("缺少租户上下文：无法查询审批历史")
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	db := s.aggregates.DB
	if db == nil {
		return []ApprovalHistoryEntry{}, nil
	}
	out := make([]ApprovalHistoryEntry, 0, limit)
	if kind == "" || kind == ApprovalKindAgentPrompt {
		out = append(out, listPromptHistory(ctx, db, tenantID, limit)...)
	}
	if kind == "" || kind == ApprovalKindSOP {
		out = append(out, listSOPHistory(ctx, db, tenantID, limit)...)
	}
	if kind == "" || kind == ApprovalKindAutomation {
		out = append(out, listAutomationHistory(ctx, db, tenantID, limit)...)
	}
	sort.SliceStable(out, func(i, j int) bool {
		return historyTime(out[i]).After(historyTime(out[j]))
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// historyTime 取排序时间：优先处理完成时间，缺失时退回等待开始时间。
func historyTime(e ApprovalHistoryEntry) time.Time {
	if e.ResolvedAt != nil {
		return *e.ResolvedAt
	}
	return e.WaitingSince
}

// historySessionMeta 是历史卡片需要的会话信息。
type historySessionMeta struct {
	Title       string
	Kind        string
	Description string
}

// loadHistorySessions 批量取会话元信息（只读 sessions 表）。
func loadHistorySessions(ctx context.Context, db *gorm.DB, tenantID uint64, ids []string) map[string]historySessionMeta {
	out := map[string]historySessionMeta{}
	if db == nil || len(ids) == 0 {
		return out
	}
	var rows []struct {
		ID          string `gorm:"column:id"`
		Title       string `gorm:"column:title"`
		Kind        string `gorm:"column:kind"`
		Description string `gorm:"column:description"`
	}
	if err := db.WithContext(ctx).Table("sessions").
		Select("id, title, kind, description").
		Where("tenant_id = ? AND id IN ?", tenantID, ids).
		Scan(&rows).Error; err != nil {
		return out
	}
	for _, r := range rows {
		out[r.ID] = historySessionMeta{
			Title: strings.TrimSpace(r.Title), Kind: r.Kind, Description: strings.TrimSpace(r.Description),
		}
	}
	return out
}

// listPromptHistory 列普通会话里已闭合的智能体提示（SOP / 自动化会话由各自历史承载）。
func listPromptHistory(ctx context.Context, db *gorm.DB, tenantID uint64, limit int) []ApprovalHistoryEntry {
	if db == nil {
		return nil
	}
	var prompts []types.AgentPrompt
	err := db.WithContext(ctx).
		Where("tenant_id = ? AND status IN ?", tenantID, []string{
			types.AgentPromptAnswered, types.AgentPromptDone, types.AgentPromptFailed,
			types.AgentPromptCanceled, types.AgentPromptExpired, types.AgentPromptSuperseded,
			types.AgentPromptExecuting,
		}).
		Where("kind IN ?", []string{
			types.AgentPromptKindAskUser, types.AgentPromptKindToolApproval, types.AgentPromptKindMCPOAuth,
		}).
		Order("COALESCE(resolved_at, updated_at) DESC").
		Limit(limit * 2).
		Find(&prompts).Error
	if err != nil {
		return nil
	}
	ids := make([]string, 0, len(prompts))
	for i := range prompts {
		if prompts[i].SessionID != "" {
			ids = append(ids, prompts[i].SessionID)
		}
	}
	sessions := loadHistorySessions(ctx, db, tenantID, ids)
	out := make([]ApprovalHistoryEntry, 0, limit)
	for i := range prompts {
		p := &prompts[i]
		meta, ok := sessions[p.SessionID]
		if ok {
			// 自动化与 SOP 会话里的提示已由各自来源承载，避免同一件事出现两行。
			if meta.Kind == types.SessionKindAutomation ||
				strings.HasPrefix(meta.Description, strings.TrimSpace(types.SOPSessionMarker)) {
				continue
			}
		}
		entry := ApprovalHistoryEntry{
			ID:           "agent_prompt:" + p.ID,
			Kind:         ApprovalKindAgentPrompt,
			RefID:        p.ID,
			Title:        promptTitle(p),
			Outcome:      promptHistoryOutcome(p.Status),
			CloseReason:  strings.TrimSpace(p.CloseReason),
			SessionID:    p.SessionID,
			SessionTitle: meta.Title,
			Actor:        p.ResolvedBy,
			WaitingSince: p.CreatedAt,
			ResolvedAt:   p.ResolvedAt,
		}
		if q := askUserQuestion(p); q != nil {
			entry.Question = q.Question
		}
		entry.Answer = promptAnswerText(p)
		out = append(out, entry)
		if len(out) >= limit {
			break
		}
	}
	return out
}

// promptHistoryOutcome 把提示终态映射成前端展示用的结果键。
func promptHistoryOutcome(status string) string {
	switch status {
	case types.AgentPromptAnswered, types.AgentPromptDone:
		return "answered"
	case types.AgentPromptFailed:
		return "failed"
	case types.AgentPromptCanceled:
		return "canceled"
	case types.AgentPromptExpired:
		return "expired"
	case types.AgentPromptSuperseded:
		return "superseded"
	case types.AgentPromptExecuting:
		return "executing"
	default:
		return status
	}
}

// promptAnswerText 把提示的 response 翻成一句可读的答复（历史卡片直接展示）。
func promptAnswerText(p *types.AgentPrompt) string {
	if p == nil || len(p.Response) == 0 {
		return ""
	}
	switch p.Kind {
	case types.AgentPromptKindAskUser:
		var a types.AskUserPromptResponse
		if json.Unmarshal(p.Response, &a) != nil {
			return strings.TrimSpace(string(p.Response))
		}
		if a.Declined {
			return "暂不回答"
		}
		var q types.AskUserPromptRequest
		_ = json.Unmarshal(p.Request, &q)
		parts := make([]string, 0, 3)
		if len(a.Selected) > 0 {
			parts = append(parts, strings.Join(a.Selected, "、"))
		}
		for _, f := range q.Fields {
			v, ok := a.Values[f.Name]
			if !ok || v == nil {
				continue
			}
			label := strings.TrimSpace(f.Label)
			if label == "" {
				label = f.Name
			}
			parts = append(parts, fmt.Sprintf("%s：%v", label, v))
		}
		if text := strings.TrimSpace(a.Text); text != "" {
			parts = append(parts, text)
		}
		return strings.Join(parts, "；")
	case types.AgentPromptKindToolApproval:
		var a types.ToolApprovalPromptResponse
		if json.Unmarshal(p.Response, &a) != nil {
			return strings.TrimSpace(string(p.Response))
		}
		text := "已拒绝"
		if a.Approved {
			text = "已批准"
		}
		if reason := strings.TrimSpace(a.Reason); reason != "" {
			text += "：" + reason
		}
		return text
	case types.AgentPromptKindMCPOAuth:
		var a types.MCPOAuthPromptResponse
		if json.Unmarshal(p.Response, &a) != nil {
			return strings.TrimSpace(string(p.Response))
		}
		if a.Authorized {
			return "已授权"
		}
		return "未授权"
	default:
		return strings.TrimSpace(string(p.Response))
	}
}

// listSOPHistory 从事项业务活动里取人工审批决定（通过/打回/重跑/终止/补充答复）。
func listSOPHistory(ctx context.Context, db *gorm.DB, tenantID uint64, limit int) []ApprovalHistoryEntry {
	if db == nil {
		return nil
	}
	var rows []struct {
		ID          string    `gorm:"column:id"`
		ItemID      string    `gorm:"column:item_id"`
		Actor       string    `gorm:"column:actor"`
		Action      string    `gorm:"column:action"`
		Detail      string    `gorm:"column:detail"`
		CreatedAt   time.Time `gorm:"column:created_at"`
		ItemTitle   string    `gorm:"column:item_title"`
		ProjectName string    `gorm:"column:project_name"`
	}
	err := db.WithContext(ctx).Table("sop_item_activities AS a").
		Select("a.id, a.item_id, a.actor, a.action, a.detail, a.created_at, "+
			"i.title AS item_title, p.name AS project_name").
		Joins("LEFT JOIN sop_items AS i ON i.id = a.item_id AND i.tenant_id = a.tenant_id").
		Joins("LEFT JOIN sop_projects AS p ON p.id = i.project_id AND p.tenant_id = a.tenant_id").
		Where("a.tenant_id = ? AND a.kind = ?", tenantID, types.SopActivityKindBusiness).
		Where("(a.action IN ? OR (a.action = ? AND a.actor = ?))",
			[]string{"approve", "reject", "rework", "terminate"}, "human_context", "answer").
		Order("a.created_at DESC").
		Limit(limit).
		Scan(&rows).Error
	if err != nil {
		return nil
	}
	out := make([]ApprovalHistoryEntry, 0, len(rows))
	for _, r := range rows {
		title := strings.TrimSpace(r.ItemTitle)
		if title == "" {
			title = "SOP 流程"
		}
		resolved := r.CreatedAt
		out = append(out, ApprovalHistoryEntry{
			ID:           "sop:" + r.ID,
			Kind:         ApprovalKindSOP,
			RefID:        r.ID,
			Title:        title,
			Answer:       strings.TrimSpace(r.Detail),
			Outcome:      sopHistoryOutcome(r.Action),
			ProjectName:  strings.TrimSpace(r.ProjectName),
			ItemTitle:    title,
			Actor:        r.Actor,
			WaitingSince: resolved,
			ResolvedAt:   &resolved,
		})
	}
	return out
}

// sopHistoryOutcome 把事项活动动作映射成前端展示用的结果键。
func sopHistoryOutcome(action string) string {
	switch action {
	case "approve":
		return "approved"
	case "reject":
		return "rejected"
	case "rework":
		return "reworked"
	case "terminate":
		return "terminated"
	case "human_context":
		return "answered"
	default:
		return action
	}
}

// listAutomationHistory 取自动化运行里经过审批并已收口的记录。
func listAutomationHistory(ctx context.Context, db *gorm.DB, tenantID uint64, limit int) []ApprovalHistoryEntry {
	if db == nil {
		return nil
	}
	var rows []struct {
		RunID          string     `gorm:"column:run_id"`
		SessionID      string     `gorm:"column:session_id"`
		RunStatus      string     `gorm:"column:run_status"`
		PromptID       string     `gorm:"column:prompt_id"`
		AutomationName string     `gorm:"column:automation_name"`
		PromptKind     string     `gorm:"column:prompt_kind"`
		Request        types.JSON `gorm:"column:request"`
		Response       types.JSON `gorm:"column:response"`
		CloseReason    string     `gorm:"column:close_reason"`
		PromptStatus   string     `gorm:"column:prompt_status"`
		CreatedAt      time.Time  `gorm:"column:created_at"`
		ResolvedAt     *time.Time `gorm:"column:resolved_at"`
		UpdatedAt      time.Time  `gorm:"column:updated_at"`
	}
	err := db.WithContext(ctx).Table("automation_runs AS r").
		Select("r.id AS run_id, r.session_id, r.status AS run_status, r.pending_prompt_id AS prompt_id, "+
			"a.name AS automation_name, p.kind AS prompt_kind, p.request, p.response, p.close_reason, "+
			"p.status AS prompt_status, p.created_at, p.resolved_at, r.updated_at").
		Joins("JOIN automations AS a ON a.id = r.automation_id AND a.tenant_id = r.tenant_id").
		Joins("JOIN agent_prompts AS p ON p.id = r.pending_prompt_id AND p.tenant_id = r.tenant_id").
		Where("r.tenant_id = ? AND r.pending_prompt_id <> '' AND r.status NOT IN ?", tenantID,
			[]string{types.AutomationRunQueued, types.AutomationRunRunning, types.AutomationRunAwaitingApproval}).
		Order("r.updated_at DESC").
		Limit(limit).
		Scan(&rows).Error
	if err != nil {
		return nil
	}
	ids := make([]string, 0, len(rows))
	for i := range rows {
		if rows[i].SessionID != "" {
			ids = append(ids, rows[i].SessionID)
		}
	}
	sessions := loadHistorySessions(ctx, db, tenantID, ids)
	out := make([]ApprovalHistoryEntry, 0, len(rows))
	for i := range rows {
		r := &rows[i]
		prompt := &types.AgentPrompt{
			ID: r.PromptID, Kind: r.PromptKind, Request: r.Request, Response: r.Response,
			Status: r.PromptStatus, CloseReason: r.CloseReason, ResolvedAt: r.ResolvedAt,
		}
		title := strings.TrimSpace(r.AutomationName)
		if title == "" {
			title = "自动化运行"
		}
		resolved := r.UpdatedAt
		if r.ResolvedAt != nil {
			resolved = *r.ResolvedAt
		}
		out = append(out, ApprovalHistoryEntry{
			ID:           "automation:" + r.RunID,
			Kind:         ApprovalKindAutomation,
			RefID:        r.RunID,
			Title:        title,
			Outcome:      automationHistoryOutcome(prompt, r.RunStatus),
			CloseReason:  strings.TrimSpace(r.CloseReason),
			SessionID:    r.SessionID,
			SessionTitle: sessions[r.SessionID].Title,
			WaitingSince: r.CreatedAt,
			ResolvedAt:   &resolved,
			Answer:       promptAnswerText(prompt),
		})
	}
	return out
}

// automationHistoryOutcome 优先按审批答复判断结果，缺失时退回运行终态。
func automationHistoryOutcome(p *types.AgentPrompt, runStatus string) string {
	if p != nil && len(p.Response) > 0 && p.Kind == types.AgentPromptKindToolApproval {
		var a types.ToolApprovalPromptResponse
		if json.Unmarshal(p.Response, &a) == nil {
			if a.Approved {
				return "approved"
			}
			return "rejected"
		}
	}
	switch runStatus {
	case types.AutomationRunSucceeded:
		return "approved"
	case types.AutomationRunCancelled:
		return "canceled"
	case types.AutomationRunFailed, types.AutomationRunNeedsAttention:
		return "failed"
	default:
		return runStatus
	}
}
