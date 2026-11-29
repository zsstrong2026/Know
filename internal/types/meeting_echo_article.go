// 回音壁文章：把一场回声的转写交给智能体（可带技能）整理成一篇可读文章。
//
// 一条回声只保留最新一篇（recording_id 唯一），历史文章由保存后的墨匣文档承载。
package types

import (
	"strings"
	"time"
)

const (
	EchoArticleStatusQueued  = "queued"
	EchoArticleStatusRunning = "running"
	EchoArticleStatusReady   = "ready"
	EchoArticleStatusFailed  = "failed"

	// MeetingEchoSessionMarker 回音壁后台会话的隐藏标记前缀（聊天侧栏过滤，
	// 与 meeting_artifact / skill_maintenance 同一做法）。
	//
	// 回音壁必须有一条**真实存在**的会话行：AgentQA 解析沙箱时要按 session id
	// 读会话（sandboxalloc 的 Place），临时造的 uuid 会让分配直接报
	// 「session not found」。
	MeetingEchoSessionMarker = "meeting_echo:"
)

// IsMeetingEchoSessionDescription 判断会话描述是否为回音壁后台会话标记。
func IsMeetingEchoSessionDescription(desc string) bool {
	return strings.HasPrefix(desc, MeetingEchoSessionMarker)
}

// MeetingEchoArticle 是回音壁的生成结果。
type MeetingEchoArticle struct {
	ID          string `json:"id" gorm:"type:varchar(36);primaryKey"`
	RecordingID string `json:"recording_id" gorm:"type:varchar(36);uniqueIndex"`
	TenantID    uint64 `json:"-" gorm:"index"`
	OwnerID     string `json:"-" gorm:"type:varchar(64);index"`

	Status string `json:"status" gorm:"type:varchar(16)"`
	// SessionID 是回音壁执行 AgentQA 用的后台会话（真实会话行，描述带隐藏标记）。
	// 重新生成时复用同一条，避免每次点一次就多留一条孤儿会话。
	SessionID string `json:"-" gorm:"type:varchar(36);not null;default:''"`
	// AgentID / AgentName 是本次使用的智能体快照：智能体之后改名或删除，
	// 这篇已经生成的文章仍然能说明它从哪来。
	AgentID   string `json:"agent_id" gorm:"type:varchar(36)"`
	AgentName string `json:"agent_name" gorm:"type:varchar(128)"`
	// SkillNames 是本次实际启用的技能；空数组表示显式禁用技能，null 表示跟随智能体。
	SkillNames JSON `json:"skill_names,omitempty" gorm:"column:skill_names;type:jsonb"`

	Markdown     string `json:"markdown" gorm:"type:text"`
	ErrorMessage string `json:"error_message" gorm:"type:text"`

	// 保存成墨匣文档后的回指：回音壁据此显示「已保存」，并给出打开入口。
	SavedItemID string `json:"saved_item_id" gorm:"type:varchar(36)"`
	SavedTitle  string `json:"saved_title" gorm:"type:varchar(255)"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}
