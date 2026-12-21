// 个性探索：按方向推荐「可能感兴趣的领域」，也推荐能补齐短板的方向。
//
// 输入只有三类摘要（主题洞察最新报告、自我洞悉、Myra 画像），不读工作库原文；
// 联网搜索只发送由模型提炼的中性检索词，并做敏感词过滤；不回写画像。
package insight

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"gorm.io/gorm"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// ProfileFact 是画像的一条可读条目（由容器侧适配器从画像服务读出，避免反向 import）。
type ProfileFact struct {
	Domain string
	Name   string
	Value  string
}

// ProfileReader 是画像读取的窄接口。
type ProfileReader interface {
	ReadProfileFacts(ctx context.Context, tenantID uint64, ownerID string) ([]ProfileFact, error)
}

// WithProfileReader 注入画像读取器；未注入时按 0 维降级。
func (s *Service) WithProfileReader(r ProfileReader) *Service {
	s.profileReader = r
	return s
}

// WithWebSearch 注入联网搜索能力；未注入时联网开关自动降级为「未联网」。
func (s *Service) WithWebSearch(
	svc interfaces.WebSearchService, providers interfaces.WebSearchProviderRepository,
) *Service {
	s.webSearch = svc
	s.webProviders = providers
	return s
}

// builtinExploreDirection 是内置方向的定义。
type builtinExploreDirection struct {
	name string
	desc string
}

// builtinExploreDirections 内置 8 个领域型方向，默认兴趣向。
var builtinExploreDirections = []builtinExploreDirection{
	{"音乐", "听什么、怎么听——从歌单、专辑到现场，找到属于你的声音入口。"},
	{"图书", "在已经感兴趣的议题上，找值得读完的那几本。"},
	{"电影", "从类型、导演到片单，按你的口味偏好挑片。"},
	{"剧集", "适合整段时间沉浸的长剧与短剧。"},
	{"播客", "通勤和做家务时能听的节目与单集。"},
	{"游戏", "从独立小品到策略大作，找适合你节奏的游戏。"},
	{"运动", "不设成绩目标的运动方式：散步、骑行、球类、力量。"},
	{"旅行", "短途周末与长线目的地，按体力与预算筛选。"},
}

