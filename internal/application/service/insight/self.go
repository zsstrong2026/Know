// 自我洞悉：聚合 6 个内置主题各自最新一份报告，生成一份自我说明书。
// 每次生成成功保存为不可变历史版本（快照），版本号单调递增，仅保留最近 20 版。
package insight

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
)

// GetSelf 返回门槛、生成状态与历史版本列表（最新在前）。
func (s *Service) GetSelf(ctx context.Context) (*types.InsightSelfView, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return nil, err
	}
	gate, err := s.selfGate(ctx, tenantID, ownerID)
	if err != nil {
		return nil, err
	}
	view := &types.InsightSelfView{
		Gate:     *gate,
		Status:   types.InsightSelfStatusIdle,
		Versions: []*types.InsightSelfVersionSummary{},
	}
	self, err := s.repo.GetSelf(ctx, tenantID, ownerID)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	if self != nil {
		if self.Status != "" {
			view.Status = self.Status
		}
		if !self.UpdatedAt.IsZero() {
			updated := self.UpdatedAt
			view.UpdatedAt = &updated
		}
		view.Error = self.Error
		view.ModelID = self.ModelID
		// 旧数据（上线前已生成的说明书）自动落为第 1 版，保证历史可回看。
		if migrateErr := s.migrateLegacySelf(ctx, tenantID, ownerID, self, gate); migrateErr != nil {
			logger.Warnf(ctx, "insight self: migrate legacy self failed: %v", migrateErr)
		}
	}
	versions, err := s.repo.ListSelfVersions(ctx, tenantID, ownerID)
	if err != nil {
		return nil, err
	}
	view.Versions = buildSelfVersionSummaries(versions)
	view.VersionCount = len(view.Versions)
	// 下一版号基于单调递增的 version_seq，删除旧版本后也不会复用已用过的号。
	seq := 0
	if self != nil {
		seq = self.VersionSeq
	}
	if len(versions) > 0 && versions[0].VersionNo > seq {
		seq = versions[0].VersionNo
	}
	view.NextVersionNo = seq + 1
	// 就绪状态下「更新于」以最新快照时间为准（旧数据迁移后也保持一致）。
	if view.Status != types.InsightSelfStatusGenerating && len(view.Versions) > 0 {
		latestAt := view.Versions[0].CreatedAt
		view.UpdatedAt = &latestAt
		if view.ModelID == "" {
			view.ModelID = view.Versions[0].ModelID
		}
	}
	return view, nil
}

// migrateLegacySelf 把旧数据（一人一份的 insight_self）自动落为第 1 版，并把旧追问挂到该版本。
func (s *Service) migrateLegacySelf(
	ctx context.Context, tenantID uint64, ownerID string,
	self *types.InsightSelf, gate *types.InsightSelfGate,
) error {
	if self == nil || self.Status != types.InsightSelfStatusReady || len(self.ContentJSON) == 0 {
		return nil
	}
	count, err := s.repo.CountSelfVersions(ctx, tenantID, ownerID)
	if err != nil || count > 0 {
		return err
	}
	themes, err := s.builtinThemeList(ctx, tenantID, ownerID)
	if err != nil {
		return err
	}
	themeCounts := make([]types.InsightSelfThemeCount, 0, len(themes))
	digests := make([]types.InsightSelfReportDigest, 0, len(themes))
	for _, theme := range themes {
		reportCount, countErr := s.repo.CountReportsByTheme(ctx, tenantID, ownerID, theme.ID)
		if countErr != nil {
			reportCount = 0
		}
		themeCounts = append(themeCounts, types.InsightSelfThemeCount{
			Name:    theme.Name,
			Reports: int(reportCount),
		})
		if report, reportErr := s.repo.LatestReportByTheme(ctx, tenantID, ownerID, theme.ID); reportErr == nil {
			digests = append(digests, buildSelfReportDigest(theme.Name, report))
		}
	}
	docCount := 0
	if docs, docsErr := s.listWorkDocs(ctx, tenantID, ownerID); docsErr == nil {
		docCount = len(docs)
	}
	completed := types.InsightGateRequired
	required := types.InsightGateRequired
	if gate != nil {
		completed, required = gate.Completed, gate.Required
	}
	meta := types.InsightSelfVersionMeta{
		Reports:       sumThemeReports(themeCounts),
		Docs:          docCount,
		Themes:        themeCounts,
		Digests:       digests,
		GateCompleted: completed,
		GateRequired:  required,
		Delta:         "基线版本：首次生成，建立后续版本对比的起点",
		Changed:       false,
		Baseline:      true,
	}
	fillSelfMetaCoverage(&meta, self.ContentJSON)
	rawMeta, err := json.Marshal(meta)
	if err != nil {
		return err
	}
	createdAt := self.UpdatedAt
	if createdAt.IsZero() {
		createdAt = time.Now()
	}
	version := &types.InsightSelfVersion{
		ID:          uuid.New().String(),
		VersionNo:   1,
		ContentJSON: self.ContentJSON,
		MetaJSON:    types.JSON(rawMeta),
		ModelID:     self.ModelID,
		CreatedAt:   createdAt,
	}
	if err := s.repo.CreateSelfVersion(ctx, tenantID, ownerID, version); err != nil {
		// 并发请求可能已经完成迁移，唯一索引冲突时按已迁移处理。
		if existing, countErr := s.repo.CountSelfVersions(ctx, tenantID, ownerID); countErr == nil && existing > 0 {
			return nil
		}
		return err
	}
	if err := s.repo.AssignSelfMessagesToVersion(ctx, tenantID, ownerID, version.ID); err != nil {
		logger.Warnf(ctx, "insight self: assign legacy messages failed: %v", err)
	}
	self.VersionSeq = 1
	return s.repo.SaveSelf(ctx, tenantID, ownerID, self)
}

