package types

import "time"

// IM 待办三表的状态取值。候选（candidate）与变更（update）走同一套
// pending → consumed/applied 状态机；dismissed 只用于候选被用户放弃。
const (
	// WorkbenchTodoPending 表示已识别/已生成但尚未被前端确认或应用。
	WorkbenchTodoPending = "pending"
	// WorkbenchTodoConsumed 表示候选已被前端取走（转成待办或丢弃）。
	WorkbenchTodoConsumed = "consumed"
	// WorkbenchTodoApplied 表示变更补丁已由前端写入目标表格。
	WorkbenchTodoApplied = "applied"
	// WorkbenchTodoDismissed 表示候选被用户显式忽略。
	WorkbenchTodoDismissed = "dismissed"
)

// WorkbenchTodoCandidate 是从 IM 对话识别出的待确认 To-do，存合规补丁。
//
// ItemID 允许为空：服务端不预知用户要落哪张待办数据库（仓库里也没有默认
// To-do 库），由前端在确认时选库并回填，因此建表与模型都给了空串默认值。
type WorkbenchTodoCandidate struct {
	ID                 string     `json:"id"                  gorm:"type:varchar(36);primaryKey"`
	TenantID           uint64     `json:"tenant_id"           gorm:"not null;index:idx_wb_todo_candidate,priority:1"`
	OwnerID            string     `json:"owner_id"            gorm:"type:varchar(36);not null;index:idx_wb_todo_candidate,priority:2"`
	SourcePlatform     string     `json:"source_platform"     gorm:"type:varchar(20);not null"`
	SourceConversation string     `json:"source_conversation" gorm:"type:varchar(64);not null;default:''"`
	ItemID             string     `json:"item_id"             gorm:"type:varchar(36);not null;default:''"`
	RawText            string     `json:"raw_text"            gorm:"type:text;not null;default:''"`
	PatchJSON          JSON       `json:"patch_json"          gorm:"type:jsonb;not null"`
	Confidence         float64    `json:"confidence"          gorm:"not null;default:0"`
	Status             string     `json:"status"              gorm:"type:varchar(16);not null;default:'pending';index:idx_wb_todo_candidate,priority:3"`
	CreatedAt          time.Time  `json:"created_at"`
	ConsumedAt         *time.Time `json:"consumed_at"`
}

// TableName pins the table name.
func (WorkbenchTodoCandidate) TableName() string { return "workbench_todo_candidates" }

// WorkbenchTodoMirror 是提醒用的结构化镜像（前端「同步到提醒」上报）。
// 服务端不解析 Y.Doc，只存前端算好的纯字段，用于到点提醒。
type WorkbenchTodoMirror struct {
	ID            string    `json:"id"             gorm:"type:varchar(36);primaryKey"`
	TenantID      uint64    `json:"tenant_id"      gorm:"not null;index:idx_wb_todo_mirror_due,priority:1"`
	OwnerID       string    `json:"owner_id"       gorm:"type:varchar(36);not null;index:idx_wb_todo_mirror_due,priority:2"`
	ItemID        string    `json:"item_id"        gorm:"type:varchar(36);not null"`
	RowID         string    `json:"row_id"         gorm:"type:varchar(36);not null"`
	Title         string    `json:"title"          gorm:"type:text;not null"`
	Status        string    `json:"status"         gorm:"type:varchar(32);not null;default:''"`
	Priority      string    `json:"priority"       gorm:"type:varchar(16);not null;default:''"`
	DueDate       string    `json:"due_date"       gorm:"type:varchar(16);not null;default:''"`
	RemindAt      time.Time `json:"remind_at"      gorm:"not null;index:idx_wb_todo_mirror_due,priority:3"`
	RemindersSent int       `json:"reminders_sent" gorm:"not null;default:0"`
	SyncedAt      time.Time `json:"synced_at"`
}

// TableName pins the table name.
func (WorkbenchTodoMirror) TableName() string { return "workbench_todo_mirror" }

// WorkbenchTodoUpdate 是待前端应用的变更补丁（set_cell）。
//
// 与候选不同，一条变更必定指向已知行，item_id 在语义上总是有的；但为了
// 与候选保持同一套空值容忍（历史脏数据/降级场景），列上仍给空串默认值。
type WorkbenchTodoUpdate struct {
	ID        string     `json:"id"         gorm:"type:varchar(36);primaryKey"`
	TenantID  uint64     `json:"tenant_id"  gorm:"not null;index"`
	OwnerID   string     `json:"owner_id"   gorm:"type:varchar(36);not null;index"`
	ItemID    string     `json:"item_id"    gorm:"type:varchar(36);not null;default:''"`
	RowID     string     `json:"row_id"     gorm:"type:varchar(36);not null"`
	PatchJSON JSON       `json:"patch_json" gorm:"type:jsonb;not null"`
	Status    string     `json:"status"     gorm:"type:varchar(16);not null;default:'pending'"`
	CreatedAt time.Time  `json:"created_at"`
	AppliedAt *time.Time `json:"applied_at"`
}

// TableName pins the table name.
func (WorkbenchTodoUpdate) TableName() string { return "workbench_todo_updates" }