// seedBuiltinExploreDirections 首次进入时幂等种入内置方向；用户删除后不再自动种回。
func (s *Service) seedBuiltinExploreDirections(ctx context.Context, tenantID uint64, ownerID string) error {
	count, err := s.repo.CountExploreDirectionsUnscoped(ctx, tenantID, ownerID)
	if err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	now := time.Now()
	for _, def := range builtinExploreDirections {
		dir := &types.InsightExploreDirection{
			ID:          uuid.New().String(),
			Name:        def.name,
			Description: def.desc,
			Intent:      types.InsightExploreIntentInterest,
			Source:      types.InsightExploreSourceBuiltin,
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		if err := s.repo.CreateExploreDirection(ctx, tenantID, ownerID, dir); err != nil {
			return err
		}
	}
	return nil
}

// exploreInputs 是一次探索可用的全部输入摘要。
type exploreInputs struct {
	Reports   []exploreThemeReport
	SelfReady bool
	SelfText  string
	Profile   []string
	Snapshot  types.InsightExploreSnapshot
	HasData   bool
}

// exploreThemeReport 是单个内置主题的最新报告摘要。
type exploreThemeReport struct {
	ThemeName string
	ReportID  string
	Text      string
}

// collectExploreInputs 读取三类摘要并计算快照指纹。
func (s *Service) collectExploreInputs(
	ctx context.Context, tenantID uint64, ownerID string,
) (*exploreInputs, error) {
	if err := s.seedBuiltinThemes(ctx, tenantID, ownerID); err != nil {
		return nil, err
	}
	themes, err := s.repo.ListThemes(ctx, tenantID, ownerID)
	if err != nil {
		return nil, err
	}
	inputs := &exploreInputs{Reports: []exploreThemeReport{}, Profile: []string{}}
	reportKey := make([]string, 0, len(themes))
	total := 0
	completed := 0
	for _, theme := range themes {
		if !theme.Builtin {
			continue
		}
		total++
		report, reportErr := s.repo.LatestReportByTheme(ctx, tenantID, ownerID, theme.ID)
		if reportErr != nil {
			if errors.Is(reportErr, gorm.ErrRecordNotFound) {
				continue
			}
			return nil, reportErr
		}
		completed++
		reportKey = append(reportKey, theme.ID+":"+report.ID)
		inputs.Reports = append(inputs.Reports, exploreThemeReport{
			ThemeName: theme.Name,
			ReportID:  report.ID,
			Text:      compactReportText(report.ContentJSON),
		})
	}

	// 自我洞悉
	selfKey := "none"
	if self, selfErr := s.repo.GetSelf(ctx, tenantID, ownerID); selfErr == nil && self != nil {
		inputs.SelfReady = self.Status == types.InsightSelfStatusReady && len(self.ContentJSON) > 0
		selfKey = self.Status + "@" + self.UpdatedAt.Format(time.RFC3339Nano)
		if inputs.SelfReady {
			inputs.SelfText = compactSelfText(self.ContentJSON)
		}
	} else if selfErr != nil && !errors.Is(selfErr, gorm.ErrRecordNotFound) {
		return nil, selfErr
	}

	// Myra 画像
	if s.profileReader != nil && ownerID != "" {
		facts, factErr := s.profileReader.ReadProfileFacts(ctx, tenantID, ownerID)
		if factErr == nil {
			for _, fact := range facts {
				value := strings.TrimSpace(fact.Value)
				if value == "" {
					continue
				}
				line := fmt.Sprintf("%s · %s：%s", fact.Domain, fact.Name, truncateRunes(value, 160))
				inputs.Profile = append(inputs.Profile, line)
				if len(inputs.Profile) >= 60 {
					break
				}
			}
		} else {
			logger.Warnf(ctx, "insight explore: read profile failed: %v", factErr)
		}
	}

	reportsFP := hashParts(reportKey)
	selfFP := hashParts([]string{selfKey})
	profileFP := hashParts(inputs.Profile)
	inputs.Snapshot = types.InsightExploreSnapshot{
		ReportsCompleted:   completed,
		ReportsTotal:       total,
		SelfReady:          inputs.SelfReady,
		SelfUpdatedAt:      selfKey,
		ProfileDims:        len(inputs.Profile),
		ReportsFingerprint: reportsFP,
		SelfFingerprint:    selfFP,
		ProfileFingerprint: profileFP,
		Fingerprint:        hashParts([]string{reportsFP, selfFP, profileFP}),
	}
	inputs.HasData = completed > 0 || inputs.SelfReady || len(inputs.Profile) > 0
	return inputs, nil
}

// completenessFrom 从输入摘要生成数据完整度。
func completenessFrom(inputs *exploreInputs) types.InsightExploreCompleteness {
	return types.InsightExploreCompleteness{
		ReportsCompleted: inputs.Snapshot.ReportsCompleted,
		ReportsTotal:     inputs.Snapshot.ReportsTotal,
		SelfReady:        inputs.Snapshot.SelfReady,
		ProfileDims:      inputs.Snapshot.ProfileDims,
		CanGenerate:      inputs.HasData,
	}
}

// hashParts 对字符串片段做短哈希（用于数据快照指纹）。
func hashParts(parts []string) string {
	sum := sha1.Sum([]byte(strings.Join(parts, "\n")))
	return hex.EncodeToString(sum[:])[:12]
}

// compactReportText 把报告正文压成摘要：覆盖说明 + 发现（标题/细节）+ 结论。
func compactReportText(raw types.JSON) string {
	if len(raw) == 0 {
		return ""
	}
	var doc struct {
		CoverageNote string `json:"coverage_note"`
		Findings     []struct {
			Title  string `json:"title"`
			Detail string `json:"detail"`
		} `json:"findings"`
		Conclusion string `json:"conclusion"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return truncateRunes(string(raw), 1500)
	}
	var b strings.Builder
	if note := strings.TrimSpace(doc.CoverageNote); note != "" {
		fmt.Fprintf(&b, "覆盖说明：%s\n", truncateRunes(note, 300))
	}
	for i, f := range doc.Findings {
		if i >= 8 {
			break
		}
		fmt.Fprintf(&b, "- %s：%s\n", truncateRunes(strings.TrimSpace(f.Title), 60), truncateRunes(strings.TrimSpace(f.Detail), 260))
	}
	if c := strings.TrimSpace(doc.Conclusion); c != "" {
		fmt.Fprintf(&b, "结论：%s\n", truncateRunes(c, 1000))
	}
	return strings.TrimSpace(b.String())
}

// compactSelfText 把自我洞悉说明书压成摘要：画像总述 + 速览 + 三元组 + 下一步 + 有证据的维度。
func compactSelfText(raw types.JSON) string {
	if len(raw) == 0 {
		return ""
	}
	var doc struct {
		Portrait string `json:"portrait"`
		Overview []struct {
			Title string `json:"title"`
			Text  string `json:"text"`
		} `json:"overview"`
		Layers []struct {
			Name string `json:"name"`
			Dims []struct {
				Name   string `json:"name"`
				Status string `json:"status"`
				Text   string `json:"text"`
			} `json:"dims"`
		} `json:"layers"`
		Cross []struct {
			Title string `json:"title"`
			Text  string `json:"text"`
		} `json:"cross"`
		Trios []struct {
			Trait     string `json:"trait"`
			Situation string `json:"situation"`
			Cost      string `json:"cost"`
		} `json:"trios"`
		Next []struct {
			Title string `json:"title"`
			Text  string `json:"text"`
		} `json:"next"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return truncateRunes(string(raw), 2000)
	}
	var b strings.Builder
	if p := strings.TrimSpace(doc.Portrait); p != "" {
		fmt.Fprintf(&b, "总述：%s\n", truncateRunes(p, 400))
	}
	for _, o := range doc.Overview {
		fmt.Fprintf(&b, "速览·%s：%s\n", strings.TrimSpace(o.Title), truncateRunes(strings.TrimSpace(o.Text), 160))
	}
	for _, layer := range doc.Layers {
		for _, d := range layer.Dims {
			if d.Status == "blank" {
				continue
			}
			fmt.Fprintf(&b, "%s·%s：%s\n", strings.TrimSpace(layer.Name), strings.TrimSpace(d.Name), truncateRunes(strings.TrimSpace(d.Text), 160))
		}
	}
	for _, c := range doc.Cross {
		fmt.Fprintf(&b, "贯穿视角·%s：%s\n", strings.TrimSpace(c.Title), truncateRunes(strings.TrimSpace(c.Text), 160))
	}
	for _, t := range doc.Trios {
		fmt.Fprintf(&b, "三元组：%s × %s × %s\n", truncateRunes(t.Trait, 40), truncateRunes(t.Situation, 60), truncateRunes(t.Cost, 60))
	}
	for _, n := range doc.Next {
		fmt.Fprintf(&b, "下一步·%s：%s\n", strings.TrimSpace(n.Title), truncateRunes(strings.TrimSpace(n.Text), 160))
	}
	return truncateRunes(strings.TrimSpace(b.String()), 4000)
}

// ListExploreOverview 返回数据完整度与方向列表（附带最新结果摘要与过期标记）。
func (s *Service) ListExploreOverview(ctx context.Context) (*types.InsightExploreOverview, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.seedBuiltinExploreDirections(ctx, tenantID, ownerID); err != nil {
		return nil, err
	}
	inputs, err := s.collectExploreInputs(ctx, tenantID, ownerID)
	if err != nil {
		return nil, err
	}
	dirs, err := s.repo.ListExploreDirections(ctx, tenantID, ownerID)
	if err != nil {
		return nil, err
	}
	views := make([]*types.InsightExploreDirectionView, 0, len(dirs))
	for _, dir := range dirs {
		view, viewErr := s.directionView(ctx, tenantID, ownerID, dir, inputs.Snapshot)
		if viewErr != nil {
			return nil, viewErr
		}
		views = append(views, view)
	}
	return &types.InsightExploreOverview{
		Completeness: completenessFrom(inputs),
		Directions:   views,
	}, nil
}

// directionView 给方向补上历史结果数与最新一份结果摘要。
func (s *Service) directionView(
	ctx context.Context, tenantID uint64, ownerID string,
	dir *types.InsightExploreDirection, current types.InsightExploreSnapshot,
) (*types.InsightExploreDirectionView, error) {
	results, err := s.repo.ListExploreResultsByDirection(ctx, tenantID, ownerID, dir.ID, 0)
	if err != nil {
		return nil, err
	}
	view := &types.InsightExploreDirectionView{
		InsightExploreDirection: *dir,
		ResultsCount:            len(results),
	}
	if len(results) > 0 {
		latest := toResultSummary(results[0], current)
		view.Latest = &latest
	}
	return view, nil
}

// CreateExploreDirection 新建自定义方向。
func (s *Service) CreateExploreDirection(
	ctx context.Context, req types.InsightExploreDirectionRequest,
) (*types.InsightExploreDirectionView, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.seedBuiltinExploreDirections(ctx, tenantID, ownerID); err != nil {
		return nil, err
	}
	name, desc, intent, err := validateExploreDirection(req)
	if err != nil {
		return nil, err
	}
	count, err := s.repo.CountExploreDirections(ctx, tenantID, ownerID)
	if err != nil {
		return nil, err
	}
	if count >= types.InsightExploreMaxDirections {
		return nil, apperrors.NewValidationError("too many explore directions")
	}
	if _, err := s.repo.FindExploreDirectionByName(ctx, tenantID, ownerID, name); err == nil {
		return nil, apperrors.NewValidationError("explore direction name already exists")
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	now := time.Now()
	dir := &types.InsightExploreDirection{
		ID:          uuid.New().String(),
		Name:        name,
		Description: desc,
		Intent:      intent,
		Source:      types.InsightExploreSourceCustom,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := s.repo.CreateExploreDirection(ctx, tenantID, ownerID, dir); err != nil {
		return nil, err
	}
	return &types.InsightExploreDirectionView{InsightExploreDirection: *dir}, nil
}

// UpdateExploreDirection 修改方向名称、说明与意图。
func (s *Service) UpdateExploreDirection(
	ctx context.Context, id string, req types.InsightExploreDirectionRequest,
) (*types.InsightExploreDirectionView, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return nil, err
	}
	dir, err := s.repo.GetExploreDirection(ctx, tenantID, ownerID, id)
	if err != nil {
		return nil, mapNotFound(err, "explore direction not found")
	}
	name, desc, intent, err := validateExploreDirection(req)
	if err != nil {
		return nil, err
	}
	if existing, findErr := s.repo.FindExploreDirectionByName(ctx, tenantID, ownerID, name); findErr == nil {
		if existing.ID != dir.ID {
			return nil, apperrors.NewValidationError("explore direction name already exists")
		}
	} else if !errors.Is(findErr, gorm.ErrRecordNotFound) {
		return nil, findErr
	}
	dir.Name = name
	dir.Description = desc
	dir.Intent = intent
	if err := s.repo.UpdateExploreDirection(ctx, tenantID, ownerID, dir); err != nil {
		return nil, err
	}
	return &types.InsightExploreDirectionView{InsightExploreDirection: *dir}, nil
}

// DeleteExploreDirection 删除方向并清掉它的历史结果。
func (s *Service) DeleteExploreDirection(ctx context.Context, id string) error {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return err
	}
	if _, err := s.repo.GetExploreDirection(ctx, tenantID, ownerID, id); err != nil {
		return mapNotFound(err, "explore direction not found")
	}
	if err := s.repo.DeleteExploreResultsByDirection(ctx, tenantID, ownerID, id); err != nil {
		return err
	}
	return s.repo.DeleteExploreDirection(ctx, tenantID, ownerID, id)
}

// RestoreBuiltinExploreDirections 恢复被删除的内置方向（已存在的跳过）。
func (s *Service) RestoreBuiltinExploreDirections(ctx context.Context) (*types.InsightExploreOverview, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.seedBuiltinExploreDirections(ctx, tenantID, ownerID); err != nil {
		return nil, err
	}
	for _, def := range builtinExploreDirections {
		existing, findErr := s.repo.FindUnscopedExploreDirection(ctx, tenantID, ownerID, def.name)
		if findErr == nil && existing != nil {
			if existing.DeletedAt.Valid {
				if err := s.repo.RestoreExploreDirection(ctx, tenantID, ownerID, existing.ID); err != nil {
					return nil, err
				}
			}
			continue
		}
		if findErr != nil && !errors.Is(findErr, gorm.ErrRecordNotFound) {
			return nil, findErr
		}
		// 从未存在过（例如历史数据）：新建一条。
		count, countErr := s.repo.CountExploreDirections(ctx, tenantID, ownerID)
		if countErr != nil {
			return nil, countErr
		}
		if count >= types.InsightExploreMaxDirections {
			continue
		}
		now := time.Now()
		dir := &types.InsightExploreDirection{
			ID:          uuid.New().String(),
			Name:        def.name,
			Description: def.desc,
			Intent:      types.InsightExploreIntentInterest,
			Source:      types.InsightExploreSourceBuiltin,
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		if err := s.repo.CreateExploreDirection(ctx, tenantID, ownerID, dir); err != nil {
			return nil, err
		}
	}
	return s.ListExploreOverview(ctx)
}

// validateExploreDirection 校验方向字段：名称必填 ≤20 字、说明 ≤200 字、意图三选一。
func validateExploreDirection(req types.InsightExploreDirectionRequest) (name, desc, intent string, err error) {
	name = strings.TrimSpace(req.Name)
	if name == "" {
		return "", "", "", apperrors.NewValidationError("explore direction name is required")
	}
	if utf8.RuneCountInString(name) > types.InsightExploreNameMaxRunes {
		return "", "", "", apperrors.NewValidationError("explore direction name is too long")
	}
	desc = strings.TrimSpace(req.Description)
	if utf8.RuneCountInString(desc) > types.InsightExploreDescMaxRunes {
		return "", "", "", apperrors.NewValidationError("explore direction description is too long")
	}
	intent = strings.TrimSpace(req.Intent)
	switch intent {
	case types.InsightExploreIntentInterest, types.InsightExploreIntentGrowth, types.InsightExploreIntentBoth:
	case "":
		intent = types.InsightExploreIntentInterest
	default:
		return "", "", "", apperrors.NewValidationError("invalid explore direction intent")
	}
	return name, desc, intent, nil
}

// ListExploreResults 列出某方向的历史结果（倒序，含过期标记）。
func (s *Service) ListExploreResults(
	ctx context.Context, directionID string,
) ([]*types.InsightExploreResultSummary, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := s.repo.GetExploreDirection(ctx, tenantID, ownerID, directionID); err != nil {
		return nil, mapNotFound(err, "explore direction not found")
	}
	inputs, err := s.collectExploreInputs(ctx, tenantID, ownerID)
	if err != nil {
		return nil, err
	}
	results, err := s.repo.ListExploreResultsByDirection(ctx, tenantID, ownerID, directionID, 0)
	if err != nil {
		return nil, err
	}
	out := make([]*types.InsightExploreResultSummary, 0, len(results))
	for _, result := range results {
		summary := toResultSummary(result, inputs.Snapshot)
		out = append(out, &summary)
	}
	return out, nil
}

// GenerateExplore 创建一次探索结果并异步执行；同一方向同时只允许一个生成中任务。
func (s *Service) GenerateExplore(
	ctx context.Context, directionID string, web bool,
) (*types.InsightExploreResultView, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return nil, err
	}
	dir, err := s.repo.GetExploreDirection(ctx, tenantID, ownerID, directionID)
	if err != nil {
		return nil, mapNotFound(err, "explore direction not found")
	}
	if _, err := s.chatModelFor(ctx); err != nil {
		return nil, err
	}
	inputs, err := s.collectExploreInputs(ctx, tenantID, ownerID)
	if err != nil {
		return nil, err
	}
	if !inputs.HasData {
		return nil, apperrors.NewValidationError("no insight data available for exploration yet")
	}
	// 同方向已有生成中任务：直接返回该任务，避免重复点击产生多份并行结果。
	if latest, listErr := s.repo.ListExploreResultsByDirection(ctx, tenantID, ownerID, directionID, 1); listErr == nil &&
		len(latest) > 0 && latest[0].Status == types.InsightExploreStatusGenerating {
		view := toResultView(latest[0], inputs.Snapshot)
		return &view, nil
	}
	rawSnapshot, err := json.Marshal(inputs.Snapshot)
	if err != nil {
		return nil, apperrors.NewValidationError("invalid explore snapshot")
	}
	now := time.Now()
	result := &types.InsightExploreResult{
		ID:           uuid.New().String(),
		DirectionID:  dir.ID,
		Status:       types.InsightExploreStatusGenerating,
		Stage:        types.InsightExploreStageQueries,
		Progress:     5,
		Web:          web,
		QueriesJSON:  types.JSON("[]"),
		SnapshotJSON: types.JSON(rawSnapshot),
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := s.repo.CreateExploreResult(ctx, tenantID, ownerID, result); err != nil {
		return nil, err
	}
	go s.executeExploreGeneration(tenantID, ownerID, dir.ID, result.ID, web)
	view := toResultView(result, inputs.Snapshot)
	return &view, nil
}

// GetExploreResult 读取一份探索结果（前端轮询用）。
func (s *Service) GetExploreResult(ctx context.Context, id string) (*types.InsightExploreResultView, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return nil, err
	}
	result, err := s.repo.GetExploreResult(ctx, tenantID, ownerID, id)
	if err != nil {
		return nil, mapNotFound(err, "explore result not found")
	}
	inputs, inputsErr := s.collectExploreInputs(ctx, tenantID, ownerID)
	current := types.InsightExploreSnapshot{}
	if inputsErr == nil && inputs != nil {
		current = inputs.Snapshot
	}
	view := toResultView(result, current)
	return &view, nil
}

// CancelExploreResult 取消生成中的结果；已结束的结果直接忽略。
func (s *Service) CancelExploreResult(ctx context.Context, id string) error {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return err
	}
	result, err := s.repo.GetExploreResult(ctx, tenantID, ownerID, id)
	if err != nil {
		return mapNotFound(err, "explore result not found")
	}
	if result.Status != types.InsightExploreStatusGenerating {
		return nil
	}
	finished := time.Now()
	return s.repo.UpdateExploreResultFields(ctx, tenantID, ownerID, id, map[string]interface{}{
		"status":      types.InsightExploreStatusCancelled,
		"error":       "已取消本次探索",
		"finished_at": finished,
	})
}

