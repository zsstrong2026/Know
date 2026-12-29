// 「我的改变」：对比多个历史版本的自我说明书，生成一份个人变化分析报告。
// 每人只保留最新一份分析（重新分析覆盖上一份及追问记录）；解锁门槛为保留版本数 ≥ 3。
package insight

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
)

// changeContent 是落库的变化分析正文：模型输出 + 服务端计算的结构化矩阵。
type changeContent struct {
	Summary   string               `json:"summary"`
	Timeline  []changeTimelineItem `json:"timeline"`
	Themes    []changeThemeItem    `json:"themes"`
	Loosening []changeNoteItem     `json:"loosening"`
	Stable    []changeNoteItem     `json:"stable"`
	Origins   []string             `json:"origins"`
	Next      []changeNoteItem     `json:"next"`
	Structure changeStructure      `json:"structure"`
}

// changeStructure 是逐维度变化矩阵与计数，由服务端根据所选版本确定（不交给模型）。
type changeStructure struct {
	Versions       []changeVersionRef  `json:"versions"`
	Layers         []changeMatrixLayer `json:"layers"`
	NewCount       int                 `json:"new_count"`
	LooseningCount int                 `json:"loosening_count"`
	SteadyCount    int                 `json:"steady_count"`
	TotalDims      int                 `json:"total_dims"`
}

// changeVersionRef 是本次分析引用的单个版本元信息。
type changeVersionRef struct {
	VersionNo int       `json:"version_no"`
	CreatedAt time.Time `json:"created_at"`
	ModelID   string    `json:"model_id"`
	Evidenced int       `json:"evidenced"`
	Total     int       `json:"total"`
	Docs      int       `json:"docs"`
	Reports   int       `json:"reports"`
}

// changeMatrixLayer 是某一层的逐版本覆盖与维度变化。
type changeMatrixLayer struct {
	No            int               `json:"no"`
	Name          string            `json:"name"`
	EvidencedFrom int               `json:"evidenced_from"`
	EvidencedTo   int               `json:"evidenced_to"`
	Total         int               `json:"total"`
	Dims          []changeMatrixDim `json:"dims"`
}

// changeMatrixDim 是单个维度在各版本中的证据状态与变化判断。
type changeMatrixDim struct {
	Name       string   `json:"name"`
	Cells      []string `json:"cells"`       // ok | part | blank
	Change     string   `json:"change"`      // 稳定 / 首次出现 · 第 N 版 / 消失 / 仍空白 / 有变化
	ChangeKind string   `json:"change_kind"` // same | new | gone | blank | changed
}

// GetSelfChange 返回最新一份「我的改变」分析；从未分析过时返回 idle 空状态。
func (s *Service) GetSelfChange(ctx context.Context) (*types.InsightSelfChangeView, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return nil, err
	}
	view := &types.InsightSelfChangeView{
		Status:      types.InsightSelfStatusIdle,
		VersionNos:  []int{},
		Versions:    []*types.InsightSelfVersionSummary{},
		MinVersions: types.InsightSelfChangeMinVersions,
	}
	change, err := s.repo.GetSelfChange(ctx, tenantID, ownerID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return view, nil
		}
		return nil, err
	}
	if change.Status != "" {
		view.Status = change.Status
	}
	view.Content = change.ContentJSON
	view.ModelID = change.ModelID
	view.Error = change.Error
	view.VersionNos = decodeVersionNos(change.VersionsJSON)
	if view.VersionNos == nil {
		view.VersionNos = []int{}
	}
	if !change.CreatedAt.IsZero() {
		created := change.CreatedAt
		view.CreatedAt = &created
	}
	if !change.UpdatedAt.IsZero() {
		updated := change.UpdatedAt
		view.UpdatedAt = &updated
	}
	rows, err := s.repo.ListSelfVersions(ctx, tenantID, ownerID)
	if err != nil {
		return nil, err
	}
	byNo := make(map[int]*types.InsightSelfVersionSummary, len(rows))
	for i, row := range rows {
		byNo[row.VersionNo] = buildSelfVersionSummary(row, i == 0)
	}
	for _, no := range view.VersionNos {
		if summary, ok := byNo[no]; ok {
			view.Versions = append(view.Versions, summary)
		}
	}
	return view, nil
}

