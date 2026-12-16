package repository

import (
	"context"
	"fmt"

	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
)

// 编译期断言：知识库引用清理必须满足接口契约。
var _ interfaces.SopKBRefCleaner = (*SopKBRefRepo)(nil)

// SopKBRefRepo 负责知识库删除后的 SOP 侧引用清理（跨项目 / 事项 / 产物三张表）。
// kb_id 是全局唯一的 UUID，因此这里不需要再带 tenant_id 条件。
type SopKBRefRepo struct{ db *gorm.DB }

// NewSopKBRefRepo 构造知识库引用清理仓储。
func NewSopKBRefRepo(db *gorm.DB) *SopKBRefRepo { return &SopKBRefRepo{db: db} }

// DetachKB 在事务内清空指向 kbID 的绑定：
//
//   - 项目：kb_id / kb_owner 归零、简报水位与文档 id 一并清掉，下次绑定后会重渲染；
//   - 事项：清掉事项级 KB 覆盖，回落到项目级（此时也为空，即不检索）；
//   - 产物：清掉 kb_id / knowledge_id / ingested_at，退回「未入库」，避免显示已归档但其实文档已随库删除。
//
// 任一表更新失败整体回滚，避免项目与产物处于半清理状态。
func (r *SopKBRefRepo) DetachKB(ctx context.Context, kbID string) error {
	if kbID == "" {
		return nil
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(
			`UPDATE sop_projects
			    SET kb_id = '', kb_owner = '', brief_knowledge_id = '', brief_rendered_seq = 0
			  WHERE kb_id = ?`, kbID,
		).Error; err != nil {
			return fmt.Errorf("解绑项目知识库失败：%w", err)
		}
		if err := tx.Exec(`UPDATE sop_items SET kb_id = '' WHERE kb_id = ?`, kbID).Error; err != nil {
			return fmt.Errorf("解绑事项知识库失败：%w", err)
		}
		if err := tx.Exec(
			`UPDATE sop_artifacts
			    SET kb_id = '', knowledge_id = '', ingested_at = NULL
			  WHERE kb_id = ?`, kbID,
		).Error; err != nil {
			return fmt.Errorf("重置产物归档状态失败：%w", err)
		}
		return nil
	})
}