// DeleteExploreResult 删除一份历史结果。
func (s *Service) DeleteExploreResult(ctx context.Context, id string) error {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return err
	}
	if _, err := s.repo.GetExploreResult(ctx, tenantID, ownerID, id); err != nil {
		return mapNotFound(err, "explore result not found")
	}
	return s.repo.DeleteExploreResult(ctx, tenantID, ownerID, id)
}

// executeExploreGeneration 后台生成：提炼中性检索词 → 联网搜索（可选）→ 生成推荐。
func (s *Service) executeExploreGeneration(
	tenantID uint64, ownerID, directionID, resultID string, web bool,
) {
	ctx := types.WithExecutionTenant(context.Background(), tenantID)
	fail := func(message string) {
		finished := time.Now()
		if err := s.repo.UpdateExploreResultFields(ctx, tenantID, ownerID, resultID, map[string]interface{}{
			"status":      types.InsightExploreStatusFailed,
			"error":       message,
			"finished_at": finished,
		}); err != nil {
			logger.Warnf(ctx, "insight explore: mark failed error: %v", err)
		}
	}
	if s.exploreCancelled(ctx, tenantID, ownerID, resultID) {
		return
	}
	dir, err := s.repo.GetExploreDirection(ctx, tenantID, ownerID, directionID)
	if err != nil {
		fail("方向已不存在")
		return
	}
	inputs, err := s.collectExploreInputs(ctx, tenantID, ownerID)
	if err != nil {
		fail("读取洞察数据失败")
		return
	}
	model, err := s.chatModelFor(ctx)
	if err != nil {
		fail("没有可用的聊天模型")
		return
	}

	queries := []string{}
	searchResults := []*types.WebSearchResult{}
	if web {
		var qOut exploreQueryOutput
		if err := callChatJSON(ctx, model, buildExploreQueryMessages(dir, inputs), &qOut); err != nil {
			logger.Warnf(ctx, "insight explore: query refine failed: %v", err)
		}
		queries = s.sanitizeExploreQueries(ctx, tenantID, ownerID, qOut.Queries)
		rawQueries, _ := json.Marshal(queries)
		if err := s.repo.UpdateExploreResultFields(ctx, tenantID, ownerID, resultID, map[string]interface{}{
			"queries_json": types.JSON(rawQueries),
			"stage":        types.InsightExploreStageSearch,
			"progress":     30,
		}); err != nil {
			logger.Warnf(ctx, "insight explore: save queries failed: %v", err)
		}
		if len(queries) > 0 {
			found, ok := s.runExploreWebSearch(ctx, tenantID, queries)
			if ok && len(found) > 0 {
				searchResults = found
			} else {
				web = false
			}
		} else {
			web = false
		}
	}
	if s.exploreCancelled(ctx, tenantID, ownerID, resultID) {
		return
	}
	if err := s.repo.UpdateExploreResultFields(ctx, tenantID, ownerID, resultID, map[string]interface{}{
		"stage":    types.InsightExploreStageGenerate,
		"progress": 60,
		"web":      web,
	}); err != nil {
		logger.Warnf(ctx, "insight explore: update stage failed: %v", err)
	}

	var out types.InsightExploreContent
	if err := callChatJSON(ctx, model, buildExploreContentMessages(dir, inputs, searchResults, web), &out); err != nil {
		logger.Warnf(ctx, "insight explore: generate failed: %v", err)
		fail("推荐生成失败，请稍后重试")
		return
	}
	if strings.TrimSpace(out.Interpretation) == "" || len(out.Groups) == 0 {
		fail("模型返回的探索结果结构不完整")
		return
	}
	normalizeExploreContent(&out, dir.Intent, queries, buildExploreSourceIndex(searchResults))
	rawContent, err := json.Marshal(out)
	if err != nil {
		fail("结果序列化失败")
		return
	}
	rawQueries, err := json.Marshal(out.Queries)
	if err != nil {
		rawQueries = []byte("[]")
	}
	finished := time.Now()
	if err := s.repo.UpdateExploreResultFields(ctx, tenantID, ownerID, resultID, map[string]interface{}{
		"status":       types.InsightExploreStatusReady,
		"stage":        types.InsightExploreStageDone,
		"progress":     100,
		"web":          web,
		"queries_json": types.JSON(rawQueries),
		"content_json": types.JSON(rawContent),
		"error":        "",
		"model_id":     model.GetModelID(),
		"finished_at":  finished,
	}); err != nil {
		logger.Warnf(ctx, "insight explore: save result failed: %v", err)
	}
}