// GenerateSelf 校验门槛后异步生成一份新的自我洞悉快照；不等待模型返回。
func (s *Service) GenerateSelf(ctx context.Context) error {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return err
	}
	gate, err := s.selfGate(ctx, tenantID, ownerID)
	if err != nil {
		return err
	}
	if gate.Completed < gate.Required {
		return apperrors.NewValidationError("all builtin insight themes need a report first").
			WithDetails(map[string]interface{}{"missing": gate.Missing})
	}
	if _, err := s.chatModelFor(ctx); err != nil {
		return err
	}
	self, err := s.repo.GetSelf(ctx, tenantID, ownerID)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	if self != nil && self.Status == types.InsightSelfStatusGenerating && time.Since(self.UpdatedAt) < 10*time.Minute {
		return apperrors.NewValidationError("self insight is generating")
	}
	// 旧数据先落为第 1 版，避免首次生成把旧结论挤掉。
	if migrateErr := s.migrateLegacySelf(ctx, tenantID, ownerID, self, gate); migrateErr != nil {
		logger.Warnf(ctx, "insight self: migrate legacy self failed: %v", migrateErr)
	}
	if err := s.saveSelfStatus(ctx, tenantID, ownerID, types.InsightSelfStatusGenerating, "", ""); err != nil {
		return err
	}
	go s.executeSelfGeneration(tenantID, ownerID)
	return nil
}

// selfGate 统计 6 个内置主题中已有报告的数量与缺失名单。
func (s *Service) selfGate(
	ctx context.Context, tenantID uint64, ownerID string,
) (*types.InsightSelfGate, error) {
	if err := s.seedBuiltinThemes(ctx, tenantID, ownerID); err != nil {
		return nil, err
	}
	themes, err := s.repo.ListThemes(ctx, tenantID, ownerID)
	if err != nil {
		return nil, err
	}
	gate := &types.InsightSelfGate{Required: types.InsightGateRequired, Missing: []string{}}
	for _, theme := range themes {
		if !theme.Builtin {
			continue
		}
		// 只统计报告数量，避免为了判断门槛把 6 份报告正文都读出来。
		count, countErr := s.repo.CountReportsByTheme(ctx, tenantID, ownerID, theme.ID)
		if countErr != nil {
			return nil, countErr
		}
		if count > 0 {
			gate.Completed++
		} else {
			gate.Missing = append(gate.Missing, theme.Name)
		}
	}
	return gate, nil
}

