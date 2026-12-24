package sop

import (
	"context"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// itemScheduleOwnerUser 取事项侧的运行归属人：定时负责人 → 负责人 → 创建者。
// 空值与系统占位账号（system）都跳过，找不到返回空串。
func itemScheduleOwnerUser(it *types.SopItem) string {
	if it == nil {
		return ""
	}
	for _, raw := range []string{it.ScheduleOwner, it.Owner, it.CreatedBy} {
		if u := strings.TrimSpace(raw); u != "" && u != systemTriggerUser {
			return u
		}
	}
	return ""
}

// RunOwnerUserID 解析一次运行的通知/归属收件人：
// 非系统创建的运行归创建者本人；system 占位（SOP 任务 / 定时派发）回落事项归属人，
// 避免通知与 Myra 记录落到不存在的 system 账号上。
func RunOwnerUserID(
	ctx context.Context, items interfaces.SopItemRepository, run *types.SopRun,
) string {
	if run == nil {
		return ""
	}
	if u := strings.TrimSpace(run.CreatedBy); u != "" && u != systemTriggerUser {
		return u
	}
	if items == nil || strings.TrimSpace(run.ItemID) == "" {
		return ""
	}
	it, err := items.GetByID(ctx, run.TenantID, run.ItemID)
	if err != nil || it == nil {
		return ""
	}
	return itemScheduleOwnerUser(it)
}
