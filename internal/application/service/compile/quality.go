package compile

import (
	"context"
	"encoding/json"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
)

const (
	compileQualityDefaultThreshold = 0.85
	compileQualityDefaultLimit     = 50
	compileQualityMaxLimit         = 200
)

// GetQualityReport 汇总单个资产的质量指标并列出低质量实例（低置信度 / 冲突 / 缺少证据 / 质量提示）。
func (s *Service) GetQualityReport(
	ctx context.Context, assetID string, query types.CompileQualityReportQuery,
) (*types.CompileQualityReport, error) {
	asset, shared, err := s.requireAssetRead(ctx, assetID)
	if err != nil {
		return nil, err
	}
	if !shared {
		_ = s.refreshSourceState(ctx, asset)
	}

	threshold := query.LowConfidenceThreshold
	if threshold == 0 {
		threshold = compileQualityDefaultThreshold
	}
	if threshold <= 0 || threshold > 1 {
		return nil, compileBadRequest("low_confidence_threshold must be within (0, 1]")
	}
	limit := query.Limit
	if limit <= 0 {
		limit = compileQualityDefaultLimit
	}
	if limit > compileQualityMaxLimit {
		limit = compileQualityMaxLimit
	}

	now := time.Now()
	report := &types.CompileQualityReport{
		AssetID:                asset.ID,
		AssetName:              asset.Name,
		AssetKind:              asset.Kind,
		AssetStatus:            asset.Status,
		CurrentVersion:         asset.CurrentVersion,
		GeneratedAt:            now,
		LowConfidenceThreshold: threshold,
		QualityFlagCounts:      map[string]int{},
		Issues:                 make([]*types.CompileQualityIssue, 0),
	}
	// 来源一致性：缺失 / 过期文档数来自最新的资产来源状态。
	var sourceState types.CompileSourceState
	if len(asset.SourceState) > 0 {
		_ = json.Unmarshal(asset.SourceState, &sourceState)
	}
	report.MissingDocs = len(sourceState.MissingDocs)
	report.UpdatedDocs = len(sourceState.UpdatedDocs)

	totalDocs := map[string]struct{}{}
	for _, ref := range compileAssetDocRefs(asset.SourceRefs) {
		if id := compileDocIDFromRef(ref); id != "" {
			totalDocs[id] = struct{}{}
		}
	}
	report.SchemaTotalDocs = len(totalDocs)

	// Schema 资产只有结构指标，没有实例质量数据。
	if asset.Kind == types.CompileAssetKindOntologySchema {
		if schema, err := decodeSchema(asset.Content); err == nil {
			report.SchemaObjects = len(schema.Objects)
			report.SchemaRelations = len(schema.Relations)
		}
		return report, nil
	}
	if !isCompileInstanceKind(asset.Kind) {
		return nil, compileBadRequest("quality report requires an ontology schema or instance asset")
	}

	entities, err := s.listAllEntities(ctx, asset.TenantID, asset.ID, types.CompileInstanceFilter{})
	if err != nil {
		return nil, err
	}
	relations, err := s.listAllRelations(ctx, asset.TenantID, asset.ID, types.CompileInstanceFilter{})
	if err != nil {
		return nil, err
	}

	coveredDocs := map[string]struct{}{}
	confidenceSum := 0.0
	issues := make([]*types.CompileQualityIssue, 0)
	collectEntity := func(entity *types.CompileEntity) {
		if entity == nil {
			return
		}
		report.EntityTotal++
		switch entity.ReviewStatus {
		case types.CompileReviewStatusApproved:
			report.EntityApproved++
		case types.CompileReviewStatusRejected:
			report.EntityRejected++
		default:
			report.EntityPending++
		}
		hasEvidence := compileInstanceHasEvidence(entity.SourceRefs, entity.ChunkRefs)
		conflicts := compileConflictCount(entity.Conflicts)
		reasons := compileQualityIssueReasons(entity.Confidence, threshold, conflicts, hasEvidence, entity.QualityFlags)
		accumulateQualityStats(report, entity.Confidence, hasEvidence, conflicts, entity.QualityFlags, threshold)
		collectCoverageDocs(entity.SourceRefs, totalDocs, coveredDocs)
		confidenceSum += entity.Confidence
		if len(reasons) > 0 {
			report.IssueTotal++
			issues = append(issues, &types.CompileQualityIssue{
				Kind:         "entity",
				ID:           entity.ID,
				Type:         entity.EntityType,
				Name:         entity.Name,
				Confidence:   entity.Confidence,
				ReviewStatus: entity.ReviewStatus,
				QualityFlags: entity.QualityFlags,
				Conflicts:    conflicts,
				HasEvidence:  hasEvidence,
				Reasons:      reasons,
			})
		}
	}
	collectRelation := func(relation *types.CompileRelation) {
		if relation == nil {
			return
		}
		report.RelationTotal++
		switch relation.ReviewStatus {
		case types.CompileReviewStatusApproved:
			report.RelationApproved++
		case types.CompileReviewStatusRejected:
			report.RelationRejected++
		default:
			report.RelationPending++
		}
		hasEvidence := compileInstanceHasEvidence(relation.SourceRefs, relation.ChunkRefs)
		conflicts := compileConflictCount(relation.Conflicts)
		reasons := compileQualityIssueReasons(relation.Confidence, threshold, conflicts, hasEvidence, relation.QualityFlags)
		accumulateQualityStats(report, relation.Confidence, hasEvidence, conflicts, relation.QualityFlags, threshold)
		collectCoverageDocs(relation.SourceRefs, totalDocs, coveredDocs)
		confidenceSum += relation.Confidence
		if len(reasons) > 0 {
			report.IssueTotal++
			issues = append(issues, &types.CompileQualityIssue{
				Kind:         "relation",
				ID:           relation.ID,
				Type:         relation.RelationType,
				Name:         relation.Name,
				Confidence:   relation.Confidence,
				ReviewStatus: relation.ReviewStatus,
				QualityFlags: relation.QualityFlags,
				Conflicts:    conflicts,
				HasEvidence:  hasEvidence,
				Reasons:      reasons,
			})
		}
	}
	for _, entity := range entities {
		collectEntity(entity)
	}
	for _, relation := range relations {
		collectRelation(relation)
	}

	totalInstances := report.EntityTotal + report.RelationTotal
	if totalInstances > 0 {
		reviewed := report.EntityApproved + report.EntityRejected + report.RelationApproved + report.RelationRejected
		report.ReviewProgress = round4(float64(reviewed) / float64(totalInstances))
		report.EvidenceCoverage = round4(float64(report.EvidenceCovered) / float64(totalInstances))
		report.AverageConfidence = round4(confidenceSum / float64(totalInstances))
	}
	if report.SchemaTotalDocs > 0 {
		report.SchemaCoveredDocs = len(coveredDocs)
		report.SchemaCoverage = round4(float64(report.SchemaCoveredDocs) / float64(report.SchemaTotalDocs))
	}
	if len(report.QualityFlagCounts) == 0 {
		report.QualityFlagCounts = nil
	}

	// 低质量清单按置信度升序排列，便于优先处理最可疑的实例。
	sort.SliceStable(issues, func(i, j int) bool {
		if issues[i].Confidence != issues[j].Confidence {
			return issues[i].Confidence < issues[j].Confidence
		}
		if issues[i].Kind != issues[j].Kind {
			return issues[i].Kind < issues[j].Kind
		}
		if issues[i].Type != issues[j].Type {
			return issues[i].Type < issues[j].Type
		}
		return issues[i].Name < issues[j].Name
	})
	if len(issues) > limit {
		issues = issues[:limit]
	}
	report.Issues = issues
	return report, nil
}