// GenerateSelfChange 校验版本数量后异步生成「我的改变」分析；覆盖上一份报告与追问记录。
func (s *Service) GenerateSelfChange(ctx context.Context, req types.GenerateInsightSelfChangeRequest) error {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return err
	}
	ids := dedupeStrings(req.VersionIDs)
	if len(ids) < types.InsightSelfChangeMinVersions {
		return apperrors.NewValidationError("at least 3 self insight versions are required").
			WithDetails(map[string]interface{}{"required": types.InsightSelfChangeMinVersions})
	}
	existing, err := s.repo.GetSelfChange(ctx, tenantID, ownerID)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	if existing != nil && existing.Status == types.InsightSelfStatusGenerating &&
		time.Since(existing.UpdatedAt) < 10*time.Minute {
		return apperrors.NewValidationError("change analysis is generating")
	}
	if _, err := s.chatModelFor(ctx); err != nil {
		return err
	}
	inputs := make([]changeVersionInput, 0, len(ids))
	for _, id := range ids {
		row, loadErr := s.repo.GetSelfVersion(ctx, tenantID, ownerID, id)
		if loadErr != nil {
			if errors.Is(loadErr, gorm.ErrRecordNotFound) {
				return apperrors.NewValidationError("selected self insight version not found")
			}
			return loadErr
		}
		inputs = append(inputs, changeVersionInputFromRow(row))
	}
	sort.Slice(inputs, func(i, j int) bool { return inputs[i].VersionNo < inputs[j].VersionNo })
	if len(inputs) < types.InsightSelfChangeMinVersions {
		return apperrors.NewValidationError("at least 3 self insight versions are required")
	}
	nos := make([]int, 0, len(inputs))
	for _, input := range inputs {
		nos = append(nos, input.VersionNo)
	}
	rawNos, err := json.Marshal(nos)
	if err != nil {
		return err
	}
	now := time.Now()
	change := existing
	if change == nil {
		change = &types.InsightSelfChange{ID: uuid.New().String(), CreatedAt: now}
	}
	if change.ID == "" {
		change.ID = uuid.New().String()
	}
	change.Status = types.InsightSelfStatusGenerating
	change.ContentJSON = nil
	change.ModelID = ""
	change.VersionsJSON = types.JSON(rawNos)
	change.Error = ""
	change.UpdatedAt = now
	if err := s.repo.SaveSelfChange(ctx, tenantID, ownerID, change); err != nil {
		return err
	}
	// 重新分析覆盖上一份报告，旧追问基于旧结论，一并清空。
	if delErr := s.repo.DeleteSelfChangeMessages(ctx, tenantID, ownerID); delErr != nil {
		logger.Warnf(ctx, "insight change: clear previous messages failed: %v", delErr)
	}
	go s.executeSelfChangeGeneration(tenantID, ownerID, inputs, nos)
	return nil
}

// executeSelfChangeGeneration 在后台调用模型生成变化分析，并保存为最新一份。
func (s *Service) executeSelfChangeGeneration(
	tenantID uint64, ownerID string, inputs []changeVersionInput, nos []int,
) {
	ctx := types.WithExecutionTenant(context.Background(), tenantID)
	model, err := s.chatModelFor(ctx)
	if err != nil {
		s.failSelfChange(ctx, tenantID, ownerID, "", "没有可用的聊天模型")
		return
	}
	var out changeOutput
	if err := callChatJSONBudget(
		ctx, model, buildSelfChangeMessages(inputs), changeCompletionBudget, &out,
	); err != nil {
		logger.Warnf(ctx, "insight change: generate failed: %v", err)
		s.failSelfChange(ctx, tenantID, ownerID, model.GetModelID(), "个人变化分析生成失败")
		return
	}
	if strings.TrimSpace(out.Summary) == "" || len(out.Themes) == 0 {
		s.failSelfChange(ctx, tenantID, ownerID, model.GetModelID(), "模型返回的变化分析结构不完整")
		return
	}
	structure := computeChangeStructure(inputs)
	content := changeContent{
		Summary:   strings.TrimSpace(out.Summary),
		Timeline:  normalizeChangeTimeline(out.Timeline, structure),
		Themes:    normalizeChangeThemes(out.Themes),
		Loosening: normalizeChangeNotes(out.Loosening),
		Stable:    normalizeChangeNotes(out.Stable),
		Origins:   normalizeChangeStrings(out.Origins),
		Next:      normalizeChangeNotes(out.Next),
		Structure: structure,
	}
	raw, err := json.Marshal(content)
	if err != nil {
		s.failSelfChange(ctx, tenantID, ownerID, model.GetModelID(), "内容序列化失败")
		return
	}
	rawNos, err := json.Marshal(nos)
	if err != nil {
		s.failSelfChange(ctx, tenantID, ownerID, model.GetModelID(), "内容序列化失败")
		return
	}
	change, err := s.repo.GetSelfChange(ctx, tenantID, ownerID)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		s.failSelfChange(ctx, tenantID, ownerID, model.GetModelID(), "保存个人变化分析失败")
		return
	}
	now := time.Now()
	if change == nil {
		change = &types.InsightSelfChange{ID: uuid.New().String(), CreatedAt: now}
	}
	if change.ID == "" {
		change.ID = uuid.New().String()
	}
	change.Status = types.InsightSelfStatusReady
	change.ContentJSON = types.JSON(raw)
	change.ModelID = model.GetModelID()
	change.VersionsJSON = types.JSON(rawNos)
	change.Error = ""
	// created_at 代表最新一份分析生成完成的时间（重新分析会覆盖它）。
	change.CreatedAt = now
	change.UpdatedAt = now
	if err := s.repo.SaveSelfChange(ctx, tenantID, ownerID, change); err != nil {
		logger.Warnf(ctx, "insight change: save content failed: %v", err)
		s.failSelfChange(ctx, tenantID, ownerID, model.GetModelID(), "保存个人变化分析失败")
	}
}