// exploreCancelled 在写库前确认结果未被取消/删除。
func (s *Service) exploreCancelled(ctx context.Context, tenantID uint64, ownerID, resultID string) bool {
	result, err := s.repo.GetExploreResult(ctx, tenantID, ownerID, resultID)
	if err != nil {
		return true
	}
	return result.Status == types.InsightExploreStatusCancelled
}

// sanitizeExploreQueries 过滤检索词：去空、去重、限长、剔除含敏感词（姓名/组织/项目）的检索词。
func (s *Service) sanitizeExploreQueries(
	ctx context.Context, tenantID uint64, ownerID string, raw []string,
) []string {
	privacy, err := s.repo.GetPrivacy(ctx, tenantID, ownerID)
	if err != nil || privacy == nil {
		privacy = &types.InsightPrivacy{}
	}
	terms := make([]string, 0, len(privacy.Persons)+len(privacy.Organizations)+len(privacy.Projects))
	for _, list := range [][]string{privacy.Persons, privacy.Organizations, privacy.Projects} {
		for _, term := range list {
			if t := strings.ToLower(strings.TrimSpace(term)); t != "" {
				terms = append(terms, t)
			}
		}
	}
	seen := map[string]struct{}{}
	out := make([]string, 0, types.InsightExploreMaxQueries)
	for _, q := range raw {
		query := strings.TrimSpace(q)
		if query == "" {
			continue
		}
		query = truncateRunes(query, types.InsightExploreQueryMaxRunes)
		lower := strings.ToLower(query)
		blocked := false
		for _, term := range terms {
			if strings.Contains(lower, term) {
				blocked = true
				break
			}
		}
		if blocked {
			continue
		}
		if _, ok := seen[lower]; ok {
			continue
		}
		seen[lower] = struct{}{}
		out = append(out, query)
		if len(out) >= types.InsightExploreMaxQueries {
			break
		}
	}
	return out
}