// executeSelfGeneration 在后台聚合主题报告并调用模型，成功后落为新的不可变快照。
func (s *Service) executeSelfGeneration(tenantID uint64, ownerID string) {
	ctx := types.WithExecutionTenant(context.Background(), tenantID)
	themes, err := s.builtinThemeList(ctx, tenantID, ownerID)
	if err != nil {
		s.failSelf(ctx, tenantID, ownerID, "", "读取主题失败")
		return
	}
	inputs := make([]selfThemeInput, 0, len(themes))
	themeCounts := make([]types.InsightSelfThemeCount, 0, len(themes))
	digests := make([]types.InsightSelfReportDigest, 0, len(themes))
	missing := make([]string, 0)
	for _, theme := range themes {
		report, reportErr := s.repo.LatestReportByTheme(ctx, tenantID, ownerID, theme.ID)
		if reportErr != nil {
			if errors.Is(reportErr, gorm.ErrRecordNotFound) {
				missing = append(missing, theme.Name)
				themeCounts = append(themeCounts, types.InsightSelfThemeCount{Name: theme.Name, Reports: 0})
				continue
			}
			s.failSelf(ctx, tenantID, ownerID, "", "读取报告失败")
			return
		}
		reportCount, countErr := s.repo.CountReportsByTheme(ctx, tenantID, ownerID, theme.ID)
		if countErr != nil {
			reportCount = 1
		}
		themeCounts = append(themeCounts, types.InsightSelfThemeCount{
			Name:    theme.Name,
			Reports: int(reportCount),
		})
		inputs = append(inputs, selfThemeInput{Name: theme.Name, Content: report.ContentJSON})
		digests = append(digests, buildSelfReportDigest(theme.Name, report))
	}
	docCount := 0
	if docs, docsErr := s.listWorkDocs(ctx, tenantID, ownerID); docsErr == nil {
		docCount = len(docs)
	}
	model, err := s.chatModelFor(ctx)
	if err != nil {
		s.failSelf(ctx, tenantID, ownerID, "", "没有可用的聊天模型")
		return
	}
	var out selfOutput
	if err := callChatJSON(ctx, model, buildSelfMessages(inputs, docCount, missing), &out); err != nil {
		logger.Warnf(ctx, "insight self: generate failed: %v", err)
		s.failSelf(ctx, tenantID, ownerID, model.GetModelID(), "自我洞悉生成失败")
		return
	}
	if strings.TrimSpace(out.Portrait) == "" || len(out.Layers) == 0 {
		s.failSelf(ctx, tenantID, ownerID, model.GetModelID(), "模型返回的自我洞悉结构不完整")
		return
	}
	raw, err := json.Marshal(out)
	if err != nil {
		s.failSelf(ctx, tenantID, ownerID, model.GetModelID(), "内容序列化失败")
		return
	}
	completed := len(themes) - len(missing)
	if err := s.commitSelfVersion(
		ctx, tenantID, ownerID, types.JSON(raw), model.GetModelID(),
		themeCounts, digests, docCount, completed,
	); err != nil {
		logger.Warnf(ctx, "insight self: save version failed: %v", err)
		s.failSelf(ctx, tenantID, ownerID, model.GetModelID(), "保存自我洞悉失败")
	}
}

