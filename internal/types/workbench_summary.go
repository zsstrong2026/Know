package types

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// 墨匣「总结」：只读取当前用户的画布文档（workbench_items, kind=canvas），
// 按自然日/周/月汇总为 Markdown 报告。方案是可复用配置，记录是不可变快照。
const (
	WorkbenchSummaryPlanNameMaxRunes = 60
	WorkbenchSummaryInstructionMax   = 2000
	WorkbenchSummaryMaxPlans         = 50
	WorkbenchSummaryMaxDocs          = 50
	WorkbenchSummaryDocTextLimit     = 8000
	WorkbenchSummaryHistoryLimit     = 100
	WorkbenchSummaryPreviewLimit     = 100
	WorkbenchSummaryTagName          = "总结"
	WorkbenchSummaryDefaultLanguage  = "zh-CN"
	WorkbenchSummaryDefaultDateField = "updated_at"
	WorkbenchSummaryDefaultRange     = "week"
	WorkbenchSummaryDefaultTagMode   = "any"
	WorkbenchSummaryTemplateBuiltin  = "builtin"
	WorkbenchSummaryTemplateUser     = "user"
	WorkbenchSummaryStatusRunning    = "running"
	WorkbenchSummaryStatusDone       = "done"
	WorkbenchSummaryStatusPartial    = "partial"
	WorkbenchSummaryStatusCancelled  = "cancelled"
	WorkbenchSummaryStatusFailed     = "failed"
	WorkbenchSummaryRangeDay         = "day"
	WorkbenchSummaryRangeWeek        = "week"
	WorkbenchSummaryRangeMonth       = "month"
	WorkbenchSummaryDateFieldUpdated = "updated_at"
	WorkbenchSummaryDateFieldCreated = "created_at"
	WorkbenchSummaryTagModeAny       = "any"
	WorkbenchSummaryTagModeAll       = "all"
)

// WorkbenchSummaryPlan 总结方案（个人资源，按 tenant_id + owner_id 隔离）。
type WorkbenchSummaryPlan struct {
	ID             string `json:"id" gorm:"type:varchar(36);primaryKey"`
	TenantID       uint64 `json:"-" gorm:"not null"`
	OwnerID        string `json:"-" gorm:"type:varchar(36);not null"`
	Name           string `json:"name" gorm:"type:varchar(60);not null"`
	TemplateSource string `json:"template_source" gorm:"type:varchar(16);not null;default:'builtin'"`
	// TemplateID 只在 template_source=user 时有值；模板删除后保留 id 以便标记缺失。
	TemplateID   *string `json:"template_id" gorm:"type:varchar(36)"`
	TemplateName string  `json:"template_name" gorm:"type:varchar(60);not null;default:''"`
	// TemplateText 是内置模板的正文快照；用户模板运行时读取最新正文。
	TemplateText   string    `json:"template_text" gorm:"type:text;not null;default:''"`
	DateField      string    `json:"date_field" gorm:"type:varchar(16);not null;default:'updated_at'"`
	DefaultRange   string    `json:"default_range" gorm:"type:varchar(16);not null;default:'week'"`
	TagMode        string    `json:"tag_mode" gorm:"type:varchar(8);not null;default:'any'"`
	TagIDsJSON     string    `json:"-" gorm:"column:tag_ids;type:text;not null;default:'[]'"`
	Instruction    string    `json:"instruction" gorm:"type:text;not null;default:''"`
	OutputLanguage string    `json:"output_language" gorm:"type:varchar(16);not null;default:'zh-CN'"`
	ModelID        string    `json:"model_id" gorm:"type:varchar(36);not null;default:''"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// TagIDs 解析 JSON 数组；坏数据按“不按标签过滤”处理，不影响其它功能。
func (p *WorkbenchSummaryPlan) TagIDs() []string {
	if p == nil || strings.TrimSpace(p.TagIDsJSON) == "" {
		return nil
	}
	var ids []string
	if err := json.Unmarshal([]byte(p.TagIDsJSON), &ids); err != nil {
		return nil
	}
	return ids
}

// SetTagIDs 序列化标签 id 列表；非法 id 由服务层先清理。
func (p *WorkbenchSummaryPlan) SetTagIDs(ids []string) {
	if len(ids) == 0 {
		p.TagIDsJSON = "[]"
		return
	}
	raw, err := json.Marshal(ids)
	if err != nil {
		p.TagIDsJSON = "[]"
		return
	}
	p.TagIDsJSON = string(raw)
}

// WorkbenchSummaryPlanView 是响应投影：标签数组化，并标记引用的用户模板是否缺失。
type WorkbenchSummaryPlanView struct {
	ID             string    `json:"id"`
	Name           string    `json:"name"`
	TemplateSource string    `json:"template_source"`
	TemplateID     *string   `json:"template_id"`
	TemplateName   string    `json:"template_name"`
	TemplateText   string    `json:"template_text"`
	DateField      string    `json:"date_field"`
	DefaultRange   string    `json:"default_range"`
	TagMode        string    `json:"tag_mode"`
	TagIDs         []string  `json:"tag_ids"`
	Instruction    string    `json:"instruction"`
	OutputLanguage string    `json:"output_language"`
	ModelID        string    `json:"model_id"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
	// TemplateMissing 为 true 时说明引用的用户模板已删除或正文为空，需要先修复方案。
	TemplateMissing bool `json:"template_missing"`
}

