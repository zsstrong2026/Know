package compile

import (
	"context"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
)

const (
	compileMetricsDefaultDays = 7
	compileMetricsMaxDays     = 90
)

// SetMetricsRepository 在容器装配阶段注入消费效果事件仓储（为空时跳过埋点）。
func (s *Service) SetMetricsRepository(repo interfaces.CompileMetricsRepository) {
	s.metricsRepo = repo
}

func (s *Service) recordCompileUsage(ctx context.Context, event *types.CompileUsageEvent) {
	if s.metricsRepo == nil || event == nil {
		return
	}
	if event.ID == "" {
		event.ID = uuid.NewString()
	}
	if event.CreatedAt.IsZero() {
		event.CreatedAt = time.Now()
	}
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	if err := s.metricsRepo.RecordEvent(writeCtx, event); err != nil {
		logger.Warnf(ctx, "compile metrics: record event %s failed: %v", event.EventType, err)
	}
}

func compileUsageMeta(ctx context.Context) types.CompileUsageMeta {
	meta, ok := types.CompileUsageMetaFromContext(ctx)
	if !ok {
		return types.CompileUsageMeta{}
	}
	if meta.Source == "" {
		meta.Source = "unknown"
	}
	if meta.SessionID == "" {
		meta.SessionID, _ = types.SessionIDFromContext(ctx)
	}
	return meta
}

func (s *Service) recordQueryUsage(
	ctx context.Context, meta types.CompileUsageMeta, toolName, spaceID, assetID, assetKind string,
	started time.Time, success bool, resultCount int,
) {
	if s.metricsRepo == nil || (meta.Source == "" && meta.ToolName == "") {
		return
	}
	tool := meta.ToolName
	if tool == "" {
		tool = toolName
	}
	source := meta.Source
	if source == "" {
		source = "unknown"
	}
	s.recordCompileUsage(ctx, &types.CompileUsageEvent{
		TenantID:    compileTenantID(ctx),
		EventType:   types.CompileUsageEventQuery,
		Source:      source,
		ToolName:    tool,
		SpaceID:     spaceID,
		AssetID:     assetID,
		AssetKind:   assetKind,
		SessionID:   meta.SessionID,
		Success:     success,
		HitCompile:  success && resultCount > 0,
		ResultCount: resultCount,
		DurationMS:  int(time.Since(started).Milliseconds()),
	})
}

// recordQueryEventByContext 读取上下文来源信息并记录查询事件。
func (s *Service) recordQueryEventByContext(
	ctx context.Context, toolName, spaceID, assetID, assetKind string,
	started time.Time, success bool, resultCount int,
) {
	meta, ok := types.CompileUsageMetaFromContext(ctx)
	if !ok {
		return
	}
	if meta.SessionID == "" {
		meta.SessionID, _ = types.SessionIDFromContext(ctx)
	}
	s.recordQueryUsage(ctx, meta, toolName, spaceID, assetID, assetKind, started, success, resultCount)
}

// RecordAgentCompileTurn 记录一次使用编译工具的 Agent 会话轮次（用于引用率口径）。
func (s *Service) RecordAgentCompileTurn(
	ctx context.Context, sessionID string, hitCompile, hasCitation bool,
) error {
	tenantID := compileTenantID(ctx)
	if tenantID == 0 {
		return nil
	}
	s.recordCompileUsage(ctx, &types.CompileUsageEvent{
		TenantID:    tenantID,
		EventType:   types.CompileUsageEventAgentTurn,
		Source:      types.CompileUsageSourceAgent,
		ToolName:    "agent_turn",
		SessionID:   sessionID,
		Success:     true,
		HitCompile:  hitCompile,
		HasCitation: hasCitation,
	})
	return nil
}

// GetCompileMetrics 聚合空间级或租户级编译消费效果指标。
func (s *Service) GetCompileMetrics(
	ctx context.Context, query types.CompileMetricsQuery,
) (*types.CompileMetricsResponse, error) {
	tenantID := compileTenantID(ctx)
	if tenantID == 0 {
		return nil, compileForbidden("missing tenant context")
	}
	spaces, err := s.repo.ListSpaces(ctx, tenantID, compileCaller(ctx).UserID)
	if err != nil {
		return nil, err
	}
	var targetSpaces []*types.CompileSpace
	spaceID := strings.TrimSpace(query.SpaceID)
	if spaceID != "" {
		for _, space := range spaces {
			if space != nil && space.ID == spaceID {
				targetSpaces = append(targetSpaces, space)
				break
			}
		}
		if len(targetSpaces) == 0 {
			return nil, compileNotFound("compile space not found")
		}
	}

	days := query.Days
	if days <= 0 {
		days = compileMetricsDefaultDays
	}
	if days > compileMetricsMaxDays {
		days = compileMetricsMaxDays
	}
	now := time.Now()
	from := now.AddDate(0, 0, -(days - 1)).Truncate(24 * time.Hour)
	if from.After(now) {
		from = now
	}
	filter := types.CompileUsageEventFilter{
		AssetKind: strings.TrimSpace(query.AssetKind),
		Source:    strings.TrimSpace(query.Source),
		From:      from,
		To:        now,
	}
	if spaceID != "" {
		filter.SpaceIDs = []string{spaceID}
	}
	var events []*types.CompileUsageEvent
	if s.metricsRepo != nil {
		events, err = s.metricsRepo.ListEvents(ctx, tenantID, filter)
		if err != nil {
			return nil, err
		}
	}
	resp := aggregateCompileMetrics(events, from, now, days)
	resp.GeneratedAt = now
	for _, item := range resp.TopAssets {
		if asset, getErr := s.repo.GetAsset(ctx, tenantID, item.AssetID); getErr == nil && asset != nil {
			item.AssetName = firstNonEmpty(asset.Name, item.AssetName)
			if item.AssetKind == "" {
				item.AssetKind = asset.Kind
			}
			if item.SpaceID == "" {
				item.SpaceID = asset.SpaceID
			}
		}
	}
	resp.Quality = s.compileQualitySummary(ctx, targetSpaces, spaceID, query.AssetKind)
	return resp, nil
}

