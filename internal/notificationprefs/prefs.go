// Package notificationprefs 提供两项与主动通知相关的窄能力：
//   - 读取用户在某工作区的通知分类开关（存于 users.preferences 的 JSON 列）；
//   - 写站内通知并做幂等去重（同一来源、同一文案只落一条）。
//
// 独立成包的原因：待办提醒（workbench）、审批巡检（sop）与自动化（service）
// 都需要这两件事，但又不能互相 import；本包只依赖 types 与 gorm，无环。
package notificationprefs

import (
	"context"
	"strconv"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

// Service 同时实现偏好读取与站内通知写入，依赖只需要一个 *gorm.DB。
type Service struct {
	db *gorm.DB
}

// New 构造 Service；db 为空时所有方法退化为「默认开启 / 不写入」。
func New(db *gorm.DB) *Service {
	return &Service{db: db}
}

// Enabled 报告用户是否开启了某类通知。缺省（没配过、用户不存在、读取失败）
// 一律视为开启，保证新增开关不会悄悄关掉存量用户的通知。
func (s *Service) Enabled(ctx context.Context, tenantID uint64, userID string, category types.NotificationCategory) bool {
	if s == nil || s.db == nil || tenantID == 0 || userID == "" {
		return true
	}
	var user types.User
	if err := s.db.WithContext(ctx).Select("preferences").Where("id = ?", userID).First(&user).Error; err != nil {
		return true
	}
	prefs := user.Preferences.NotificationPrefsByTenant[strconv.FormatUint(tenantID, 10)]
	return prefs.IsEnabled(category)
}

// NotifyOnce 写一条站内通知；同一（租户、用户、类型、来源、标题、正文）已存在时跳过。
// 去重口径与微信推送一致（文案摘要参与），因此多副本重跑巡检不会重复打扰，
// 而重新排期后文案变化的新提醒仍能正常落库。
func (s *Service) NotifyOnce(ctx context.Context, n *types.Notification) {
	if s == nil || s.db == nil || n == nil || n.TenantID == 0 || n.UserID == "" || n.Kind == "" {
		return
	}
	// 与 NotificationService.Notify 保持同样的截断口径，去重查询才能命中已落库的行。
	if r := []rune(n.Title); len(r) > 250 {
		n.Title = string(r[:250]) + "…"
	}
	if r := []rune(n.Body); len(r) > 2000 {
		n.Body = string(r[:2000]) + "…"
	}
	var count int64
	err := s.db.WithContext(ctx).Model(&types.Notification{}).
		Where("tenant_id = ? AND user_id = ? AND kind = ? AND source_type = ? AND source_id = ? AND title = ? AND body = ?",
			n.TenantID, n.UserID, n.Kind, n.SourceType, n.SourceID, n.Title, n.Body).
		Count(&count).Error
	if err == nil && count > 0 {
		return
	}
	if err := s.db.WithContext(context.WithoutCancel(ctx)).Create(n).Error; err != nil {
		logger.Warnf(ctx, "[notification] 写入站内通知失败: kind=%s tenant=%d user=%s err=%v",
			n.Kind, n.TenantID, n.UserID, err)
	}
}
