package types

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// 工作台文档模板（§9.16）。
//
// 模板是**个人资源**：按 tenant_id + owner_id 隔离，Admin 不可读；
// 模板不是知识，不写工作知识库、不参与归档/检索/AI 引用。
// 服务端只复制与存储 Y.Doc 字节，不解析、不合并、不应用模板。

const (
	// WorkbenchTemplateNameMaxRunes 名称上限（按 rune 计，trim 后不能为空）
	WorkbenchTemplateNameMaxRunes = 60
	// WorkbenchTemplateDescMaxRunes 描述上限
	WorkbenchTemplateDescMaxRunes = 200
	// WorkbenchTemplateMaxPerOwner 每用户模板数量上限（UI 预检，服务端兜底）
	WorkbenchTemplateMaxPerOwner = 50
	// WorkbenchTemplateMaxYDocBytes 模板快照上限 1MB（比条目 8MB 更严）
	WorkbenchTemplateMaxYDocBytes = 1 << 20
)

// WorkbenchTemplate 用户模板；YDoc 只存字节，不出现在列表响应里。
type WorkbenchTemplate struct {
	ID          string `json:"-" gorm:"type:varchar(36);primaryKey"`
	TenantID    uint64 `json:"-" gorm:"not null"`
	OwnerID     string `json:"-" gorm:"type:varchar(36);not null"`
	Name        string `json:"name" gorm:"type:varchar(60);not null"`
	Description string `json:"description" gorm:"type:varchar(200);not null;default:''"`
	YDoc        []byte `json:"-" gorm:"column:ydoc;type:bytea;not null"`
	// TextContent 是编辑器投影后的纯文本，供「总结」直接作为模板使用；
	// 服务端不解析 Y.Doc，存量行由前端保存模板时懒回填。
	TextContent         string `json:"-" gorm:"column:text_content;type:text;not null;default:''"`
	SizeBytes           int    `json:"size_bytes" gorm:"not null"`
	EditorSchemaVersion int    `json:"editor_schema_version" gorm:"not null;default:1"`
	// 只做溯源，不建外键、不级联：源条目删除不影响模板。
	SourceItemID *string   `json:"source_item_id,omitempty" gorm:"type:varchar(36)"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// WorkbenchTemplateSummary 列表项：不含 ydoc，最多 50 条，不分页。
type WorkbenchTemplateSummary struct {
	ID                  string    `json:"id"`
	Name                string    `json:"name"`
	Description         string    `json:"description"`
	SizeBytes           int       `json:"size_bytes"`
	EditorSchemaVersion int       `json:"editor_schema_version"`
	SourceItemID        *string   `json:"source_item_id,omitempty"`
	CreatedAt           time.Time `json:"created_at"`
	UpdatedAt           time.Time `json:"updated_at"`
}

// ToSummary 投影为列表项；绝不携带 YDoc。
func (t *WorkbenchTemplate) ToSummary() *WorkbenchTemplateSummary {
	if t == nil {
		return nil
	}
	return &WorkbenchTemplateSummary{
		ID:                  t.ID,
		Name:                t.Name,
		Description:         t.Description,
		SizeBytes:           t.SizeBytes,
		EditorSchemaVersion: t.EditorSchemaVersion,
		SourceItemID:        t.SourceItemID,
		CreatedAt:           t.CreatedAt,
		UpdatedAt:           t.UpdatedAt,
	}
}

// 统一模板视图的类型与来源两维枚举（人工模板 × AI 模板聚合用）。
const (
	WorkbenchTemplateTypeManual = "manual"
	WorkbenchTemplateTypeAI     = "ai"

	WorkbenchTemplateSourceBuiltin = "builtin"
	WorkbenchTemplateSourceUser    = "user"
)

// WorkbenchTemplateListItem 统一模板视图：人工模板（Y.Doc 快照）与
// AI 模板（章节定义）聚合后的列表项，不携带任何正文/快照字节。
//
// 人工模板的字段与 WorkbenchTemplateSummary 保持一致，便于既有调用方平滑过渡；
// AI 模板额外携带 chapters_count 与 global_config 摘要。
type WorkbenchTemplateListItem struct {
	ID                  string                   `json:"id"`
	Name                string                   `json:"name"`
	Description         string                   `json:"description"`
	Type                string                   `json:"type"`
	Source              string                   `json:"source"`
	SizeBytes           int                      `json:"size_bytes,omitempty"`
	EditorSchemaVersion int                      `json:"editor_schema_version,omitempty"`
	SourceItemID        *string                  `json:"source_item_id,omitempty"`
	ChaptersCount       int                      `json:"chapters_count,omitempty"`
	GlobalConfig        *DocTemplateGlobalConfig `json:"global_config,omitempty"`
	CreatedAt           time.Time                `json:"created_at"`
	UpdatedAt           time.Time                `json:"updated_at"`
}

// WorkbenchTemplateContent 套用模板时返回的快照；YDoc 为 base64 字符串。
type WorkbenchTemplateContent struct {
	ID                  string `json:"id"`
	Name                string `json:"name"`
	YDoc                string `json:"ydoc"`
	TextContent         string `json:"text_content"`
	EditorSchemaVersion int    `json:"editor_schema_version"`
	SizeBytes           int    `json:"size_bytes"`
}

// CreateWorkbenchTemplateRequest 创建模板的请求，两种来源互斥：
//   - source_item_id 非空：从**已保存的文档**复制快照，服务端不接受客户端字节；
//   - source_item_id 为空：模板管理页「新建模板」，没有源文档，快照由客户端提交
//     （服务端无法合成合法的 Y.Doc，只能收下编辑器给出的空白文档快照）。
type CreateWorkbenchTemplateRequest struct {
	SourceItemID string `json:"source_item_id"`
	Name         string `json:"name"`
	Description  string `json:"description"`
	// YDoc 仅在没有源文档时使用，base64 编码的 Y.Doc 字节。
	YDoc string `json:"ydoc"`
	// TextContent 与 YDoc 配套的纯文本投影，供「总结」直接引用。
	TextContent string `json:"text_content"`
	// EditorSchemaVersion 与 YDoc 配套，缺省视为非法版本。
	EditorSchemaVersion int `json:"editor_schema_version"`
}

// Validate 校验名称与描述；source_item_id 的归属与状态由服务层确认。
func (r *CreateWorkbenchTemplateRequest) Validate() error {
	if r == nil {
		return ErrWorkbenchInvalidTemplateName
	}
	r.SourceItemID = strings.TrimSpace(r.SourceItemID)
	r.YDoc = strings.TrimSpace(r.YDoc)
	r.Name = strings.TrimSpace(r.Name)
	r.Description = strings.TrimSpace(r.Description)
	if r.SourceItemID == "" && r.YDoc == "" {
		return fmt.Errorf("%w: empty source", ErrWorkbenchInvalidTemplateSource)
	}
	if err := validateTemplateName(r.Name); err != nil {
		return err
	}
	if err := validateTemplateDescription(r.Description); err != nil {
		return err
	}
	// 客户端快照必须自带合法 schema，避免把未来版本的字节写进库。
	if r.SourceItemID == "" &&
		(r.EditorSchemaVersion < 1 || r.EditorSchemaVersion > SupportedEditorSchemaVersion) {
		return fmt.Errorf("%w: %d", ErrWorkbenchInvalidEditorSchemaVersion, r.EditorSchemaVersion)
	}
	return nil
}

// UpdateWorkbenchTemplateContentRequest 只替换模板正文快照；名称与描述走 UpdateTemplate。
//
// 与「创建模板」不同：创建时服务端从已落盘条目复制字节，不接受客户端上传；
// 而「编辑模板内容」是用户在模板管理页直接改模板，只能由客户端提交快照。
type UpdateWorkbenchTemplateContentRequest struct {
	YDoc string `json:"ydoc"`
	// TextContent 由编辑器 projection 投影后提交；允许为空（纯附件模板）。
	TextContent         string `json:"text_content"`
	EditorSchemaVersion int    `json:"editor_schema_version"`
}

// Validate 只校验 schema 与空快照；base64 解码与体积复核在服务层做。
func (r *UpdateWorkbenchTemplateContentRequest) Validate() error {
	if r == nil || strings.TrimSpace(r.YDoc) == "" {
		return ErrWorkbenchTemplateEmpty
	}
	if r.EditorSchemaVersion < 1 || r.EditorSchemaVersion > SupportedEditorSchemaVersion {
		return fmt.Errorf("%w: %d", ErrWorkbenchInvalidEditorSchemaVersion, r.EditorSchemaVersion)
	}
	return nil
}

// UpdateWorkbenchTemplateRequest 只允许改名称与描述。
type UpdateWorkbenchTemplateRequest struct {
	Name        *string `json:"name"`
	Description *string `json:"description"`
}

// Validate 至少给一个字段，且给定字段必须合法。
func (r *UpdateWorkbenchTemplateRequest) Validate() error {
	if r == nil || (r.Name == nil && r.Description == nil) {
		return ErrWorkbenchInvalidTemplateName
	}
	if r.Name != nil {
		trimmed := strings.TrimSpace(*r.Name)
		if err := validateTemplateName(trimmed); err != nil {
			return err
		}
		r.Name = &trimmed
	}
	if r.Description != nil {
		trimmed := strings.TrimSpace(*r.Description)
		if err := validateTemplateDescription(trimmed); err != nil {
			return err
		}
		r.Description = &trimmed
	}
	return nil
}

func validateTemplateName(name string) error {
	n := utf8.RuneCountInString(name)
	if n == 0 || n > WorkbenchTemplateNameMaxRunes {
		return fmt.Errorf("%w: %d runes", ErrWorkbenchInvalidTemplateName, n)
	}
	return nil
}

func validateTemplateDescription(desc string) error {
	if utf8.RuneCountInString(desc) > WorkbenchTemplateDescMaxRunes {
		return fmt.Errorf("%w: %d runes", ErrWorkbenchInvalidTemplateDescription, len([]rune(desc)))
	}
	return nil
}
