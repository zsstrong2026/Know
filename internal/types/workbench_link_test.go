package types

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/require"
)

func TestWorkbenchExplicitLinkValid(t *testing.T) {
	cases := []struct {
		name string
		link WorkbenchExplicitLink
		want bool
	}{
		{
			name: "整篇链接合法",
			link: WorkbenchExplicitLink{SourceBlockID: "b1", TargetItemID: "t1", AnchorType: WorkbenchAnchorItem},
			want: true,
		},
		{
			name: "标题锚点合法",
			link: WorkbenchExplicitLink{SourceBlockID: "b1", TargetItemID: "t1", AnchorType: WorkbenchAnchorHeading, AnchorID: "h1"},
			want: true,
		},
		{
			name: "缺来源块",
			link: WorkbenchExplicitLink{SourceBlockID: " ", TargetItemID: "t1", AnchorType: WorkbenchAnchorItem},
			want: false,
		},
		{
			name: "缺目标条目",
			link: WorkbenchExplicitLink{SourceBlockID: "b1", TargetItemID: "", AnchorType: WorkbenchAnchorItem},
			want: false,
		},
		{
			name: "锚点类型非法",
			link: WorkbenchExplicitLink{SourceBlockID: "b1", TargetItemID: "t1", AnchorType: "block"},
			want: false,
		},
		{
			name: "标题锚点缺块ID",
			link: WorkbenchExplicitLink{SourceBlockID: "b1", TargetItemID: "t1", AnchorType: WorkbenchAnchorHeading},
			want: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, tc.link.Valid())
		})
	}
}

func TestTruncateWorkbenchLinkContext(t *testing.T) {
	require.Equal(t, "前后空白", TruncateWorkbenchLinkContext("  "+"  前后空白  "+"\n"))

	exact := strings.Repeat("中", WorkbenchLinkContextMaxRunes)
	require.Equal(t, exact, TruncateWorkbenchLinkContext(exact))

	over := strings.Repeat("中", WorkbenchLinkContextMaxRunes+30)
	got := TruncateWorkbenchLinkContext(over)
	require.Equal(t, WorkbenchLinkContextMaxRunes, utf8.RuneCountInString(got))
	require.True(t, utf8.ValidString(got))
	require.Equal(t, strings.Repeat("中", WorkbenchLinkContextMaxRunes), got)
}

func TestSaveWorkbenchContentRequestLinksNilSemantics(t *testing.T) {
	// 字段缺失 → nil（不改库）；显式空数组 → 非 nil 空切片（清空）。
	var absent SaveWorkbenchContentRequest
	require.NoError(t, json.Unmarshal([]byte(`{"client_id":"c1","base_version":0,"editor_schema_version":1}`), &absent))
	require.Nil(t, absent.Links)
	require.Nil(t, absent.Headings)

	var empty SaveWorkbenchContentRequest
	require.NoError(t, json.Unmarshal([]byte(`{"client_id":"c1","base_version":0,"editor_schema_version":1,"links":[],"headings":[]}`), &empty))
	require.NotNil(t, empty.Links)
	require.NotNil(t, empty.Headings)
	require.Len(t, empty.Links, 0)
	require.Len(t, empty.Headings, 0)

	var withData SaveWorkbenchContentRequest
	body := `{"client_id":"c1","base_version":1,"editor_schema_version":1,
		"links":[{"source_block_id":"b1","target_item_id":"t1","anchor_type":"heading","anchor_id":"h1","context":"详见告警阈值"}],
		"headings":[{"id":"h1","text":"告警阈值"}]}`
	require.NoError(t, json.Unmarshal([]byte(body), &withData))
	require.Len(t, withData.Links, 1)
	require.Equal(t, "t1", withData.Links[0].TargetItemID)
	require.Equal(t, WorkbenchAnchorHeading, withData.Links[0].AnchorType)
	require.Len(t, withData.Headings, 1)
	require.Equal(t, "告警阈值", withData.Headings[0].Text)
}

func TestWorkbenchBacklinkJSONOmitsEmptyLinkFields(t *testing.T) {
	mention, err := json.Marshal(WorkbenchBacklink{ID: "src-1", Title: "来源", Kind: WorkbenchKindCanvas})
	require.NoError(t, err)
	require.NotContains(t, string(mention), "link_kind")
	require.NotContains(t, string(mention), "context_snippet")

	explicit, err := json.Marshal(WorkbenchBacklink{
		ID: "src-1", Title: "来源", Kind: WorkbenchKindCanvas,
		LinkKind: WorkbenchLinkKindExplicit, ContextSnippet: "详见规范", AnchorType: WorkbenchAnchorItem,
	})
	require.NoError(t, err)
	require.Contains(t, string(explicit), `"link_kind":"explicit"`)
	require.Contains(t, string(explicit), `"context_snippet":"详见规范"`)
}
