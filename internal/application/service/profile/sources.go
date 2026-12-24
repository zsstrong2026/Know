package profile

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// SourcesDeps 是真实来源适配器的依赖（全部为窄仓储接口）。
type SourcesDeps struct {
	Memory   interfaces.MemoryRepository
	Insights interfaces.InsightRepository
	Todo     interfaces.WorkbenchTodoRepository
	Runs     interfaces.SopRunRepository
}

// repoSources 用仓储实现 ProactiveSources。
type repoSources struct {
	deps SourcesDeps
}

// NewRepoSources 构造真实来源适配器。
func NewRepoSources(deps SourcesDeps) ProactiveSources { return &repoSources{deps: deps} }

// MemoryItemsSince 取该用户在水位之后的活跃记忆。
// MemoryRepository.ListActiveByKinds 需要 scope（subject=web_user:<owner>）。
func (r *repoSources) MemoryItemsSince(
	ctx context.Context, tenantID uint64, ownerID string, since time.Time, limit int,
) ([]MemoryRef, error) {
	if r.deps.Memory == nil {
		return nil, nil
	}
	scope := interfaces.MemoryScope{TenantID: tenantID, SubjectID: "web_user:" + ownerID}
	items, err := r.deps.Memory.ListActiveByKinds(ctx, scope, types.MemoryKinds, limit)
	if err != nil {
		logger.Warnf(ctx, "[profile] load memory items: %v", err)
		return nil, nil // 旁路：来源读取失败不阻断刷新
	}
	out := make([]MemoryRef, 0, len(items))
	for _, it := range items {
		if since.After(it.UpdatedAt) && !since.IsZero() {
			continue
		}
		out = append(out, MemoryRef{
			ID: it.ID, Kind: it.Kind, Topic: it.Topic, Content: it.Content,
			Importance: it.Importance, UpdatedAt: it.UpdatedAt,
		})
	}
	return out, nil
}

// InsightReportsSince 取水位之后生成的洞察报告摘要（按主题遍历取最新）。
func (r *repoSources) InsightReportsSince(
	ctx context.Context, tenantID uint64, ownerID string, since time.Time, limit int,
) ([]InsightRef, error) {
	if r.deps.Insights == nil {
		return nil, nil
	}
	themes, err := r.deps.Insights.ListThemes(ctx, tenantID, ownerID)
	if err != nil {
		logger.Warnf(ctx, "[profile] list insight themes: %v", err)
		return nil, nil
	}
	var out []InsightRef
	for _, th := range themes {
		if len(out) >= limit {
			break
		}
		rep, err := r.deps.Insights.LatestReportByTheme(ctx, tenantID, ownerID, th.ID)
		if err != nil || rep == nil {
			continue
		}
		if !since.IsZero() && rep.CreatedAt.Before(since) {
			continue
		}
		out = append(out, InsightRef{
			ID: rep.ID, ThemeID: th.ID, Title: rep.Title, At: rep.CreatedAt,
			// 带上报告结论：只给标题时模型没有可提炼的素材。
			Summary: insightReportSummary(rep.ContentJSON),
		})
	}
	return out, nil
}

// BehaviorEventsSince 取水位之后的行为事件（待办完成 / SOP 终态）。
// 当前实现从待办镜像的最近同步与 SOP 终态近似构造；未接线时返回空。
func (r *repoSources) BehaviorEventsSince(
	ctx context.Context, tenantID uint64, ownerID string, since time.Time, limit int,
) ([]types.ProfileEvidence, error) {
	if r.deps.Todo == nil {
		return nil, nil
	}
	rows, err := r.deps.Todo.FindOpenMirrors(ctx, tenantID, ownerID, limit)
	if err != nil {
		logger.Warnf(ctx, "[profile] load todo mirrors: %v", err)
		return nil, nil
	}
	out := make([]types.ProfileEvidence, 0, len(rows))
	for _, m := range rows {
		if !since.IsZero() && m.SyncedAt.Before(since) {
			continue
		}
		out = append(out, types.ProfileEvidence{
			Type: "behavior", ID: m.ID, Kind: "todo_open", Ref: m.RowID, At: m.SyncedAt,
		})
	}
	return out, nil
}

// SourceText 按证据指针读取原文：记忆→正文，洞察→报告摘要+页面链接，行为→待办信息。
// 指向的来源已被删除/归档时返回 (nil, nil)，由前端提示「原文不可用」。
func (r *repoSources) SourceText(
	ctx context.Context, tenantID uint64, ownerID, typ, id string,
) (*EvidenceSource, error) {
	switch typ {
	case "memory":
		if r.deps.Memory == nil {
			return nil, nil
		}
		scope := interfaces.MemoryScope{TenantID: tenantID, SubjectID: "web_user:" + ownerID}
		it, err := r.deps.Memory.GetItem(ctx, scope, id)
		if err != nil {
			logger.Warnf(ctx, "[profile] load memory source %s: %v", id, err)
			return nil, nil
		}
		if it == nil {
			return nil, nil
		}
		title := it.Topic
		if title == "" {
			title = it.Kind
		}
		return &EvidenceSource{Title: title, Body: it.Content, Kind: it.Kind}, nil
	case "insight":
		if r.deps.Insights == nil {
			return nil, nil
		}
		rep, err := r.deps.Insights.GetReport(ctx, tenantID, ownerID, id)
		if err != nil {
			logger.Warnf(ctx, "[profile] load insight source %s: %v", id, err)
			return nil, nil
		}
		if rep == nil {
			return nil, nil
		}
		return &EvidenceSource{
			Title: rep.Title,
			Body:  insightReportSummary(rep.ContentJSON),
			Kind:  "insight",
			Link:  "/platform/workbench/insights",
		}, nil
	case "behavior":
		if r.deps.Todo == nil {
			return nil, nil
		}
		rows, err := r.deps.Todo.ListMirrors(ctx, tenantID, ownerID, 500)
		if err != nil {
			logger.Warnf(ctx, "[profile] list todo sources: %v", err)
			return nil, nil
		}
		for _, m := range rows {
			if m != nil && m.ID == id {
				parts := make([]string, 0, 3)
				if m.Status != "" {
					parts = append(parts, "状态："+m.Status)
				}
				if m.Priority != "" {
					parts = append(parts, "优先级："+m.Priority)
				}
				if m.DueDate != "" {
					parts = append(parts, "截止："+m.DueDate)
				}
				return &EvidenceSource{Title: m.Title, Body: strings.Join(parts, "｜"), Kind: "todo_open"}, nil
			}
		}
	}
	return nil, nil
}

// insightReportSummary 从报告 content_json 中取一段可读摘要，取不到就只回标题。
func insightReportSummary(raw types.JSON) string {
	if len(raw) == 0 {
		return ""
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return ""
	}
	for _, k := range []string{"summary", "overview", "conclusion", "one_liner", "digest"} {
		if s, ok := m[k].(string); ok && strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}