// commitSelfVersion 保存一份不可变快照，并把 insight_self 指针更新到最新版本。
func (s *Service) commitSelfVersion(
	ctx context.Context, tenantID uint64, ownerID string, content types.JSON, modelID string,
	themeCounts []types.InsightSelfThemeCount, digests []types.InsightSelfReportDigest,
	docCount, gateCompleted int,
) error {
	self, err := s.repo.GetSelf(ctx, tenantID, ownerID)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	versions, err := s.repo.ListSelfVersions(ctx, tenantID, ownerID)
	if err != nil {
		return err
	}
	maxNo := 0
	if len(versions) > 0 {
		maxNo = versions[0].VersionNo
	}
	seq := 0
	if self != nil {
		seq = self.VersionSeq
	}
	if maxNo > seq {
		seq = maxNo
	}
	newNo := seq + 1

	meta := types.InsightSelfVersionMeta{
		Reports:       sumThemeReports(themeCounts),
		Docs:          docCount,
		Themes:        themeCounts,
		Digests:       digests,
		GateCompleted: gateCompleted,
		GateRequired:  types.InsightGateRequired,
	}
	fillSelfMetaCoverage(&meta, content)

	// 与上一版（当前保留的最新版本）对比生成变化摘要。
	var prev *types.InsightSelfVersion
	if len(versions) > 0 {
		if loaded, loadErr := s.repo.GetSelfVersion(ctx, tenantID, ownerID, versions[0].ID); loadErr == nil {
			prev = loaded
		}
	}
	switch {
	case prev != nil:
		prevMeta := parseSelfVersionMeta(prev.MetaJSON)
		meta.Delta, meta.Changed = buildSelfDelta(prev, prevMeta, content, meta)
		meta.Baseline = false
	case seq > 0:
		// 曾经生成过但历史版本已被全部删除：本版作为新的起点，不引用已删除版本。
		meta.Delta = "重新生成：此前的历史版本已删除，本版作为新的起点"
		meta.Changed = true
		meta.Baseline = false
	default:
		meta.Delta = "基线版本：首次生成，建立后续版本对比的起点"
		meta.Changed = false
		meta.Baseline = true
	}
	rawMeta, err := json.Marshal(meta)
	if err != nil {
		return err
	}
	now := time.Now()
	version := &types.InsightSelfVersion{
		ID:          uuid.New().String(),
		VersionNo:   newNo,
		ContentJSON: content,
		MetaJSON:    types.JSON(rawMeta),
		ModelID:     modelID,
		CreatedAt:   now,
	}
	if err := s.repo.CreateSelfVersion(ctx, tenantID, ownerID, version); err != nil {
		return err
	}
	if self == nil {
		self = &types.InsightSelf{ID: uuid.New().String(), CreatedAt: now}
	}
	if self.ID == "" {
		self.ID = uuid.New().String()
	}
	self.Status = types.InsightSelfStatusReady
	self.ContentJSON = content
	self.Error = ""
	self.ModelID = modelID
	self.VersionSeq = newNo
	self.UpdatedAt = now
	if err := s.repo.SaveSelf(ctx, tenantID, ownerID, self); err != nil {
		return err
	}
	if pruneErr := s.repo.PruneSelfVersions(ctx, tenantID, ownerID, types.InsightSelfVersionLimit); pruneErr != nil {
		logger.Warnf(ctx, "insight self: prune versions failed: %v", pruneErr)
	}
	return nil
}

// GetSelfVersion 返回单个历史版本的完整内容。
func (s *Service) GetSelfVersion(ctx context.Context, id string) (*types.InsightSelfVersionDetail, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return nil, err
	}
	version, err := s.repo.GetSelfVersion(ctx, tenantID, ownerID, id)
	if err != nil {
		return nil, mapNotFound(err, "self insight version not found")
	}
	latestNo := 0
	if latest, latestErr := s.repo.LatestSelfVersion(ctx, tenantID, ownerID); latestErr == nil && latest != nil {
		latestNo = latest.VersionNo
	}
	summary := buildSelfVersionSummary(version, version.VersionNo == latestNo)
	return &types.InsightSelfVersionDetail{
		InsightSelfVersionSummary: *summary,
		Content:                   version.ContentJSON,
	}, nil
}