// ToView 投影为响应；missing 由服务层根据模板存储状态传入。
func (p *WorkbenchSummaryPlan) ToView(missing bool) *WorkbenchSummaryPlanView {
	if p == nil {
		return nil
	}
	tagIDs := p.TagIDs()
	if tagIDs == nil {
		// JSON 里始终输出数组，前端可以无防御地 length/展开。
		tagIDs = []string{}
	}
	return &WorkbenchSummaryPlanView{
		ID:              p.ID,
		Name:            p.Name,
		TemplateSource:  p.TemplateSource,
		TemplateID:      p.TemplateID,
		TemplateName:    p.TemplateName,
		TemplateText:    p.TemplateText,
		DateField:       p.DateField,
		DefaultRange:    p.DefaultRange,
		TagMode:         p.TagMode,
		TagIDs:          tagIDs,
		Instruction:     p.Instruction,
		OutputLanguage:  p.OutputLanguage,
		ModelID:         p.ModelID,
		CreatedAt:       p.CreatedAt,
		UpdatedAt:       p.UpdatedAt,
		TemplateMissing: missing,
	}
}

// WorkbenchSummaryRun 一次总结记录；content 是不可变快照。
type WorkbenchSummaryRun struct {
	ID         string     `json:"id"`
	TenantID   uint64     `json:"-"`
	OwnerID    string     `json:"-"`
	PlanID     *string    `json:"plan_id"`
	PlanName   string     `json:"plan_name"`
	Title      string     `json:"title"`
	Status     string     `json:"status"`
	Content    string     `json:"content,omitempty"`
	Message    string     `json:"message"`
	Error      string     `json:"error"`
	DateField  string     `json:"date_field"`
	RangeStart string     `json:"range_start"`
	RangeEnd   string     `json:"range_end"`
	Timezone   string     `json:"timezone"`
	DocsTotal  int        `json:"docs_total"`
	DocsUsed   int        `json:"docs_used"`
	ModelID    string     `json:"model_id"`
	CreatedAt  time.Time  `json:"created_at"`
	FinishedAt *time.Time `json:"finished_at"`
}

