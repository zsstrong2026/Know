package types

import (
	"time"

	"gorm.io/gorm"
)

const (
	// IMBindingStatusActive 绑定生效中；同一 (租户, 平台, IM 用户) 只允许一条 active。
	IMBindingStatusActive = "active"
	// IMBindingStatusRevoked 绑定已撤销，保留行以便审计与重新绑定。
	IMBindingStatusRevoked = "revoked"

	// IMBindingRevokeManual 用户或管理员主动解绑。
	IMBindingRevokeManual = "manual"
	// IMBindingRevokeMembership 因空间成员资格失效（被移出工作区）连带撤销。
	IMBindingRevokeMembership = "membership_changed"
)

// IMUserBinding 是一条生效/已撤销的 IM 用户 ↔ 账号绑定（按工作区）。
type IMUserBinding struct {
	ID           string         `json:"id"            gorm:"type:varchar(36);primaryKey"`
	TenantID     uint64         `json:"tenant_id"     gorm:"not null;index"`
	Platform     string         `json:"platform"      gorm:"type:varchar(20);not null"`
	IMUserID     string         `json:"im_user_id"    gorm:"type:varchar(128);not null"`
	UserID       string         `json:"user_id"       gorm:"type:varchar(36);not null;index"`
	ChannelID    string         `json:"channel_id"    gorm:"type:varchar(36);not null;default:''"`
	Status       string         `json:"status"        gorm:"type:varchar(16);not null;default:'active'"`
	BoundAt      time.Time      `json:"bound_at"`
	RevokedAt    *time.Time     `json:"revoked_at"`
	RevokeReason string         `json:"revoke_reason" gorm:"type:varchar(32);not null;default:''"`
	CreatedAt    time.Time      `json:"created_at"`
	UpdatedAt    time.Time      `json:"updated_at"`
	DeletedAt    gorm.DeletedAt `json:"-"             gorm:"index"`
}

func (IMUserBinding) TableName() string { return "im_user_bindings" }

// IMBindingCode 是一次性绑定码（只存哈希）。
type IMBindingCode struct {
	ID         string     `json:"id"          gorm:"type:varchar(36);primaryKey"`
	CodeHash   string     `json:"-"           gorm:"type:varchar(64);not null"`
	TenantID   uint64     `json:"tenant_id"   gorm:"not null;index"`
	UserID     string     `json:"user_id"     gorm:"type:varchar(36);not null;index"`
	ExpiresAt  time.Time  `json:"expires_at"  gorm:"not null"`
	Attempts   int        `json:"attempts"    gorm:"not null;default:0"`
	ConsumedAt *time.Time `json:"consumed_at"`
	CreatedAt  time.Time  `json:"created_at"`
}

func (IMBindingCode) TableName() string { return "im_binding_codes" }
