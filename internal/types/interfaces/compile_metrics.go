package interfaces

import (
	"context"

	"github.com/Tencent/WeKnora/internal/types"
)

// CompileMetricsRepository 是编译消费效果事件的轻量存储与查询接口。
type CompileMetricsRepository interface {
	RecordEvent(ctx context.Context, event *types.CompileUsageEvent) error
	ListEvents(ctx context.Context, tenantID uint64, filter types.CompileUsageEventFilter) ([]*types.CompileUsageEvent, error)
}