// DeleteSelfVersion 删除单个历史版本及其追问记录；不改其他版本编号。
func (s *Service) DeleteSelfVersion(ctx context.Context, id string) error {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return err
	}
	version, err := s.repo.GetSelfVersion(ctx, tenantID, ownerID, id)
	if err != nil {
		return mapNotFound(err, "self insight version not found")
	}
	if err := s.repo.DeleteSelfMessagesByVersion(ctx, tenantID, ownerID, version.ID); err != nil {
		return err
	}
	if err := s.repo.DeleteSelfVersion(ctx, tenantID, ownerID, version.ID); err != nil {
		return err
	}
	// 若删除的是当前最新版本，把 insight_self 指针回退到剩余最新一版（生成中不打扰）。
	self, selfErr := s.repo.GetSelf(ctx, tenantID, ownerID)
	if selfErr != nil || self == nil || self.Status == types.InsightSelfStatusGenerating {
		return nil
	}
	latest, latestErr := s.repo.LatestSelfVersion(ctx, tenantID, ownerID)
	if latestErr != nil {
		if errors.Is(latestErr, gorm.ErrRecordNotFound) {
			self.Status = types.InsightSelfStatusIdle
			self.ContentJSON = nil
			self.ModelID = ""
			self.Error = ""
			if saveErr := s.repo.SaveSelf(ctx, tenantID, ownerID, self); saveErr != nil {
				logger.Warnf(ctx, "insight self: reset latest pointer failed: %v", saveErr)
			}
		}
		return nil
	}
	self.Status = types.InsightSelfStatusReady
	self.ContentJSON = latest.ContentJSON
	self.ModelID = latest.ModelID
	self.Error = ""
	if saveErr := s.repo.SaveSelf(ctx, tenantID, ownerID, self); saveErr != nil {
		logger.Warnf(ctx, "insight self: refresh latest pointer failed: %v", saveErr)
	}
	return nil
}

// saveSelfStatus 只更新生成状态，保留旧内容（历史版本可回看，失败也不丢上一版指针）。
func (s *Service) saveSelfStatus(
	ctx context.Context, tenantID uint64, ownerID string, status, message, modelID string,
) error {
	self, err := s.repo.GetSelf(ctx, tenantID, ownerID)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	now := time.Now()
	if self == nil {
		self = &types.InsightSelf{
			ID:        uuid.New().String(),
			Status:    status,
			ModelID:   modelID,
			Error:     message,
			CreatedAt: now,
		}
	} else {
		if self.ID == "" {
			self.ID = uuid.New().String()
		}
		self.Status = status
		self.Error = message
		self.ModelID = modelID
	}
	self.UpdatedAt = now
	return s.repo.SaveSelf(ctx, tenantID, ownerID, self)
}

func (s *Service) failSelf(ctx context.Context, tenantID uint64, ownerID, modelID, message string) {
	if err := s.saveSelfStatus(
		ctx, tenantID, ownerID, types.InsightSelfStatusFailed, message, modelID,
	); err != nil {
		logger.Warnf(ctx, "insight self: save failed status failed: %v", err)
	}
}

// builtinThemeList 返回内置主题（先确保种子已写入）。
func (s *Service) builtinThemeList(
	ctx context.Context, tenantID uint64, ownerID string,
) ([]*types.InsightTheme, error) {
	if err := s.seedBuiltinThemes(ctx, tenantID, ownerID); err != nil {
		return nil, err
	}
	themes, err := s.repo.ListThemes(ctx, tenantID, ownerID)
	if err != nil {
		return nil, err
	}
	out := make([]*types.InsightTheme, 0, len(themes))
	for _, theme := range themes {
		if theme.Builtin {
			out = append(out, theme)
		}
	}
	return out, nil
}

// buildSelfReportDigest 把一份主题报告压成自我洞悉追问可引用的摘要。
func buildSelfReportDigest(themeName string, report *types.InsightReport) types.InsightSelfReportDigest {
	digest := types.InsightSelfReportDigest{ThemeName: themeName}
	if report == nil {
		return digest
	}
	digest.Title = report.Title
	var out reportOutput
	if decodeJSONObject(report.ContentJSON.ToString(), &out) == nil {
		digest.CoverageNote = out.CoverageNote
		digest.Conclusion = out.Conclusion
	}
	return digest
}

// buildSelfVersionSummaries 把版本行转成列表摘要（最新在前，第一项标记为最新）。
func buildSelfVersionSummaries(rows []*types.InsightSelfVersion) []*types.InsightSelfVersionSummary {
	out := make([]*types.InsightSelfVersionSummary, 0, len(rows))
	for i, row := range rows {
		out = append(out, buildSelfVersionSummary(row, i == 0))
	}
	return out
}