// accumulateQualityStats 累计单个实例的证据、冲突、质量提示与低置信度数据。
func accumulateQualityStats(
	report *types.CompileQualityReport,
	confidence float64,
	hasEvidence bool,
	conflicts int,
	flags types.StringArray,
	threshold float64,
) {
	if hasEvidence {
		report.EvidenceCovered++
	}
	if confidence < threshold {
		report.LowConfidenceCount++
	}
	if conflicts > 0 {
		report.ConflictCount++
	}
	if len(flags) > 0 {
		report.FlaggedCount++
		for _, flag := range flags {
			report.QualityFlagCounts[flag]++
		}
	}
}

// collectCoverageDocs 把实例引用到的文档（含 Wiki 派生来源）计入覆盖率分子，
// 仅统计仍在资产引用范围内的文档。
func collectCoverageDocs(refs types.StringArray, totalDocs, coveredDocs map[string]struct{}) {
	for _, ref := range refs {
		if !strings.HasPrefix(ref, "doc:") && !strings.HasPrefix(ref, "wiki:") {
			continue
		}
		id := compileDocIDFromRef(ref)
		if id == "" {
			continue
		}
		if _, ok := totalDocs[id]; ok {
			coveredDocs[id] = struct{}{}
		}
	}
}

// compileQualityIssueReasons 汇总实例被列入低质量清单的原因。
func compileQualityIssueReasons(
	confidence, threshold float64, conflicts int, hasEvidence bool, flags types.StringArray,
) types.StringArray {
	reasons := types.StringArray{}
	if confidence < threshold {
		reasons = append(reasons, "低置信度")
	}
	if conflicts > 0 {
		reasons = append(reasons, "属性冲突")
	}
	if !hasEvidence {
		reasons = append(reasons, "缺少证据")
	}
	if len(flags) > 0 {
		reasons = append(reasons, "质量提示")
	}
	return reasons
}

func compileInstanceHasEvidence(sourceRefs, chunkRefs types.StringArray) bool {
	return len(sourceRefs) > 0 && len(chunkRefs) > 0
}

func compileConflictCount(raw types.JSON) int {
	if len(raw) == 0 {
		return 0
	}
	var conflicts []types.CompileConflict
	if err := json.Unmarshal(raw, &conflicts); err != nil {
		return 0
	}
	return len(conflicts)
}

func round4(v float64) float64 {
	return math.Round(v*10000) / 10000
}