type compileAggBucket struct {
	count      int
	success    int
	noResult   int
	hit        int
	durationMS int
}

func aggregateCompileMetrics(
	events []*types.CompileUsageEvent, from, to time.Time, days int,
) *types.CompileMetricsResponse {
	resp := &types.CompileMetricsResponse{
		WindowDays: days, WindowStart: from, WindowEnd: to,
		BySource:  make([]*types.CompileSourceMetrics, 0),
		ByTool:    make([]*types.CompileToolMetrics, 0),
		Trend:     make([]*types.CompileMetricsTrendPoint, 0),
		TopAssets: make([]*types.CompileAssetMetrics, 0),
	}
	total := &compileAggBucket{}
	bySource := map[string]*compileAggBucket{}
	byTool := map[string]*compileAggBucket{}
	byAsset := map[string]*compileAggBucket{}
	assetMeta := map[string]*types.CompileUsageEvent{}
	trendMap := map[string]*types.CompileMetricsTrendPoint{}
	for i := 0; i < days; i++ {
		date := from.AddDate(0, 0, i).Format("2006-01-02")
		trendMap[date] = &types.CompileMetricsTrendPoint{Date: date}
	}

	for _, event := range events {
		if event == nil {
			continue
		}
		date := event.CreatedAt.Format("2006-01-02")
		point := trendMap[date]
		if point == nil {
			point = &types.CompileMetricsTrendPoint{Date: date}
			trendMap[date] = point
		}
		if event.EventType == types.CompileUsageEventAgentTurn {
			resp.AgentTurns++
			if event.HitCompile {
				resp.AgentHitTurns++
				if event.HasCitation {
					resp.AgentCitedTurns++
				} else {
					resp.AgentNoCitationTurns++
				}
			}
			point.AgentTurns++
			if event.HitCompile && event.HasCitation {
				point.CitedTurns++
			}
			continue
		}
		accumulateAggBucket(total, event)
		source := event.Source
		if source == "" {
			source = "unknown"
		}
		if bySource[source] == nil {
			bySource[source] = &compileAggBucket{}
		}
		accumulateAggBucket(bySource[source], event)
		if event.ToolName != "" {
			if byTool[event.ToolName] == nil {
				byTool[event.ToolName] = &compileAggBucket{}
			}
			accumulateAggBucket(byTool[event.ToolName], event)
		}
		if event.AssetID != "" {
			if byAsset[event.AssetID] == nil {
				byAsset[event.AssetID] = &compileAggBucket{}
				assetMeta[event.AssetID] = event
			}
			accumulateAggBucket(byAsset[event.AssetID], event)
		}
		point.Queries++
		if event.Success && event.ResultCount == 0 {
			point.NoResult++
		}
		point.AvgLatencyMs += float64(event.DurationMS)
	}

	resp.QueryCount = total.count
	resp.SuccessRate = aggRate(total.success, total.count)
	resp.NoResultRate = aggRate(total.noResult, total.count)
	resp.AvgLatencyMs = aggAvg(total.durationMS, total.count)
	if resp.AgentTurns > 0 {
		resp.AgentCitationRate = roundMetric(float64(resp.AgentCitedTurns) / float64(resp.AgentTurns))
	}

	for source, bucket := range bySource {
		resp.BySource = append(resp.BySource, &types.CompileSourceMetrics{
			Source: source, QueryCount: bucket.count,
			SuccessRate:  aggRate(bucket.success, bucket.count),
			NoResultRate: aggRate(bucket.noResult, bucket.count),
			AvgLatencyMs: aggAvg(bucket.durationMS, bucket.count),
		})
	}
	sort.SliceStable(resp.BySource, func(i, j int) bool {
		if resp.BySource[i].QueryCount != resp.BySource[j].QueryCount {
			return resp.BySource[i].QueryCount > resp.BySource[j].QueryCount
		}
		return resp.BySource[i].Source < resp.BySource[j].Source
	})
	for tool, bucket := range byTool {
		resp.ByTool = append(resp.ByTool, &types.CompileToolMetrics{
			ToolName: tool, Calls: bucket.count, SuccessCount: bucket.success,
			SuccessRate:  aggRate(bucket.success, bucket.count),
			HitCount:     bucket.hit,
			AvgLatencyMs: aggAvg(bucket.durationMS, bucket.count),
		})
	}
	sort.SliceStable(resp.ByTool, func(i, j int) bool {
		if resp.ByTool[i].Calls != resp.ByTool[j].Calls {
			return resp.ByTool[i].Calls > resp.ByTool[j].Calls
		}
		return resp.ByTool[i].ToolName < resp.ByTool[j].ToolName
	})
	for assetID, bucket := range byAsset {
		meta := assetMeta[assetID]
		resp.TopAssets = append(resp.TopAssets, &types.CompileAssetMetrics{
			AssetID: assetID, AssetName: assetID, AssetKind: meta.AssetKind, SpaceID: meta.SpaceID,
			QueryCount:   bucket.count,
			SuccessRate:  aggRate(bucket.success, bucket.count),
			NoResultRate: aggRate(bucket.noResult, bucket.count),
			AvgLatencyMs: aggAvg(bucket.durationMS, bucket.count),
		})
	}
	sort.SliceStable(resp.TopAssets, func(i, j int) bool {
		if resp.TopAssets[i].QueryCount != resp.TopAssets[j].QueryCount {
			return resp.TopAssets[i].QueryCount > resp.TopAssets[j].QueryCount
		}
		return resp.TopAssets[i].AssetID < resp.TopAssets[j].AssetID
	})
	if len(resp.TopAssets) > 10 {
		resp.TopAssets = resp.TopAssets[:10]
	}
	for date, point := range trendMap {
		if point.Queries > 0 {
			point.AvgLatencyMs = aggAvg(int(point.AvgLatencyMs), point.Queries)
		}
		resp.Trend = append(resp.Trend, point)
		_ = date
	}
	sort.SliceStable(resp.Trend, func(i, j int) bool { return resp.Trend[i].Date < resp.Trend[j].Date })
	return resp
}

