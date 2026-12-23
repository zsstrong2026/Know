package types

import (
	"context"
	"time"
)

// 编译资产查询来源。
const (
	CompileUsageSourceREST  = "rest"
	CompileUsageSourceMCP   = "mcp"
	CompileUsageSourceAgent = "agent"
)

// 事件类型。
const (
	CompileUsageEventQuery     = "query"
	CompileUsageEventAgentTurn = "agent_turn"
)

// CompileUsageMeta 由调用方写入上下文，服务层自动记录事件来源与工具名。
type CompileUsageMeta struct {
	Source    string
	ToolName  string
	SessionID string
}

type compileUsageMetaKey struct{}

// WithCompileUsageMeta 在上下文附加编译查询来源信息。
func WithCompileUsageMeta(ctx context.Context, meta CompileUsageMeta) context.Context {
	return context.WithValue(ctx, compileUsageMetaKey{}, meta)
}

// CompileUsageMetaFromContext 读取上下文中附带的来源信息。
func CompileUsageMetaFromContext(ctx context.Context) (CompileUsageMeta, bool) {
	if ctx == nil {
		return CompileUsageMeta{}, false
	}
	meta, ok := ctx.Value(compileUsageMetaKey{}).(CompileUsageMeta)
	if !ok || (meta.Source == "" && meta.ToolName == "") {
		return CompileUsageMeta{}, false
	}
	return meta, true
}

// CompileUsageEvent 是编译查询 / Agent 轮次埋点事件（仅元数据，不含用户原文）。
type CompileUsageEvent struct {
	ID          string    `json:"id" gorm:"primaryKey;type:varchar(36)"`
	TenantID    uint64    `json:"tenant_id" gorm:"not null;index:idx_compile_usage_tenant_time,priority:1"`
	EventType   string    `json:"event_type" gorm:"type:varchar(24);not null;default:'query'"`
	Source      string    `json:"source" gorm:"type:varchar(16);not null;default:''"`
	ToolName    string    `json:"tool_name" gorm:"type:varchar(64);not null;default:''"`
	SpaceID     string    `json:"space_id" gorm:"type:varchar(36);not null;default:'';index:idx_compile_usage_space_time,priority:2"`
	AssetID     string    `json:"asset_id" gorm:"type:varchar(36);not null;default:'';index:idx_compile_usage_asset_time,priority:2"`
	AssetKind   string    `json:"asset_kind" gorm:"type:varchar(32);not null;default:''"`
	SessionID   string    `json:"session_id" gorm:"type:varchar(64);not null;default:''"`
	Success     bool      `json:"success" gorm:"not null;default:false"`
	HitCompile  bool      `json:"hit_compile" gorm:"not null;default:false"`
	HasCitation bool      `json:"has_citation" gorm:"not null;default:false"`
	ResultCount int       `json:"result_count" gorm:"not null;default:0"`
	DurationMS  int       `json:"duration_ms" gorm:"not null;default:0"`
	CreatedAt   time.Time `json:"created_at" gorm:"index:idx_compile_usage_tenant_time,priority:2"`
}

func (CompileUsageEvent) TableName() string { return "compile_usage_events" }

// CompileUsageEventFilter 事件查询过滤条件。
type CompileUsageEventFilter struct {
	SpaceIDs  []string
	AssetKind string
	Source    string
	From      time.Time
	To        time.Time
}

// CompileMetricsQuery 消费效果聚合接口请求。
type CompileMetricsQuery struct {
	SpaceID   string `json:"space_id"`
	AssetKind string `json:"asset_kind"`
	Source    string `json:"source"`
	Days      int    `json:"days"`
}

// CompileSourceMetrics 按查询来源聚合。
type CompileSourceMetrics struct {
	Source       string  `json:"source"`
	QueryCount   int     `json:"query_count"`
	SuccessRate  float64 `json:"success_rate"`
	NoResultRate float64 `json:"no_result_rate"`
	AvgLatencyMs float64 `json:"avg_latency_ms"`
}

// CompileToolMetrics 按 Agent / MCP 工具聚合。
type CompileToolMetrics struct {
	ToolName     string  `json:"tool_name"`
	Calls        int     `json:"calls"`
	SuccessCount int     `json:"success_count"`
	SuccessRate  float64 `json:"success_rate"`
	HitCount     int     `json:"hit_count"`
	AvgLatencyMs float64 `json:"avg_latency_ms"`
}

// CompileMetricsTrendPoint 按天趋势。
type CompileMetricsTrendPoint struct {
	Date         string  `json:"date"`
	Queries      int     `json:"queries"`
	NoResult     int     `json:"no_result"`
	AvgLatencyMs float64 `json:"avg_latency_ms"`
	AgentTurns   int     `json:"agent_turns"`
	CitedTurns   int     `json:"cited_turns"`
}

// CompileAssetMetrics 资产活跃度。
type CompileAssetMetrics struct {
	AssetID      string  `json:"asset_id"`
	AssetName    string  `json:"asset_name"`
	AssetKind    string  `json:"asset_kind"`
	SpaceID      string  `json:"space_id"`
	QueryCount   int     `json:"query_count"`
	SuccessRate  float64 `json:"success_rate"`
	NoResultRate float64 `json:"no_result_rate"`
	AvgLatencyMs float64 `json:"avg_latency_ms"`
}

// CompileQualitySummary 质量报告关联指标聚合（当前快照）。
type CompileQualitySummary struct {
	AssetCount          int     `json:"asset_count"`
	TotalInstances      int     `json:"total_instances"`
	LowQualityInstances int     `json:"low_quality_instances"`
	LowQualityRate      float64 `json:"low_quality_rate"`
	ConflictCount       int     `json:"conflict_count"`
	EvidenceCovered     int     `json:"evidence_covered"`
	EvidenceCoverage    float64 `json:"evidence_coverage"`
	AverageConfidence   float64 `json:"average_confidence"`
	FlaggedCount        int     `json:"flagged_count"`
}

// CompileMetricsResponse 编译消费效果聚合结果。
type CompileMetricsResponse struct {
	GeneratedAt time.Time `json:"generated_at"`
	WindowDays  int       `json:"window_days"`
	WindowStart time.Time `json:"window_start"`
	WindowEnd   time.Time `json:"window_end"`

	QueryCount   int                         `json:"query_count"`
	SuccessRate  float64                     `json:"success_rate"`
	NoResultRate float64                     `json:"no_result_rate"`
	AvgLatencyMs float64                     `json:"avg_latency_ms"`
	BySource     []*CompileSourceMetrics     `json:"by_source"`
	ByTool       []*CompileToolMetrics       `json:"by_tool"`
	Trend        []*CompileMetricsTrendPoint `json:"trend"`
	TopAssets    []*CompileAssetMetrics      `json:"top_assets"`

	AgentTurns           int                    `json:"agent_turns"`
	AgentHitTurns        int                    `json:"agent_hit_turns"`
	AgentCitedTurns      int                    `json:"agent_cited_turns"`
	AgentNoCitationTurns int                    `json:"agent_no_citation_turns"`
	AgentCitationRate    float64                `json:"agent_citation_rate"`
	Quality              *CompileQualitySummary `json:"quality,omitempty"`
}
