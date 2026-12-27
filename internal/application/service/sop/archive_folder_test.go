package sop

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/types"
)

// 事项运行归档子文件夹：事项编号 + 标题 + 运行日期。
func TestItemArchiveFolderName(t *testing.T) {
	runAt := time.Date(2026, 12, 27, 9, 30, 0, 0, time.Local)
	require.Equal(t, "PJ2-3 知识库笔记 2026-12-27",
		itemArchiveFolderName(&types.SopItem{No: "PJ2-3", Title: "知识库笔记"}, runAt))

	// 标题里的路径分隔符/控制字符不得把文件夹拆成多层或带入非法字符。
	require.Equal(t, "PJ2-4 A B C D 2026-12-27",
		itemArchiveFolderName(&types.SopItem{No: "PJ2-4", Title: "A/B\\C\nD"}, runAt))

	// 超长标题截断，但日期必须保留，且单段不超过知识库上限。
	long := &types.SopItem{No: "PJ2-5", Title: strings.Repeat("长", 100)}
	got := itemArchiveFolderName(long, runAt)
	require.True(t, strings.HasPrefix(got, "PJ2-5 长"))
	require.True(t, strings.HasSuffix(got, " 2026-12-27"))
	require.LessOrEqual(t, len(got), types.MaxKnowledgeFolderSegmentLength)

	// 缺编号或标题时降级拼接。
	require.Equal(t, "2026-12-27", itemArchiveFolderName(&types.SopItem{}, runAt))
	require.Equal(t, "", itemArchiveFolderName(nil, runAt))
}
