package compile

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
)

// decodeSourceWatermark 解析来源水位；兼容空值与旧数据。
func decodeSourceWatermark(raw types.JSON) types.CompileSourceWatermark {
	wm := types.CompileSourceWatermark{}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &wm)
	}
	if wm.Docs == nil {
		wm.Docs = map[string]string{}
	}
	return wm
}

// decodeRunScope 解析增量构建任务范围。
func decodeRunScope(raw types.JSON) types.CompileRunScope {
	scope := types.CompileRunScope{}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &scope)
	}
	return scope
}

// diffSourceDocs 按水位比较来源范围内的文档，返回新增与更新文档。
func diffSourceDocs(docs []*compileSourceDoc, wm types.CompileSourceWatermark) (added, updated []*compileSourceDoc) {
	for _, doc := range docs {
		if doc == nil || doc.Knowledge == nil || doc.Knowledge.ID == "" {
			continue
		}
		prev, ok := wm.Docs[doc.Knowledge.ID]
		if !ok {
			added = append(added, doc)
			continue
		}
		prevAt, err := time.Parse(time.RFC3339Nano, prev)
		if err != nil || doc.Knowledge.UpdatedAt.After(prevAt) {
			updated = append(updated, doc)
		}
	}
	return added, updated
}

// appendUniqueDocs 合并文档列表并按 knowledge id 去重，保持先后顺序。
func appendUniqueDocs(groups ...[]*compileSourceDoc) []*compileSourceDoc {
	seen := map[string]struct{}{}
	out := make([]*compileSourceDoc, 0)
	for _, group := range groups {
		for _, doc := range group {
			if doc == nil || doc.Knowledge == nil || doc.Knowledge.ID == "" {
				continue
			}
			if _, ok := seen[doc.Knowledge.ID]; ok {
				continue
			}
			seen[doc.Knowledge.ID] = struct{}{}
			out = append(out, doc)
		}
	}
	return out
}

// SyncSource 按水位扫描单个来源的变更文档，并触发只处理变更文档的增量构建。
func (s *Service) SyncSource(
	ctx context.Context, sourceID string, req *types.SyncCompileSourceRequest,
) (*types.CompileSourceSyncResponse, error) {
	tenantID := compileTenantID(ctx)
	if tenantID == 0 {
		return nil, compileForbidden("missing tenant context")
	}
	source, err := s.repo.GetSource(ctx, tenantID, strings.TrimSpace(sourceID))
	if err != nil {
		if errors.Is(err, repository.ErrCompileNotFound) {
			return nil, compileNotFound("compile source not found")
		}
		return nil, err
	}
	space, err := s.requireSpace(ctx, source.SpaceID)
	if err != nil {
		return nil, err
	}
	asset, err := s.pickSyncTargetAsset(ctx, space.ID, req)
	if err != nil {
		return nil, err
	}
	docs, err := s.resolveDocsForSources(ctx, []*types.CompileSource{source})
	if err != nil {
		return nil, err
	}
	wm := decodeSourceWatermark(source.Watermark)
	added, updated := diffSourceDocs(docs, wm)
	changedDocs := appendUniqueDocs(added, updated)
	if len(changedDocs) == 0 {
		now := time.Now()
		source.LastSyncedAt = &now
		source.UpdatedAt = now
		if err := s.repo.UpdateSource(ctx, source); err != nil {
			return nil, err
		}
		s.logAudit(ctx, types.AuditActionCompileSourceSynced, space.ID, source.ID,
			map[string]interface{}{"added": 0, "updated": 0, "run_id": ""})
		return &types.CompileSourceSyncResponse{
			SourceID: source.ID, AssetID: asset.ID, Mode: source.Mode,
			Changed: 0, Message: "no changed documents",
		}, nil
	}
	docIDs := make(types.StringArray, 0, len(changedDocs))
	for _, doc := range changedDocs {
		docIDs = append(docIDs, doc.Knowledge.ID)
	}
	// 同一来源已有在途增量任务时直接返回该任务，避免重复入队。
	if active, err := s.findActiveIncrementalRun(ctx, tenantID, space.ID, source.ID); err == nil && active != nil {
		return &types.CompileSourceSyncResponse{
			SourceID: source.ID, AssetID: asset.ID, Mode: source.Mode,
			Added: len(added), Updated: len(updated), Changed: len(changedDocs),
			DocIDs: docIDs, Run: active, AlreadyRunning: true,
			Message: "incremental build already running",
		}, nil
	}
	run, err := s.createIncrementalBuildRun(ctx, space, source, asset, docIDs)
	if err != nil {
		return nil, err
	}
	s.logAudit(ctx, types.AuditActionCompileSourceSynced, space.ID, source.ID,
		map[string]interface{}{"added": len(added), "updated": len(updated), "run_id": run.ID})
	return &types.CompileSourceSyncResponse{
		SourceID: source.ID, AssetID: asset.ID, Mode: source.Mode,
		Added: len(added), Updated: len(updated), Changed: len(changedDocs),
		DocIDs: docIDs, Run: run,
	}, nil
}

