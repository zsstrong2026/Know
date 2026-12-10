package profile

import (
	"context"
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