// failSelfChange 把分析状态置为失败；保留本次选择的版本号，便于重试时参考。
func (s *Service) failSelfChange(ctx context.Context, tenantID uint64, ownerID, modelID, message string) {
	change, err := s.repo.GetSelfChange(ctx, tenantID, ownerID)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		logger.Warnf(ctx, "insight change: load state failed: %v", err)
		return
	}
	now := time.Now()
	if change == nil {
		change = &types.InsightSelfChange{ID: uuid.New().String(), CreatedAt: now}
	}
	if change.ID == "" {
		change.ID = uuid.New().String()
	}
	change.Status = types.InsightSelfStatusFailed
	change.ContentJSON = nil
	change.ModelID = modelID
	change.Error = message
	change.UpdatedAt = now
	if err := s.repo.SaveSelfChange(ctx, tenantID, ownerID, change); err != nil {
		logger.Warnf(ctx, "insight change: save failed status failed: %v", err)
	}
}

// computeChangeStructure 按所选版本计算逐维度证据矩阵、变化判断与三类计数。
func computeChangeStructure(inputs []changeVersionInput) changeStructure {
	structure := changeStructure{
		Versions: make([]changeVersionRef, 0, len(inputs)),
		Layers:   []changeMatrixLayer{},
	}
	shapes := make([]selfContentShape, 0, len(inputs))
	statusMaps := make([]map[string]string, 0, len(inputs))
	for _, input := range inputs {
		shape := parseSelfContentShape(input.Content)
		shapes = append(shapes, shape)
		statusMaps = append(statusMaps, collectSelfDimStatus(shape))
		evidenced, total := countShapeCoverage(shape)
		structure.Versions = append(structure.Versions, changeVersionRef{
			VersionNo: input.VersionNo,
			CreatedAt: input.CreatedAt,
			ModelID:   input.ModelID,
			Evidenced: evidenced,
			Total:     total,
			Docs:      input.Docs,
			Reports:   input.Reports,
		})
	}
	if len(inputs) == 0 {
		return structure
	}
	// 以最新一版的层级结构为基准；缺失时回退到维度最多的一版。
	canonical := shapes[len(shapes)-1]
	if len(canonical.Layers) == 0 {
		for _, shape := range shapes {
			if len(shape.Layers) > len(canonical.Layers) {
				canonical = shape
			}
		}
	}
	lastIdx := len(inputs) - 1
	for layerIdx, layer := range canonical.Layers {
		layerNo := int(layer.No)
		if layerNo == 0 {
			layerNo = layerIdx + 1
		}
		matrixLayer := changeMatrixLayer{
			No:    layerNo,
			Name:  layer.Name,
			Total: len(layer.Dims),
			Dims:  make([]changeMatrixDim, 0, len(layer.Dims)),
		}
		for dimIdx, dim := range layer.Dims {
			key := selfDimKey(layerNo, dimIdx)
			cells := make([]string, 0, len(inputs))
			flags := make([]bool, 0, len(inputs))
			for vi := range inputs {
				status := statusMaps[vi][key]
				on := isSelfDimEvidenced(status)
				flags = append(flags, on)
				switch {
				case !on:
					cells = append(cells, "blank")
				case strings.ToLower(strings.TrimSpace(status)) == "evidence":
					cells = append(cells, "ok")
				default:
					cells = append(cells, "part")
				}
			}
			change, kind := classifyDimChange(flags, inputs)
			if kind == "new" {
				structure.NewCount++
			}
			allOn := true
			for _, flag := range flags {
				if !flag {
					allOn = false
					break
				}
			}
			if allOn {
				if cells[lastIdx] == "ok" {
					structure.SteadyCount++
				} else {
					structure.LooseningCount++
				}
			}
			if flags[0] {
				matrixLayer.EvidencedFrom++
			}
			if flags[lastIdx] {
				matrixLayer.EvidencedTo++
			}
			matrixLayer.Dims = append(matrixLayer.Dims, changeMatrixDim{
				Name:       dim.Name,
				Cells:      cells,
				Change:     change,
				ChangeKind: kind,
			})
		}
		structure.TotalDims += len(layer.Dims)
		structure.Layers = append(structure.Layers, matrixLayer)
	}
	return structure
}