// ScanContinuousSources 扫描所有 continuous 来源并触发增量构建，供后台调度调用。
// 私有空间需要创建者身份，后台扫描跳过，由创建者手动触发同步。
func (s *Service) ScanContinuousSources(ctx context.Context) (int, error) {
	sources, err := s.repo.ListContinuousSources(ctx)
	if err != nil {
		return 0, err
	}
	triggered := 0
	for _, source := range sources {
		if source == nil || source.Mode != types.CompileSourceModeContinuous {
			continue
		}
		tenantCtx := context.WithValue(ctx, types.TenantIDContextKey, source.TenantID)
		space, err := s.repo.GetSpace(tenantCtx, source.TenantID, source.SpaceID)
		if err != nil || space == nil {
			continue
		}
		if space.Visibility == types.CompileSpaceVisibilityPrivate {
			continue
		}
		tenantCtx = types.WithCaller(tenantCtx, types.Caller{TenantID: source.TenantID, Role: types.TenantRoleOwner})
		resp, err := s.SyncSource(tenantCtx, source.ID, nil)
		if err != nil {
			logger.Warnf(ctx, "compile continuous sync: source %s skipped: %v", source.ID, err)
			continue
		}
		if resp != nil && resp.Run != nil && !resp.AlreadyRunning {
			triggered++
		}
	}
	return triggered, nil
}

// pickSyncTargetAsset 选择增量构建的目标资产：优先显式 asset_id，否则取空间最新的本体实例资产。
func (s *Service) pickSyncTargetAsset(
	ctx context.Context, spaceID string, req *types.SyncCompileSourceRequest,
) (*types.CompileAsset, error) {
	if req != nil && strings.TrimSpace(req.AssetID) != "" {
		asset, err := s.requireAsset(ctx, strings.TrimSpace(req.AssetID))
		if err != nil {
			return nil, err
		}
		if asset.SpaceID != spaceID {
			return nil, compileNotFound("compile asset not found")
		}
		if asset.Kind != types.CompileAssetKindOntology {
			return nil, compileBadRequest("sync target must be an ontology instance asset")
		}
		return asset, nil
	}
	assets, err := s.repo.ListAssets(ctx, compileTenantID(ctx), spaceID)
	if err != nil {
		return nil, err
	}
	var latest *types.CompileAsset
	for _, asset := range assets {
		if asset == nil || asset.Kind != types.CompileAssetKindOntology {
			continue
		}
		if latest == nil || asset.UpdatedAt.After(latest.UpdatedAt) {
			latest = asset
		}
	}
	if latest == nil {
		return nil, compileBadRequest("no ontology instance asset in this space; publish a schema first")
	}
	if _, err := s.requireAsset(ctx, latest.ID); err != nil {
		return nil, err
	}
	return latest, nil
}

// findActiveIncrementalRun 查找同一来源正在排队或执行中的增量构建任务。
func (s *Service) findActiveIncrementalRun(
	ctx context.Context, tenantID uint64, spaceID, sourceID string,
) (*types.CompileRun, error) {
	runs, err := s.repo.ListRunsBySpace(ctx, tenantID, spaceID)
	if err != nil {
		return nil, err
	}
	for _, run := range runs {
		if run == nil {
			continue
		}
		if run.Status != types.CompileRunStatusQueued && run.Status != types.CompileRunStatusRunning {
			continue
		}
		scope := decodeRunScope(run.SourceSnapshot)
		if scope.Incremental && scope.SourceID == sourceID {
			return run, nil
		}
	}
	return nil, nil
}

// createIncrementalBuildRun 创建并投递只处理变更文档的 Build 任务。
func (s *Service) createIncrementalBuildRun(
	ctx context.Context, space *types.CompileSpace, source *types.CompileSource,
	asset *types.CompileAsset, docIDs types.StringArray,
) (*types.CompileRun, error) {
	caller := compileCaller(ctx)
	now := time.Now()
	run := &types.CompileRun{
		ID:             uuid.NewString(),
		TenantID:       compileTenantID(ctx),
		SpaceID:        space.ID,
		Type:           types.CompileRunTypeBuild,
		Template:       types.CompileTemplateOntology,
		SourceSnapshot: mustJSON(types.CompileRunScope{Incremental: true, SourceID: source.ID, DocIDs: docIDs}),
		TargetAssetID:  asset.ID,
		Status:         types.CompileRunStatusQueued,
		Progress:       mustJSON(types.CompileProgress{Stage: "queued", Total: len(docIDs)}),
		CreatedBy:      caller.UserID,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if err := s.repo.CreateRun(ctx, run); err != nil {
		return nil, err
	}
	if err := s.enqueueRun(ctx, run); err != nil {
		return nil, err
	}
	return run, nil
}

// updateSourceWatermark 在增量构建成功后按已处理文档推进来源水位与最后同步时间。
func (s *Service) updateSourceWatermark(
	ctx context.Context, tenantID uint64, sourceID string,
	completedDocs types.StringArray, docUpdatedAt map[string]time.Time,
) error {
	if sourceID == "" || len(completedDocs) == 0 {
		return nil
	}
	source, err := s.repo.GetSource(ctx, tenantID, sourceID)
	if err != nil {
		if errors.Is(err, repository.ErrCompileNotFound) {
			return nil
		}
		return err
	}
	wm := decodeSourceWatermark(source.Watermark)
	for _, id := range completedDocs {
		if at, ok := docUpdatedAt[id]; ok {
			wm.Docs[id] = at.Format(time.RFC3339Nano)
		}
	}
	now := time.Now()
	wm.SyncedAt = &now
	source.Watermark = mustJSON(wm)
	source.LastSyncedAt = &now
	source.UpdatedAt = now
	return s.repo.UpdateSource(ctx, source)
}
