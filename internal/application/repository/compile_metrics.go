package repository

import (
	"context"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
)

type compileMetricsRepository struct {
	db *gorm.DB
}

// NewCompileMetricsRepository 创建编译消费效果事件仓储。
func NewCompileMetricsRepository(db *gorm.DB) interfaces.CompileMetricsRepository {
	return &compileMetricsRepository{db: db}
}

func (r *compileMetricsRepository) RecordEvent(ctx context.Context, event *types.CompileUsageEvent) error {
	if event == nil {
		return nil
	}
	return r.db.WithContext(ctx).Create(event).Error
}

func (r *compileMetricsRepository) ListEvents(
	ctx context.Context, tenantID uint64, filter types.CompileUsageEventFilter,
) ([]*types.CompileUsageEvent, error) {
	if tenantID == 0 {
		return nil, nil
	}
	query := r.db.WithContext(ctx).Model(&types.CompileUsageEvent{}).
		Where("tenant_id = ?", tenantID)
	if len(filter.SpaceIDs) > 0 {
		// Agent 轮次事件不归属单个空间，空间维度聚合时一并纳入引用率口径。
		query = query.Where(
			"(space_id IN ? OR event_type = ?)",
			filter.SpaceIDs, types.CompileUsageEventAgentTurn,
		)
	}
	if filter.AssetKind != "" {
		query = query.Where("asset_kind = ?", filter.AssetKind)
	}
	if filter.Source != "" {
		query = query.Where("source = ?", filter.Source)
	}
	if !filter.From.IsZero() {
		query = query.Where("created_at >= ?", filter.From)
	}
	if !filter.To.IsZero() {
		query = query.Where("created_at <= ?", filter.To)
	}
	var events []*types.CompileUsageEvent
	err := query.Order("created_at ASC").Find(&events).Error
	if err != nil {
		return nil, err
	}
	return events, nil
}
