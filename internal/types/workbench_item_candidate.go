package types

import (
	"strings"
	"time"
	"unicode"
)

// 归档识别候选的状态机：pending → consumed（已写入事项表）或 dismissed（用户忽略）。
// 与 IM 待办候选表分开建表：IM 消费端按 status 拉取，混入归档候选会被误捞。
const (
	WorkbenchCandidatePending   = "pending"
	WorkbenchCandidateConsumed  = "consumed"
	WorkbenchCandidateDismissed = "dismissed"

	// 候选来源：条目（画布/数据库）与章节文档共用同一套候选结构。
	WorkbenchCandidateSourceItem = "item"
	WorkbenchCandidateSourceDoc  = "doc"

	// WorkbenchCandidateTitleMaxRunes 单条候选标题上限；超出截断而不是报错。
	WorkbenchCandidateTitleMaxRunes = 200
	// WorkbenchCandidateMaxBatch 单次保存/处理的候选条数上限，与识别接口限制一致。
	WorkbenchCandidateMaxBatch = 50
	// WorkbenchCandidateFingerprintMaxLen 指纹列宽：归一标题 + 截止日。
	WorkbenchCandidateFingerprintMaxLen = 300
)

// WorkbenchItemCandidate 归档识别出的待确认事项。
//
// 字段全部是前端确认后写事项表所需的纯数据：服务端不解析 Y.Doc，
// 也不保存正文，只保留来源定位与判断依据（evidence）。
type WorkbenchItemCandidate struct {
	ID            string  `json:"id"             gorm:"type:varchar(36);primaryKey"`
	TenantID      uint64  `json:"tenant_id"      gorm:"not null;index:idx_wb_item_candidate_owner,priority:1"`
	OwnerID       string  `json:"owner_id"       gorm:"type:varchar(36);not null;index:idx_wb_item_candidate_owner,priority:2"`
	SourceType    string  `json:"source_type"    gorm:"type:varchar(16);not null"`
	SourceID      string  `json:"source_id"      gorm:"type:varchar(36);not null;index"`
	SourceVersion int     `json:"source_version" gorm:"not null;default:0"`
	SourceTitle   string  `json:"source_title"   gorm:"type:text;not null;default:''"`
	Fingerprint   string  `json:"fingerprint"    gorm:"type:varchar(300);not null"`
	Title         string  `json:"title"          gorm:"type:text;not null"`
	DueDate       string  `json:"due_date"       gorm:"type:varchar(16);not null;default:''"`
	OwnerName     string  `json:"owner_name"     gorm:"type:varchar(60);not null;default:''"`
	Priority      string  `json:"priority"       gorm:"type:varchar(16);not null;default:''"`
	Relation      string  `json:"relation"       gorm:"type:text;not null;default:''"`
	RelationHref  string  `json:"relation_href"  gorm:"type:text;not null;default:''"`
	Evidence      string  `json:"evidence"       gorm:"type:text;not null;default:''"`
	Confidence    float64 `json:"confidence"     gorm:"not null;default:0"`
	Status        string  `json:"status"         gorm:"type:varchar(16);not null;default:'pending';index:idx_wb_item_candidate_owner,priority:3"`
	// ConsumedRowID 记录确认后写入的事项行 id：撤销时按它删行，也便于审计。
	ConsumedRowID string     `json:"consumed_row_id" gorm:"type:varchar(36);not null;default:''"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
	ConsumedAt    *time.Time `json:"consumed_at"`
	DismissedAt   *time.Time `json:"dismissed_at"`
}

// TableName pins the table name.
func (WorkbenchItemCandidate) TableName() string { return "workbench_item_candidates" }

// WorkbenchItemCandidateInput 是一次归档识别结果中的单条候选。
type WorkbenchItemCandidateInput struct {
	Title        string  `json:"title"`
	Due          string  `json:"due,omitempty"`
	Owner        string  `json:"owner,omitempty"`
	Priority     string  `json:"priority,omitempty"`
	Relation     string  `json:"relation,omitempty"`
	RelationHref string  `json:"relation_href,omitempty"`
	Evidence     string  `json:"evidence,omitempty"`
	Confidence   float64 `json:"confidence,omitempty"`
}

// WorkbenchItemCandidateSaveRequest 归档后把识别结果写入候选池。
type WorkbenchItemCandidateSaveRequest struct {
	SourceType    string                        `json:"source_type"`
	SourceID      string                        `json:"source_id"`
	SourceVersion int                           `json:"source_version"`
	SourceTitle   string                        `json:"source_title"`
	Items         []WorkbenchItemCandidateInput `json:"items"`
}

// WorkbenchItemCandidateSaveResult 保存结果：新增/更新/跳过的条数与当前待确认总数。
type WorkbenchItemCandidateSaveResult struct {
	Inserted     int   `json:"inserted"`
	Updated      int   `json:"updated"`
	Skipped      int   `json:"skipped"`
	PendingCount int64 `json:"pending_count"`
}

// WorkbenchItemCandidateConsumeItem 确认落表后回传的单条候选，带最终编辑结果。
type WorkbenchItemCandidateConsumeItem struct {
	ID    string `json:"id"`
	RowID string `json:"row_id"`
	Title string `json:"title"`
	Due   string `json:"due,omitempty"`
}

// WorkbenchItemCandidateConsumeRequest 批量确认请求。
type WorkbenchItemCandidateConsumeRequest struct {
	Items []WorkbenchItemCandidateConsumeItem `json:"items"`
}

// WorkbenchItemCandidateIDsRequest 批量忽略 / 撤销确认时只传 id 列表。
type WorkbenchItemCandidateIDsRequest struct {
	IDs []string `json:"ids"`
}

// Normalize 归一化保存请求：去空白、截断批量上限、清空非法日期。
func (r *WorkbenchItemCandidateSaveRequest) Normalize() {
	if r == nil {
		return
	}
	r.SourceType = strings.TrimSpace(r.SourceType)
	r.SourceID = strings.TrimSpace(r.SourceID)
	r.SourceTitle = strings.TrimSpace(r.SourceTitle)
	if len(r.Items) > WorkbenchCandidateMaxBatch {
		r.Items = r.Items[:WorkbenchCandidateMaxBatch]
	}
	for index := range r.Items {
		item := &r.Items[index]
		item.Title = truncateWorkbenchRunes(strings.TrimSpace(item.Title), WorkbenchCandidateTitleMaxRunes)
		item.Due = normalizeDueDate(item.Due)
		item.Owner = truncateWorkbenchRunes(strings.TrimSpace(item.Owner), WorkbenchAIItemsOwnerMaxRunes)
		item.Priority = strings.TrimSpace(item.Priority)
		item.Relation = truncateWorkbenchRunes(strings.TrimSpace(item.Relation), WorkbenchAIItemsOwnerMaxRunes)
		item.RelationHref = strings.TrimSpace(item.RelationHref)
		item.Evidence = truncateWorkbenchRunes(strings.TrimSpace(item.Evidence), WorkbenchAIItemsEvidenceMaxRune)
		if item.Confidence < 0 {
			item.Confidence = 0
		}
		if item.Confidence > 1 {
			item.Confidence = 1
		}
	}
}

// NormalizeTitle 与前端 normalizeTitle 同规则：去列表符号、压缩空白、去结尾标点。
// 两端必须一致，否则同一件事会在候选与事项表之间反复被判定为“新事项”。
func NormalizeTitle(raw string) string {
	// 去掉行首的列表符号、序号与空白；对应前端 ^[-*+•\d.、)\s]+。
	title := strings.TrimLeftFunc(raw, func(r rune) bool {
		switch r {
		case '-', '*', '+', '•', '.', '、', ')':
			return true
		}
		return unicode.IsDigit(r) || unicode.IsSpace(r)
	})
	// 压缩中间空白。
	title = strings.Join(strings.Fields(title), " ")
	// 去掉行尾标点与空白；对应前端 [。；;，,、\s]+$。
	title = strings.TrimRightFunc(title, func(r rune) bool {
		switch r {
		case '。', '；', ';', '，', ',', '、':
			return true
		}
		return unicode.IsSpace(r)
	})
	return title
}

// WorkbenchItemCandidateFingerprint 生成去重指纹：归一标题 + 截止日。
// 同标题不同截止日视为两条不同的安排，与前端 candidateFingerprint 保持一致。
func WorkbenchItemCandidateFingerprint(title, due string) string {
	fingerprint := strings.ToLower(NormalizeTitle(title)) + "|" + strings.TrimSpace(due)
	if len([]rune(fingerprint)) > WorkbenchCandidateFingerprintMaxLen {
		fingerprint = string([]rune(fingerprint)[:WorkbenchCandidateFingerprintMaxLen])
	}
	return fingerprint
}