// classifyDimChange 与原型保持同一口径：稳定 / 首次出现 / 消失 / 仍空白 / 有变化。
func classifyDimChange(flags []bool, inputs []changeVersionInput) (string, string) {
	if len(flags) == 0 {
		return "仍空白", "blank"
	}
	allOn := true
	anyOn := false
	for _, flag := range flags {
		if flag {
			anyOn = true
		} else {
			allOn = false
		}
	}
	switch {
	case allOn:
		return "稳定", "same"
	case !flags[0] && flags[len(flags)-1]:
		for i, flag := range flags {
			if flag {
				return fmt.Sprintf("首次出现 · 第 %d 版", inputs[i].VersionNo), "new"
			}
		}
		return "有变化", "changed"
	case flags[0] && !flags[len(flags)-1]:
		return "消失", "gone"
	case !anyOn:
		return "仍空白", "blank"
	default:
		return "有变化", "changed"
	}
}

func countShapeCoverage(shape selfContentShape) (int, int) {
	evidenced := 0
	total := 0
	for _, layer := range shape.Layers {
		for _, dim := range layer.Dims {
			total++
			if isSelfDimEvidenced(dim.Status) {
				evidenced++
			}
		}
	}
	return evidenced, total
}

// normalizeChangeTimeline 保证时间线覆盖每一个所选版本；模型缺失的版本用默认阶段补齐。
func normalizeChangeTimeline(
	items []changeTimelineItem, structure changeStructure,
) []changeTimelineItem {
	byNo := make(map[int]changeTimelineItem, len(items))
	for _, item := range items {
		if item.VersionNo <= 0 {
			continue
		}
		item.Stage = strings.TrimSpace(item.Stage)
		item.Note = strings.TrimSpace(item.Note)
		byNo[item.VersionNo] = item
	}
	out := make([]changeTimelineItem, 0, len(structure.Versions))
	for _, version := range structure.Versions {
		item, ok := byNo[version.VersionNo]
		if !ok || item.Stage == "" {
			item = changeTimelineItem{
				VersionNo: version.VersionNo,
				Stage:     fmt.Sprintf("第 %d 版", version.VersionNo),
				Note:      fmt.Sprintf("维度覆盖 %d / %d", version.Evidenced, version.Total),
			}
		}
		if item.Note == "" {
			item.Note = fmt.Sprintf("维度覆盖 %d / %d", version.Evidenced, version.Total)
		}
		out = append(out, item)
	}
	return out
}

func normalizeChangeThemes(items []changeThemeItem) []changeThemeItem {
	out := make([]changeThemeItem, 0, len(items))
	for _, item := range items {
		item.Title = strings.TrimSpace(item.Title)
		item.Tag = strings.TrimSpace(item.Tag)
		item.Opening = strings.TrimSpace(item.Opening)
		item.Past = strings.TrimSpace(item.Past)
		item.Turning = strings.TrimSpace(item.Turning)
		item.Now = strings.TrimSpace(item.Now)
		item.Tension = strings.TrimSpace(item.Tension)
		item.Refs = strings.TrimSpace(item.Refs)
		// 模板已在前面展示「依据」标签，模型重复带前缀时去掉，避免出现「依据：依据：」。
		item.Refs = strings.TrimSpace(strings.TrimPrefix(item.Refs, "依据："))
		item.Refs = strings.TrimSpace(strings.TrimPrefix(item.Refs, "依据:"))
		if item.Title == "" && item.Opening == "" && item.Past == "" && item.Now == "" {
			continue
		}
		if item.Tag == "" {
			item.Tag = "正在松动"
		}
		out = append(out, item)
	}
	return out
}

func normalizeChangeNotes(items []changeNoteItem) []changeNoteItem {
	out := make([]changeNoteItem, 0, len(items))
	for _, item := range items {
		item.Title = strings.TrimSpace(item.Title)
		item.Text = strings.TrimSpace(item.Text)
		if item.Title == "" && item.Text == "" {
			continue
		}
		out = append(out, item)
	}
	return out
}

func normalizeChangeStrings(items []string) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		if trimmed := strings.TrimSpace(item); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func dedupeStrings(items []string) []string {
	seen := make(map[string]struct{}, len(items))
	out := make([]string, 0, len(items))
	for _, item := range items {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" {
			continue
		}
		if _, ok := seen[trimmed]; ok {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}
	return out
}
