package sop

import (
	"context"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// ItemArchiveFolder 返回事项运行产物归档到知识库时使用的子文件夹路径：
// 「事项编号 事项标题 YYYY-MM-DD」（日期取运行创建日期，按本地时区）。
// 非事项运行或事项读取失败时返回空串，归档保持落在知识库根目录。
func ItemArchiveFolder(
	ctx context.Context, items interfaces.SopItemRepository, run *types.SopRun,
) string {
	if items == nil || run == nil || strings.TrimSpace(run.ItemID) == "" {
		return ""
	}
	item, err := items.GetByID(ctx, run.TenantID, run.ItemID)
	if err != nil || item == nil {
		return ""
	}
	return itemArchiveFolderName(item, run.CreatedAt)
}

// itemArchiveFolderName 拼接单层文件夹名，并保证不超过知识库单段长度上限：
// 先给日期留位再截短标题，避免超长标题把日期挤出文件夹名。
func itemArchiveFolderName(item *types.SopItem, runAt time.Time) string {
	if item == nil {
		return ""
	}
	if runAt.IsZero() {
		runAt = time.Now()
	}
	date := runAt.In(time.Local).Format("2006-01-02")
	no := sanitizeArchiveFolderSegment(item.No)
	title := sanitizeArchiveFolderSegment(item.Title)

	prefixBytes := 0
	if no != "" {
		prefixBytes = len(no) + 1
	}
	maxTitleBytes := types.MaxKnowledgeFolderSegmentLength - prefixBytes - 1 - len(date)
	title = truncateUTF8Bytes(title, maxTitleBytes)

	parts := make([]string, 0, 3)
	if no != "" {
		parts = append(parts, no)
	}
	if title != "" {
		parts = append(parts, title)
	}
	parts = append(parts, date)
	return types.NormalizeKnowledgeFolderPath(strings.Join(parts, " "))
}

// sanitizeArchiveFolderSegment 把任意标题清理成单层文件夹名：分隔符与控制字符换成空格，
// 折叠空白并去掉末尾的点/空格（与 NormalizeKnowledgeFolderPath 的口径一致）。
func sanitizeArchiveFolderSegment(raw string) string {
	var b strings.Builder
	for _, r := range raw {
		if r == '/' || r == '\\' || unicode.IsControl(r) {
			b.WriteRune(' ')
			continue
		}
		b.WriteRune(r)
	}
	return strings.TrimRight(strings.Join(strings.Fields(b.String()), " "), ". ")
}

// truncateUTF8Bytes 按字节上限截断字符串并回退到完整 rune 边界。
func truncateUTF8Bytes(s string, maxBytes int) string {
	if maxBytes <= 0 || s == "" {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return strings.TrimSpace(s[:cut])
}