func accumulateAggBucket(bucket *compileAggBucket, event *types.CompileUsageEvent) {
	if bucket == nil || event == nil {
		return
	}
	bucket.count++
	if event.Success {
		bucket.success++
	}
	if event.Success && event.ResultCount == 0 {
		bucket.noResult++
	}
	if event.HitCompile {
		bucket.hit++
	}
	bucket.durationMS += event.DurationMS
}

func aggRate(part, total int) float64 {
	if total <= 0 {
		return 0
	}
	return roundMetric(float64(part) / float64(total))
}

func aggAvg(sumMS, count int) float64 {
	if count <= 0 {
		return 0
	}
	return roundMetric(float64(sumMS) / float64(count))
}

func roundMetric(value float64) float64 {
	return math.Round(value*10000) / 10000
}

// compileQualitySummary 聚合当前空间/租户下实例资产的质量快照。
func (s *Service) compileQualitySummary(
	ctx context.Context, targetSpaces []*types.CompileSpace, spaceID, assetKind string,
) *types.CompileQualitySummary {
	if len(targetSpaces) == 0 {
		// 未指定空间时按可见空间聚合。
		spaces, err := s.repo.ListSpaces(ctx, compileTenantID(ctx), compileCaller(ctx).UserID)
		if err != nil {
			return nil
		}
		targetSpaces = spaces
	}
	summary := &types.CompileQualitySummary{}
	totalInstances := 0
	confidenceSum := 0.0
	evidenceCovered := 0
	for _, space := range targetSpaces {
		if space == nil {
			continue
		}
		assets, err := s.repo.ListAssets(ctx, space.TenantID, space.ID)
		if err != nil {
			continue
		}
		for _, asset := range assets {
			if asset == nil || !isCompileInstanceKind(asset.Kind) {
				continue
			}
			if assetKind != "" && asset.Kind != assetKind {
				continue
			}
			report, err := s.GetQualityReport(ctx, asset.ID, types.CompileQualityReportQuery{Limit: 1})
			if err != nil || report == nil {
				continue
			}
			instances := report.EntityTotal + report.RelationTotal
			summary.AssetCount++
			summary.TotalInstances += instances
			summary.LowQualityInstances += report.IssueTotal
			summary.ConflictCount += report.ConflictCount
			summary.FlaggedCount += report.FlaggedCount
			summary.EvidenceCovered += report.EvidenceCovered
			totalInstances += instances
			evidenceCovered += report.EvidenceCovered
			confidenceSum += report.AverageConfidence * float64(instances)
		}
	}
	if totalInstances > 0 {
		summary.LowQualityRate = roundMetric(float64(summary.LowQualityInstances) / float64(totalInstances))
		summary.AverageConfidence = roundMetric(confidenceSum / float64(totalInstances))
	}
	if totalInstances > 0 {
		summary.EvidenceCoverage = roundMetric(float64(evidenceCovered) / float64(totalInstances))
	}
	if summary.AssetCount == 0 {
		return nil
	}
	_ = spaceID
	return summary
}
