package repository

import (
	"context"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

// SopSessionLister 是 SOP 事项详情「会话」tab 的专用查询：按 description 前缀
// 找该事项下的分析会话与节点会话。
//
// 单独成类型而不扩 SessionService/SessionRepository 接口：会话服务是全局共享面，
// 为一个展示分组去改它的接口，会让所有桩实现（测试里的几十处）跟着改；这里只读
// sessions 表，用窄接口注入给 ItemService 即可。
type SopSessionLister struct{ db *gorm.DB }

// NewSopSessionLister 构造 SOP 会话查询器。
func NewSopSessionLister(db *gorm.DB) *SopSessionLister { return &SopSessionLister{db: db} }

// ListByDescriptionPrefix 按 (租户, 描述前缀) 列会话；userID 非空时按
// 「本人 + 无主（历史/系统建的）会话」收口，与仓库列表口径一致。
func (l *SopSessionLister) ListByDescriptionPrefix(
	ctx context.Context, tenantID uint64, userID, prefix string,
) ([]*types.Session, error) {
	prefix = strings.TrimSpace(prefix)
	if l == nil || l.db == nil || tenantID == 0 || prefix == "" {
		return nil, nil
	}
	q := l.db.WithContext(ctx).
		Where("tenant_id = ? AND kind = '' AND description LIKE ? ESCAPE ?", tenantID,
			escapeLikeKeyword(prefix)+"%", likeEscapeChar)
	if strings.TrimSpace(userID) != "" {
		q = q.Where("(user_id = ? OR user_id IS NULL OR user_id = '')", userID)
	}
	var list []*types.Session
	if err := q.Order("updated_at DESC").Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}