// buildSelfVersionSummary 解析 meta_json 生成摘要；meta 损坏时仍返回基础字段。
func buildSelfVersionSummary(
	row *types.InsightSelfVersion, latest bool,
) *types.InsightSelfVersionSummary {
	meta := parseSelfVersionMeta(row.MetaJSON)
	return &types.InsightSelfVersionSummary{
		ID:            row.ID,
		VersionNo:     row.VersionNo,
		CreatedAt:     row.CreatedAt,
		ModelID:       row.ModelID,
		Reports:       meta.Reports,
		Docs:          meta.Docs,
		Themes:        nonNilThemeCounts(meta.Themes),
		GateCompleted: meta.GateCompleted,
		GateRequired:  meta.GateRequired,
		Evidenced:     meta.Evidenced,
		Total:         meta.Total,
		Layers:        nonNilLayerCoverage(meta.Layers),
		Portrait:      meta.Portrait,
		Delta:         meta.Delta,
		Changed:       meta.Changed,
		Baseline:      meta.Baseline,
		Latest:        latest,
	}
}

// parseSelfVersionMeta 解析 meta_json；损坏时返回零值而不是报错，避免列表不可用。
func parseSelfVersionMeta(raw types.JSON) types.InsightSelfVersionMeta {
	var meta types.InsightSelfVersionMeta
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &meta)
	}
	return meta
}

func nonNilThemeCounts(items []types.InsightSelfThemeCount) []types.InsightSelfThemeCount {
	if items == nil {
		return []types.InsightSelfThemeCount{}
	}
	return items
}

func nonNilLayerCoverage(items []types.InsightSelfLayerCoverage) []types.InsightSelfLayerCoverage {
	if items == nil {
		return []types.InsightSelfLayerCoverage{}
	}
	return items
}

func sumThemeReports(items []types.InsightSelfThemeCount) int {
	total := 0
	for _, item := range items {
		total += item.Reports
	}
	return total
}

// selfContentShape 只解析版本对比需要的字段（画像与各层维度状态）。
type selfContentShape struct {
	Portrait string `json:"portrait"`
	Layers   []struct {
		No   flexInt `json:"no"`
		Name string  `json:"name"`
		Dims []struct {
			Name   string `json:"name"`
			Status string `json:"status"`
		} `json:"dims"`
	} `json:"layers"`
}

// flexInt 容忍模型把层号写成数字字符串（如 "1"）。
type flexInt int

func (f *flexInt) UnmarshalJSON(data []byte) error {
	text := strings.Trim(strings.TrimSpace(string(data)), `"`)
	if text == "" || text == "null" {
		*f = 0
		return nil
	}
	if n, err := strconv.Atoi(text); err == nil {
		*f = flexInt(n)
	}
	return nil
}

// fillSelfMetaCoverage 从说明书正文统计维度覆盖与画像摘要，供卡片与详情直接使用。
func fillSelfMetaCoverage(meta *types.InsightSelfVersionMeta, content types.JSON) {
	shape := parseSelfContentShape(content)
	meta.Portrait = shape.Portrait
	layers := make([]types.InsightSelfLayerCoverage, 0, len(shape.Layers))
	totalEvidenced := 0
	totalDims := 0
	for layerIdx, layer := range shape.Layers {
		layerNo := int(layer.No)
		if layerNo == 0 {
			layerNo = layerIdx + 1
		}
		evidenced := 0
		for _, dim := range layer.Dims {
			if isSelfDimEvidenced(dim.Status) {
				evidenced++
			}
		}
		layers = append(layers, types.InsightSelfLayerCoverage{
			No:        layerNo,
			Name:      layer.Name,
			Evidenced: evidenced,
			Total:     len(layer.Dims),
		})
		totalEvidenced += evidenced
		totalDims += len(layer.Dims)
	}
	meta.Layers = layers
	meta.Evidenced = totalEvidenced
	meta.Total = totalDims
}

func parseSelfContentShape(content types.JSON) selfContentShape {
	var shape selfContentShape
	if len(content) > 0 {
		_ = json.Unmarshal(content, &shape)
	}
	return shape
}

// isSelfDimEvidenced 判断维度是否有证据：blank 与空状态都不计入覆盖。
func isSelfDimEvidenced(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "evidence", "partial", "inference":
		return true
	default:
		return false
	}
}