// runExploreWebSearch 用租户默认搜索 provider 执行检索；未配置/失败返回 false 由调用方降级。
func (s *Service) runExploreWebSearch(
	ctx context.Context, tenantID uint64, queries []string,
) ([]*types.WebSearchResult, bool) {
	if s.webSearch == nil || s.webProviders == nil {
		return nil, false
	}
	provider, err := s.webProviders.GetDefault(ctx, tenantID)
	if err != nil || provider == nil {
		return nil, false
	}
	client, err := s.webSearch.Resolve(ctx, provider.ID)
	if err != nil || client == nil {
		return nil, false
	}
	seen := map[string]struct{}{}
	all := make([]*types.WebSearchResult, 0, types.InsightExploreMaxSearchResults)
	for _, query := range queries {
		results, searchErr := client.Search(ctx, types.WebSearchRequest{
			Query: query, MaxResults: types.InsightExploreSearchPerQuery, IncludeDate: true,
		})
		if searchErr != nil {
			logger.Warnf(ctx, "insight explore: web search failed for %q: %v", query, searchErr)
			continue
		}
		for _, r := range results {
			if r == nil || strings.TrimSpace(r.Title) == "" {
				continue
			}
			key := strings.TrimSpace(r.URL)
			if key == "" {
				key = strings.TrimSpace(r.Title)
			}
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			all = append(all, r)
			if len(all) >= types.InsightExploreMaxSearchResults {
				return all, true
			}
		}
	}
	if len(all) == 0 {
		return nil, false
	}
	return all, true
}

