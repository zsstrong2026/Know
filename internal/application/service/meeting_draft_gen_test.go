package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestParseItemDraftSpecsCompat 兼容代码块包裹、过滤空标题、优先级兜底与两级父项约束。
func TestParseItemDraftSpecsCompat(t *testing.T) {
	content := "```json\n" + `{
		"items": [
			{"title": "  梳理登录改造范围  ", "priority": "P9"},
			{"title": "", "priority": "P0"},
			{"title": "补齐单测", "priority": "P1", "parent_seq": 1},
			{"title": "接入监控", "priority": "P0", "parent_seq": 2}
		]
	}` + "\n```"
	specs, err := parseItemDraftSpecs(content)
	require.NoError(t, err)
	require.Len(t, specs, 3)
	require.Equal(t, "梳理登录改造范围", specs[0].Title)
	require.Equal(t, "P2", specs[0].Priority, "非法优先级回退 P2")
	// 空标题项被丢弃后重排 seq：第二条（原第三条）的父项 seq=1 仍指向顶层，保留
	require.Equal(t, 1, specs[1].ParentSeq)
	// 原第四条父项 seq=2 指向已变成子项的条目，按顶层处理
	require.Equal(t, 0, specs[2].ParentSeq)
}

func TestParseItemDraftSpecsErrors(t *testing.T) {
	_, err := parseItemDraftSpecs("不是 JSON")
	require.ErrorIs(t, err, ErrItemDraftParse)

	_, err = parseItemDraftSpecs(`{"items": [{"title": "  "}]}`)
	require.ErrorIs(t, err, ErrItemDraftEmpty)
}