// WorkbenchSummaryRunSummary 历史列表项：不携带正文，避免一次返回上百篇报告。
type WorkbenchSummaryRunSummary struct {
	ID         string     `json:"id"`
	PlanID     *string    `json:"plan_id"`
	PlanName   string     `json:"plan_name"`
	Title      string     `json:"title"`
	Status     string     `json:"status"`
	Message    string     `json:"message"`
	Error      string     `json:"error"`
	DateField  string     `json:"date_field"`
	RangeStart string     `json:"range_start"`
	RangeEnd   string     `json:"range_end"`
	DocsTotal  int        `json:"docs_total"`
	DocsUsed   int        `json:"docs_used"`
	ModelID    string     `json:"model_id"`
	CreatedAt  time.Time  `json:"created_at"`
	FinishedAt *time.Time `json:"finished_at"`
}

// ToSummary 列表投影。
func (r *WorkbenchSummaryRun) ToSummary() *WorkbenchSummaryRunSummary {
	if r == nil {
		return nil
	}
	return &WorkbenchSummaryRunSummary{
		ID:         r.ID,
		PlanID:     r.PlanID,
		PlanName:   r.PlanName,
		Title:      r.Title,
		Status:     r.Status,
		Message:    r.Message,
		Error:      r.Error,
		DateField:  r.DateField,
		RangeStart: r.RangeStart,
		RangeEnd:   r.RangeEnd,
		DocsTotal:  r.DocsTotal,
		DocsUsed:   r.DocsUsed,
		ModelID:    r.ModelID,
		CreatedAt:  r.CreatedAt,
		FinishedAt: r.FinishedAt,
	}
}

// WorkbenchSummarySource 是参与总结的画布文档投影（含正文）。
type WorkbenchSummarySource struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Text      string    `json:"-"`
	UpdatedAt time.Time `json:"updated_at"`
	CreatedAt time.Time `json:"created_at"`
	TagNames  []string  `json:"tag_names"`
}

// WorkbenchSummaryPreviewItem 范围确认页的一行。
type WorkbenchSummaryPreviewItem struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Chars     int       `json:"chars"`
	UpdatedAt time.Time `json:"updated_at"`
	CreatedAt time.Time `json:"created_at"`
	TagNames  []string  `json:"tag_names"`
}

// WorkbenchSummaryPreviewResult 范围确认结果：usable 为最终会送入模型的篇数。
type WorkbenchSummaryPreviewResult struct {
	Items         []*WorkbenchSummaryPreviewItem `json:"items"`
	Total         int                            `json:"total"`
	Usable        int                            `json:"usable"`
	Skipped       int                            `json:"skipped"`
	TotalChars    int                            `json:"total_chars"`
	Truncated     bool                           `json:"truncated"`
	ExcludedByTag int                            `json:"excluded_by_tag"`
	DateField     string                         `json:"date_field"`
	RangeStart    string                         `json:"range_start"`
	RangeEnd      string                         `json:"range_end"`
	Timezone      string                         `json:"timezone"`
}

// SummaryPlanRequest 创建/更新方案；至少包含名称与模板信息。
type SummaryPlanRequest struct {
	Name           string   `json:"name"`
	TemplateSource string   `json:"template_source"`
	TemplateID     string   `json:"template_id"`
	TemplateName   string   `json:"template_name"`
	TemplateText   string   `json:"template_text"`
	DateField      string   `json:"date_field"`
	DefaultRange   string   `json:"default_range"`
	TagMode        string   `json:"tag_mode"`
	TagIDs         []string `json:"tag_ids"`
	Instruction    string   `json:"instruction"`
	OutputLanguage string   `json:"output_language"`
	ModelID        string   `json:"model_id"`
}