// exploreSourceRef 是搜索结果里可用于来源校验的条目。
type exploreSourceRef struct {
	URL   string
	Title string
}

// buildExploreSourceIndex 把搜索结果整理成「归一化链接 → 来源」的索引。
// 模型给出的来源必须命中这里才会保留，避免编造链接；检索日期由服务端统一写入。
func buildExploreSourceIndex(results []*types.WebSearchResult) map[string]exploreSourceRef {
	index := make(map[string]exploreSourceRef, len(results))
	for _, r := range results {
		if r == nil {
			continue
		}
		raw := strings.TrimSpace(r.URL)
		if raw == "" {
			continue
		}
		index[normalizeSourceURL(raw)] = exploreSourceRef{URL: raw, Title: strings.TrimSpace(r.Title)}
	}
	return index
}

// normalizeSourceURL 只用于来源比对：忽略协议、www 前缀、大小写与末尾斜杠。
func normalizeSourceURL(raw string) string {
	value := strings.ToLower(strings.TrimSpace(raw))
	value = strings.TrimPrefix(value, "https://")
	value = strings.TrimPrefix(value, "http://")
	value = strings.TrimPrefix(value, "www.")
	return strings.TrimRight(value, "/")
}

// normalizeExploreContent 补齐空数组、按意图校准分组并统计推荐条数。
// sources 是本次搜索结果索引：来源必须命中才保留，检索日期统一写服务端当天。
func normalizeExploreContent(
	content *types.InsightExploreContent, intent string, queries []string,
	sources map[string]exploreSourceRef,
) {
	if content.Refs == nil {
		content.Refs = []types.InsightExploreRef{}
	}
	if content.Tips == nil {
		content.Tips = []string{}
	}
	if content.Warnings == nil {
		content.Warnings = []string{}
	}
	if content.Resistance == nil {
		content.Resistance = []string{}
	}
	if len(queries) > 0 {
		content.Queries = queries
	}
	if content.Queries == nil {
		content.Queries = []string{}
	}
	count := 0
	today := time.Now().Format("2006-01-02")
	groups := make([]types.InsightExploreGroup, 0, len(content.Groups))
	for _, group := range content.Groups {
		if len(group.Items) == 0 {
			continue
		}
		// 来源只接受本次搜索结果里的真实链接；检索日期一律用服务端当天（模型自填的日期不可信）。
		for i := range group.Items {
			src := group.Items[i].Source
			if src == nil {
				continue
			}
			matched, ok := sources[normalizeSourceURL(src.URL)]
			if !ok {
				group.Items[i].Source = nil
				continue
			}
			src.URL = matched.URL
			if strings.TrimSpace(src.Title) == "" {
				src.Title = matched.Title
			}
			src.Date = today
			if parsed, err := url.Parse(matched.URL); err == nil {
				src.Domain = strings.TrimPrefix(parsed.Hostname(), "www.")
			}
		}
		switch group.Key {
		case "growth", "interest":
		default:
			group.Key = types.InsightExploreIntentInterest
		}
		if group.Title == "" {
			if group.Key == "growth" {
				group.Title = "成长挑战"
			} else {
				group.Title = "推荐条目"
			}
		}
		count += len(group.Items)
		groups = append(groups, group)
	}
	if len(groups) == 0 {
		// 兜底：模型没按 groups 输出时把内容放回兴趣组，避免结果页空白。
		groups = append(groups, types.InsightExploreGroup{
			Key: types.InsightExploreIntentInterest, Title: "推荐条目", Items: []types.InsightExploreItem{},
		})
	}
	if intent != types.InsightExploreIntentBoth && len(groups) > 1 {
		// 单一意图只保留对应分组，避免模型多输出另一类。
		kept := make([]types.InsightExploreGroup, 0, 1)
		for _, g := range groups {
			if g.Key == intent {
				kept = append(kept, g)
			}
		}
		if len(kept) == 0 {
			kept = groups[:1]
		}
		groups = kept
	}
	content.Groups = groups
	content.Count = count
}

