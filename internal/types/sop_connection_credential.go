package types

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/utils"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// ---- 连接凭据（确定性外部动作用，租户级共用）----

// 连接凭据类型。
const (
	SopConnCredBearer = "bearer"
	SopConnCredAPIKey = "api_key"
	SopConnCredBasic  = "basic"
)

// ErrInvalidSopConnectionCredential 连接凭据入参非法。
var ErrInvalidSopConnectionCredential = errors.New("sop connection credential: invalid")

// SopConnectionCredential 外部动作连接凭据（租户内共用，不再绑定单个用户）。
//
// Secret 加密落库（与 CLI 凭据同款 AES-GCM + 宽松解密）；json:"-" 保证明文永不出网。
type SopConnectionCredential struct {
	ID         string         `gorm:"type:varchar(36);primaryKey" json:"id"`
	TenantID   uint64         `gorm:"index" json:"-"`
	Name       string         `gorm:"type:varchar(200);not null" json:"name"`
	Kind       string         `gorm:"type:varchar(16);not null" json:"kind"` // bearer | api_key | basic
	HeaderName string         `gorm:"type:varchar(100)" json:"header_name,omitempty"`
	Username   string         `gorm:"type:varchar(200)" json:"username,omitempty"`
	BaseURL    string         `gorm:"type:varchar(500)" json:"base_url,omitempty"`
	Secret     string         `gorm:"type:text" json:"-"`
	CreatedAt  time.Time      `json:"created_at"`
	UpdatedAt  time.Time      `json:"updated_at"`
	DeletedAt  gorm.DeletedAt `gorm:"index" json:"-"`
}

func (SopConnectionCredential) TableName() string { return "sop_connection_credentials" }

func (c *SopConnectionCredential) BeforeCreate(_ *gorm.DB) error {
	if c.ID == "" {
		c.ID = uuid.NewString()
	}
	now := time.Now()
	if c.CreatedAt.IsZero() {
		c.CreatedAt = now
	}
	if c.UpdatedAt.IsZero() {
		c.UpdatedAt = now
	}
	return nil
}

// BeforeSave 把明文 Secret 加密后写列（与 CLI 凭据同款；已带 enc:v1: 前缀原样返回）。
func (c *SopConnectionCredential) BeforeSave(tx *gorm.DB) error {
	if c.Secret == "" {
		return nil
	}
	key := utils.GetAESKey()
	if key == nil {
		return nil
	}
	encrypted, err := utils.EncryptAESGCM(c.Secret, key)
	if err != nil {
		return fmt.Errorf("encrypt sop_connection_credentials.secret: %w", err)
	}
	tx.Statement.SetColumn("secret", encrypted)
	return nil
}

// AfterFind 宽松解密：失败按「未配置」处理，不拖垮整表读取。
func (c *SopConnectionCredential) AfterFind(_ *gorm.DB) error {
	if plain, ok := utils.DecryptStoredSecretLenient(c.Secret); ok {
		c.Secret = plain
	} else {
		c.Secret = ""
	}
	return nil
}

// AfterSave 把内存里的密文换回明文（与 SopCLICredential 同口径）。
func (c *SopConnectionCredential) AfterSave(_ *gorm.DB) error {
	return c.AfterFind(nil)
}

// ValidateSopConnectionCredential 校验连接凭据字段。
func ValidateSopConnectionCredential(c *SopConnectionCredential) error {
	if c == nil {
		return fmt.Errorf("%w: config is required", ErrInvalidSopConnectionCredential)
	}
	c.Name = strings.TrimSpace(c.Name)
	c.Kind = strings.TrimSpace(c.Kind)
	c.HeaderName = strings.TrimSpace(c.HeaderName)
	c.Username = strings.TrimSpace(c.Username)
	c.BaseURL = strings.TrimSpace(c.BaseURL)
	if c.Name == "" {
		return fmt.Errorf("%w: 请填写凭据名称", ErrInvalidSopConnectionCredential)
	}
	switch c.Kind {
	case SopConnCredBearer, SopConnCredAPIKey, SopConnCredBasic:
	default:
		return fmt.Errorf("%w: 未知的凭据类型 %q（可选 bearer / api_key / basic）", ErrInvalidSopConnectionCredential, c.Kind)
	}
	if c.Kind == SopConnCredBasic && c.Username == "" {
		return fmt.Errorf("%w: Basic 凭据需要填写用户名", ErrInvalidSopConnectionCredential)
	}
	return nil
}
