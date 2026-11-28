package insight

import (
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
)

// 模型返回的草稿要能容忍脏字段：空名称回退需求描述，空维度补默认值。
func TestBuildSuggestedThemeFallsBack(t *testing.T) {
	draft := buildSuggestedTheme(suggestOutput{}, "我在做取舍时真正看重什么，说的和做的有没有差别")
	if draft.Name == "" || !strings.HasPrefix(draft.Name, "我在做取舍") {
		t.Fatalf("name should fall back to requirement, got %q", draft.Name)
	}
	if len(draft.Dimensions) != 1 || draft.Dimensions[0].Name != "核心结论" {
		t.Fatalf("empty dimensions should fall back to one default, got %+v", draft.Dimensions)
	}
	if draft.Dimensions[0].Scale != "0-100" {
		t.Fatalf("scale should default to 0-100, got %q", draft.Dimensions[0].Scale)
	}
}

// 维度数量超过 8 个时截断，空名或超长名直接丢弃，scale 缺省补 0-100。
func TestBuildSuggestedThemeLimitsDimensions(t *testing.T) {
	dims := make([]types.InsightDimension, 0, 12)
	for i := 0; i < 12; i++ {
		dims = append(dims, types.InsightDimension{Name: strings.Repeat("维", i+1)})
	}
	dims = append(dims, types.InsightDimension{Name: ""})
	draft := buildSuggestedTheme(suggestOutput{
		Name:       "决策复盘",
		Dimensions: dims,
	}, "任意需求")
	if len(draft.Dimensions) != 8 {
		t.Fatalf("dimensions should be capped at 8, got %d", len(draft.Dimensions))
	}
	for _, dim := range draft.Dimensions {
		if dim.Name == "" || dim.Scale != "0-100" {
			t.Fatalf("unexpected dimension: %+v", dim)
		}
	}
}