// SuggestExploreDirections 根据三类摘要推荐候选方向（不落库，需用户采纳）。
func (s *Service) SuggestExploreDirections(
	ctx context.Context, scope string,
) (*types.InsightExploreSuggestResponse, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.seedBuiltinExploreDirections(ctx, tenantID, ownerID); err != nil {
		return nil, err
	}
	scope = strings.TrimSpace(scope)
	switch scope {
	case types.InsightExploreIntentInterest, types.InsightExploreIntentGrowth, types.InsightExploreIntentBoth:
	case "":
		scope = types.InsightExploreIntentBoth
	default:
		return nil, apperrors.NewValidationError("invalid suggest scope")
	}
	model, err := s.chatModelFor(ctx)
	if err != nil {
		return nil, err
	}
	inputs, err := s.collectExploreInputs(ctx, tenantID, ownerID)
	if err != nil {
		return nil, err
	}
	if !inputs.HasData {
		return nil, apperrors.NewValidationError("no insight data available for exploration yet")
	}
	existing, err := s.repo.ListExploreDirections(ctx, tenantID, ownerID)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(existing))
	for _, d := range existing {
		names = append(names, d.Name)
	}
	var out exploreSuggestOutput
	if err := callChatJSON(ctx, model, buildExploreSuggestMessages(scope, inputs, names), &out); err != nil {
		logger.Warnf(ctx, "insight explore: suggest failed: %v", err)
		return nil, apperrors.NewInternalServerError("AI 推荐方向生成失败")
	}
	existingSet := map[string]struct{}{}
	for _, n := range names {
		existingSet[strings.ToLower(strings.TrimSpace(n))] = struct{}{}
	}
	seen := map[string]struct{}{}
	candidates := make([]types.InsightExploreCandidate, 0, len(out.Candidates))
	interestCount, growthCount := 0, 0
	for _, c := range out.Candidates {
		name := strings.TrimSpace(c.Name)
		if name == "" || utf8.RuneCountInString(name) > types.InsightExploreNameMaxRunes {
			continue
		}
		lower := strings.ToLower(name)
		if _, ok := existingSet[lower]; ok {
			continue
		}
		if _, ok := seen[lower]; ok {
			continue
		}
		intent := strings.TrimSpace(c.Intent)
		if scope == types.InsightExploreIntentInterest || scope == types.InsightExploreIntentGrowth {
			intent = scope
		} else if intent != types.InsightExploreIntentGrowth {
			intent = types.InsightExploreIntentInterest
		}
		if intent == types.InsightExploreIntentGrowth {
			if growthCount >= types.InsightExploreSuggestBothGrowth {
				continue
			}
			growthCount++
		} else {
			if interestCount >= types.InsightExploreSuggestBothInterest {
				continue
			}
			interestCount++
		}
		refs := make([]string, 0, 3)
		for _, ref := range c.Refs {
			if r := strings.TrimSpace(ref); r != "" && len(refs) < 3 {
				refs = append(refs, truncateRunes(r, 60))
			}
		}
		seen[lower] = struct{}{}
		candidates = append(candidates, types.InsightExploreCandidate{
			Name:        name,
			Intent:      intent,
			Description: truncateRunes(strings.TrimSpace(c.Description), 80),
			Reason:      truncateRunes(strings.TrimSpace(c.Reason), 200),
			Refs:        refs,
		})
	}
	if len(candidates) == 0 {
		return nil, apperrors.NewValidationError("模型未返回可用的候选方向，请稍后重试")
	}
	return &types.InsightExploreSuggestResponse{Candidates: candidates}, nil
}