// buildSelfDelta 生成「较第 N 版」的变化摘要，并返回是否有变化。
func buildSelfDelta(
	prev *types.InsightSelfVersion, prevMeta types.InsightSelfVersionMeta,
	curContent types.JSON, curMeta types.InsightSelfVersionMeta,
) (string, bool) {
	prevShape := parseSelfContentShape(prev.ContentJSON)
	curShape := parseSelfContentShape(curContent)
	prevStatus := collectSelfDimStatus(prevShape)

	firstEvidence := make([]string, 0)
	disappeared := make([]string, 0)
	for layerIdx, layer := range curShape.Layers {
		layerNo := int(layer.No)
		if layerNo == 0 {
			layerNo = layerIdx + 1
		}
		for dimIdx, dim := range layer.Dims {
			key := selfDimKey(layerNo, dimIdx)
			nowOn := isSelfDimEvidenced(dim.Status)
			wasOn := isSelfDimEvidenced(prevStatus[key])
			if nowOn && !wasOn {
				firstEvidence = append(firstEvidence, fmt.Sprintf("L%d「%s」首次有证据", layerNo, dim.Name))
			}
			if !nowOn && wasOn {
				disappeared = append(disappeared, fmt.Sprintf("L%d「%s」变为空白", layerNo, dim.Name))
			}
		}
	}

	parts := make([]string, 0, 4)
	if len(firstEvidence) > 0 {
		part := strings.Join(firstEvidence[:minInt(len(firstEvidence), 3)], "、")
		if len(firstEvidence) > 3 {
			part += fmt.Sprintf(" 等 %d 项", len(firstEvidence))
		}
		parts = append(parts, part)
	}
	if len(disappeared) > 0 {
		part := strings.Join(disappeared[:minInt(len(disappeared), 2)], "、")
		parts = append(parts, part)
	}
	coverageDiff := curMeta.Evidenced - prevMeta.Evidenced
	switch {
	case coverageDiff > 0:
		parts = append(parts, fmt.Sprintf("维度覆盖 +%d（%d → %d）", coverageDiff, prevMeta.Evidenced, curMeta.Evidenced))
	case coverageDiff < 0:
		parts = append(parts, fmt.Sprintf("维度覆盖 %d（%d → %d）", coverageDiff, prevMeta.Evidenced, curMeta.Evidenced))
	default:
		parts = append(parts, fmt.Sprintf("维度覆盖持平（%d）", curMeta.Evidenced))
	}
	reportDiff := curMeta.Reports - prevMeta.Reports
	docDiff := curMeta.Docs - prevMeta.Docs
	switch {
	case reportDiff > 0 && docDiff > 0:
		parts = append(parts, fmt.Sprintf("新增 %d 份报告、%d 篇文档", reportDiff, docDiff))
	case reportDiff > 0:
		parts = append(parts, fmt.Sprintf("新增 %d 份报告", reportDiff))
	case docDiff > 0:
		parts = append(parts, fmt.Sprintf("新增 %d 篇文档", docDiff))
	case reportDiff == 0 && docDiff == 0:
		parts = append(parts, "无新增报告与文档")
	default:
		if reportDiff != 0 {
			parts = append(parts, fmt.Sprintf("报告数变化 %+d 份", reportDiff))
		}
		if docDiff != 0 {
			parts = append(parts, fmt.Sprintf("文档数变化 %+d 篇", docDiff))
		}
	}
	changed := len(firstEvidence) > 0 || len(disappeared) > 0 || coverageDiff != 0 ||
		reportDiff != 0 || docDiff != 0
	return fmt.Sprintf("较第 %d 版：%s", prev.VersionNo, strings.Join(parts, " · ")), changed
}

func selfDimKey(layerNo, dimIdx int) string {
	return strconv.Itoa(layerNo) + "-" + strconv.Itoa(dimIdx)
}

func collectSelfDimStatus(shape selfContentShape) map[string]string {
	out := make(map[string]string)
	for layerIdx, layer := range shape.Layers {
		layerNo := int(layer.No)
		if layerNo == 0 {
			layerNo = layerIdx + 1
		}
		for dimIdx, dim := range layer.Dims {
			out[selfDimKey(layerNo, dimIdx)] = dim.Status
		}
	}
	return out
}
