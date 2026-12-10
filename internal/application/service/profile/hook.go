package profile

import (
	"context"
	"strings"
)

// OwnerFromSubject 把记忆 subject 标识（web_user:<uid>）解析成画像 owner（纯 uid）。
// 非 web_user 主体（如 im_user、system）返回空串：画像只服务真实登录用户。
func OwnerFromSubject(subjectID string) string {
	subjectID = strings.TrimSpace(subjectID)
	prefix := "web_user:"
	if !strings.HasPrefix(subjectID, prefix) {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(subjectID, prefix))
}

// DirtyMarkable 是来源侧接入画像刷新所需的窄能力（MarkDirty）。
// *Service 满足它；来源包持有该接口，nil 时调用为 no-op。
type DirtyMarkable interface {
	MarkDirty(ctx context.Context, tenantID uint64, ownerID, source string) error
}

// MarkDirtyIfBound 是来源侧的安全调用：服务为 nil 或 owner 为空时静默跳过。
// 供记忆/洞察/行为三处复用，避免每处重复判空。
func MarkDirtyIfBound(
	ctx context.Context, svc DirtyMarkable, tenantID uint64, subjectOrOwner, source string,
) {
	if svc == nil || ownerEmpty(subjectOrOwner) {
		return
	}
	owner := OwnerFromSubject(subjectOrOwner)
	if owner == "" {
		owner = subjectOrOwner // 已是纯 owner（洞察/行为侧传 userID）
	}
	_ = svc.MarkDirty(ctx, tenantID, owner, source)
}

func ownerEmpty(s string) bool { return strings.TrimSpace(s) == "" }