// toResultSummary 把结果行转成摘要，并按当前快照计算过期标记。
func toResultSummary(result *types.InsightExploreResult, current types.InsightExploreSnapshot) types.InsightExploreResultSummary {
	summary := types.InsightExploreResultSummary{
		ID:          result.ID,
		DirectionID: result.DirectionID,
		Status:      result.Status,
		Stage:       result.Stage,
		Progress:    result.Progress,
		Web:         result.Web,
		Error:       result.Error,
		Queries:     []string{},
		CreatedAt:   result.CreatedAt,
		FinishedAt:  result.FinishedAt,
	}
	if len(result.QueriesJSON) > 0 {
		_ = json.Unmarshal(result.QueriesJSON, &summary.Queries)
	}
	if len(result.ContentJSON) > 0 {
		var content struct {
			Count   int      `json:"count"`
			Queries []string `json:"queries"`
		}
		if err := json.Unmarshal(result.ContentJSON, &content); err == nil {
			summary.Count = content.Count
			if len(content.Queries) > 0 && len(summary.Queries) == 0 {
				summary.Queries = content.Queries
			}
		}
	}
	if summary.Queries == nil {
		summary.Queries = []string{}
	}
	if result.Status == types.InsightExploreStatusReady && len(result.SnapshotJSON) > 0 && current.Fingerprint != "" {
		var snap types.InsightExploreSnapshot
		if err := json.Unmarshal(result.SnapshotJSON, &snap); err == nil {
			reasons := make([]string, 0, 3)
			if snap.ReportsFingerprint != current.ReportsFingerprint {
				reasons = append(reasons, "主题洞察有新报告")
			}
			if snap.SelfFingerprint != current.SelfFingerprint {
				reasons = append(reasons, "自我洞悉已更新")
			}
			if snap.ProfileFingerprint != current.ProfileFingerprint {
				reasons = append(reasons, "Myra 画像有更新")
			}
			if len(reasons) > 0 {
				summary.Stale = true
				summary.StaleReason = strings.Join(reasons, "、")
			}
		}
	}
	return summary
}

// toResultView 把结果行转成详情视图。
func toResultView(result *types.InsightExploreResult, current types.InsightExploreSnapshot) types.InsightExploreResultView {
	view := types.InsightExploreResultView{
		InsightExploreResultSummary: toResultSummary(result, current),
	}
	if len(result.ContentJSON) > 0 {
		var content types.InsightExploreContent
		if err := json.Unmarshal(result.ContentJSON, &content); err == nil {
			view.Content = &content
		}
	}
	if len(result.SnapshotJSON) > 0 {
		var snap types.InsightExploreSnapshot
		if err := json.Unmarshal(result.SnapshotJSON, &snap); err == nil {
			view.Snapshot = &snap
		}
	}
	return view
}