// Validate 只做可在请求内判定的不变量；模板归属由服务层确认。
func (r *SummaryPlanRequest) Validate() error {
	if r == nil {
		return fmt.Errorf("%w: request is required", ErrWorkbenchInvalidSummaryConfig)
	}
	r.Name = strings.TrimSpace(r.Name)
	if n := utf8.RuneCountInString(r.Name); n == 0 || n > WorkbenchSummaryPlanNameMaxRunes {
		return fmt.Errorf("%w: %d runes", ErrWorkbenchInvalidTemplateName, n)
	}
	r.TemplateSource = strings.TrimSpace(r.TemplateSource)
	if r.TemplateSource == "" {
		r.TemplateSource = WorkbenchSummaryTemplateBuiltin
	}
	if r.TemplateSource != WorkbenchSummaryTemplateBuiltin && r.TemplateSource != WorkbenchSummaryTemplateUser {
		return fmt.Errorf("%w: template_source", ErrWorkbenchInvalidSummaryConfig)
	}
	r.TemplateID = strings.TrimSpace(r.TemplateID)
	r.TemplateName = strings.TrimSpace(r.TemplateName)
	r.TemplateText = strings.TrimSpace(r.TemplateText)
	if r.TemplateSource == WorkbenchSummaryTemplateUser && r.TemplateID == "" {
		return fmt.Errorf("%w: template_id", ErrWorkbenchInvalidSummaryConfig)
	}
	if r.TemplateSource == WorkbenchSummaryTemplateBuiltin && r.TemplateText == "" {
		return fmt.Errorf("%w: template_text", ErrWorkbenchInvalidSummaryConfig)
	}
	r.DateField = normalizeSummaryDateField(r.DateField)
	r.DefaultRange = normalizeSummaryRange(r.DefaultRange)
	r.TagMode = normalizeSummaryTagMode(r.TagMode)
	r.Instruction = strings.TrimSpace(r.Instruction)
	if utf8.RuneCountInString(r.Instruction) > WorkbenchSummaryInstructionMax {
		return fmt.Errorf("%w: instruction", ErrWorkbenchInvalidSummaryConfig)
	}
	r.OutputLanguage = strings.TrimSpace(r.OutputLanguage)
	if r.OutputLanguage == "" {
		r.OutputLanguage = WorkbenchSummaryDefaultLanguage
	}
	r.ModelID = strings.TrimSpace(r.ModelID)
	return nil
}

// SummaryPreviewRequest 范围确认：前端传本地自然日区间与 IANA 时区，服务端换算 UTC。
//
// TagIDs/TagMode/IncludeSummaryTag 只对本次预览生效，不写回方案：
// 原型要求范围页可临时改标签、可把「总结」产物加回来。
type SummaryPreviewRequest struct {
	PlanID    string   `json:"plan_id"`
	DateField string   `json:"date_field"`
	From      string   `json:"from"`
	To        string   `json:"to"`
	Timezone  string   `json:"timezone"`
	TagIDs    []string `json:"tag_ids"`
	TagMode   string   `json:"tag_mode"`
	// IncludeSummaryTag 为 true 时不再排除带「总结」标签的产物。
	IncludeSummaryTag bool `json:"include_summary_tag"`
}

// StartSummaryRunRequest 生成请求：item_ids 是用户在范围确认页最终勾选的文档。
type StartSummaryRunRequest struct {
	PlanID    string   `json:"plan_id"`
	Title     string   `json:"title"`
	DateField string   `json:"date_field"`
	From      string   `json:"from"`
	To        string   `json:"to"`
	Timezone  string   `json:"timezone"`
	ItemIDs   []string `json:"item_ids"`
}

func normalizeSummaryDateField(value string) string {
	if strings.TrimSpace(value) == WorkbenchSummaryDateFieldCreated {
		return WorkbenchSummaryDateFieldCreated
	}
	return WorkbenchSummaryDateFieldUpdated
}

func normalizeSummaryRange(value string) string {
	switch strings.TrimSpace(value) {
	case WorkbenchSummaryRangeDay, WorkbenchSummaryRangeMonth:
		return strings.TrimSpace(value)
	default:
		return WorkbenchSummaryRangeWeek
	}
}

func normalizeSummaryTagMode(value string) string {
	if strings.TrimSpace(value) == WorkbenchSummaryTagModeAll {
		return WorkbenchSummaryTagModeAll
	}
	return WorkbenchSummaryTagModeAny
}
