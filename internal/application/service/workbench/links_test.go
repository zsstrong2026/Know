package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func callsOfKind(repo *stubWorkbenchRepo, kind string) []linkReplaceCall {
	out := make([]linkReplaceCall, 0)
	for _, c := range repo.linkReplaces {
		if c.Kind == kind {
			out = append(out, c)
		}
	}
	return out
}

func explicitLink(block, target, anchorType, anchorID, context string) types.WorkbenchExplicitLink {
	return types.WorkbenchExplicitLink{
		SourceBlockID: block, TargetItemID: target,
		AnchorType: anchorType, AnchorID: anchorID, Context: context,
	}
}

func TestSyncItemLinks_ExplicitValidDedupesAndTruncatesContext(t *testing.T) {
	repo := newStubRepo()
	svc := NewService(repo)
	long := strings.Repeat("中", types.WorkbenchLinkContextMaxRunes+20)
	req := types.SaveWorkbenchContentRequest{
		Links: []types.WorkbenchExplicitLink{
			explicitLink("b1", "t1", types.WorkbenchAnchorItem, "", "  "+long+"  "),
			// 同块同目标重复 → 合并
			explicitLink("b1", "t1", types.WorkbenchAnchorItem, "", "重复"),
			explicitLink("b2", "t2", types.WorkbenchAnchorHeading, "h-1", "参见小节"),
			// 非法项静默丢弃
			explicitLink("b3", "t3", "block", "", ""),
			explicitLink("", "t4", types.WorkbenchAnchorItem, "", ""),
			explicitLink("b4", "t5", types.WorkbenchAnchorHeading, "", ""),
		},
	}

	svc.syncItemLinks(newTestContext(), 1, "user-a", "item-1", req, true)

	explicit := callsOfKind(repo, types.WorkbenchLinkKindExplicit)
	require.Len(t, explicit, 1)
	targets := explicit[0].Targets
	require.Len(t, targets, 2, "重复与非法项应被过滤")
	assert.Equal(t, "t1", targets[0].TargetID)
	assert.Equal(t, types.WorkbenchAnchorItem, targets[0].AnchorType)
	require.Len(t, []rune(targets[0].ContextSnippet), types.WorkbenchLinkContextMaxRunes)
	assert.Equal(t, "b1", targets[0].SourceBlockID)
	assert.Equal(t, "t2", targets[1].TargetID)
	assert.Equal(t, types.WorkbenchAnchorHeading, targets[1].AnchorType)
	assert.Equal(t, "h-1", targets[1].AnchorID)
	assert.Equal(t, "参见小节", targets[1].ContextSnippet)
}

func TestSyncItemLinks_DropsInactiveTargets(t *testing.T) {
	repo := newStubRepo()
	repo.activeTargets = map[string]bool{"t1": true}
	svc := NewService(repo)
	req := types.SaveWorkbenchContentRequest{
		Links: []types.WorkbenchExplicitLink{
			explicitLink("b1", "t1", types.WorkbenchAnchorItem, "", ""),
			explicitLink("b2", "gone", types.WorkbenchAnchorItem, "", ""),
		},
	}

	svc.syncItemLinks(newTestContext(), 1, "user-a", "item-1", req, true)

	explicit := callsOfKind(repo, types.WorkbenchLinkKindExplicit)
	require.Len(t, explicit, 1)
	require.Len(t, explicit[0].Targets, 1)
	assert.Equal(t, "t1", explicit[0].Targets[0].TargetID)
}

func TestSyncItemLinks_NilPreservesExplicitEmptyClears(t *testing.T) {
	repo := newStubRepo()
	svc := NewService(repo)

	// nil：旧客户端不改显式链接，只重算提及
	svc.syncItemLinks(newTestContext(), 1, "user-a", "item-1",
		types.SaveWorkbenchContentRequest{TextContent: "正文"}, true)
	assert.Empty(t, callsOfKind(repo, types.WorkbenchLinkKindExplicit))
	require.Len(t, callsOfKind(repo, types.WorkbenchLinkKindMention), 1)

	// 空数组：清空显式链接
	repo.linkReplaces = nil
	svc.syncItemLinks(newTestContext(), 1, "user-a", "item-1",
		types.SaveWorkbenchContentRequest{Links: []types.WorkbenchExplicitLink{}}, true)
	explicit := callsOfKind(repo, types.WorkbenchLinkKindExplicit)
	require.Len(t, explicit, 1)
	assert.Empty(t, explicit[0].Targets)
}

func TestSyncItemLinks_DedupesMentionAgainstExplicit(t *testing.T) {
	repo := newStubRepo()
	repo.mentionIDs = []string{"t1", "t2", "t3"}
	svc := NewService(repo)
	req := types.SaveWorkbenchContentRequest{
		TextContent: "提到 t1 t2 t3",
		Links: []types.WorkbenchExplicitLink{
			explicitLink("b1", "t1", types.WorkbenchAnchorItem, "", ""),
		},
	}

	svc.syncItemLinks(newTestContext(), 1, "user-a", "item-1", req, true)

	mention := callsOfKind(repo, types.WorkbenchLinkKindMention)
	require.Len(t, mention, 1)
	ids := make([]string, 0, len(mention[0].Targets))
	for _, tg := range mention[0].Targets {
		ids = append(ids, tg.TargetID)
		assert.Equal(t, types.WorkbenchLinkKindMention, tg.LinkKind)
	}
	assert.Equal(t, []string{"t2", "t3"}, ids, "已被显式链接覆盖的目标不得在提及组重复")
}

func TestSyncItemLinks_DisabledSkipsExplicit(t *testing.T) {
	repo := newStubRepo()
	svc := NewService(repo)
	req := types.SaveWorkbenchContentRequest{
		Links: []types.WorkbenchExplicitLink{
			explicitLink("b1", "t1", types.WorkbenchAnchorItem, "", ""),
		},
	}

	svc.syncItemLinks(newTestContext(), 1, "user-a", "item-1", req, false)

	assert.Empty(t, callsOfKind(repo, types.WorkbenchLinkKindExplicit), "门禁关闭时不得改写显式链接")
	require.Len(t, callsOfKind(repo, types.WorkbenchLinkKindMention), 1, "提及仍照旧重算")
}

func TestSyncItemLinks_FailuresDoNotClearExistingLinks(t *testing.T) {
	// 目标校验失败：保留既有显式行，提及照常
	repo := newStubRepo()
	repo.activeErr = errors.New("db down")
	svc := NewService(repo)
	svc.syncItemLinks(newTestContext(), 1, "user-a", "item-1", types.SaveWorkbenchContentRequest{
		TextContent: "正文",
		Links: []types.WorkbenchExplicitLink{
			explicitLink("b1", "t1", types.WorkbenchAnchorItem, "", ""),
		},
	}, true)
	assert.Empty(t, callsOfKind(repo, types.WorkbenchLinkKindExplicit))
	require.Len(t, callsOfKind(repo, types.WorkbenchLinkKindMention), 1)

	// 提及扫描失败：保留既有提及行
	repo2 := newStubRepo()
	repo2.mentionErr = errors.New("scan failed")
	svc2 := NewService(repo2)
	svc2.syncItemLinks(newTestContext(), 1, "user-a", "item-1",
		types.SaveWorkbenchContentRequest{TextContent: "正文"}, true)
	assert.Empty(t, callsOfKind(repo2, types.WorkbenchLinkKindMention))
}

func TestSyncItemLinks_TruncatesToMax(t *testing.T) {
	repo := newStubRepo()
	svc := NewService(repo)
	links := make([]types.WorkbenchExplicitLink, 0, types.WorkbenchExplicitLinksMax+5)
	for i := 0; i < types.WorkbenchExplicitLinksMax+5; i++ {
		links = append(links, explicitLink(
			"b"+strings.Repeat("x", i+1), "t"+strings.Repeat("y", i+1),
			types.WorkbenchAnchorItem, "", ""))
	}
	svc.syncItemLinks(newTestContext(), 1, "user-a", "item-1",
		types.SaveWorkbenchContentRequest{Links: links}, true)
	explicit := callsOfKind(repo, types.WorkbenchLinkKindExplicit)
	require.Len(t, explicit, 1)
	assert.Len(t, explicit[0].Targets, types.WorkbenchExplicitLinksMax)
}

func TestSyncHeadingIndex_NilEmptyTruncateAndLimits(t *testing.T) {
	repo := newStubRepo()
	svc := NewService(repo)

	// nil：不改（调用方在 SaveContent 里已判断；直接调用约定为显式传入数组）
	svc.syncHeadingIndex(newTestContext(), 1, "user-a", "item-1", nil)
	require.Equal(t, 1, repo.headingUpdateCount)
	assert.Equal(t, "[]", repo.headingIndex, "空数组应覆盖为 []")

	// 过滤空 ID、截断超长标题与超量条目
	headings := make([]types.WorkbenchHeadingRef, 0, types.WorkbenchHeadingIndexMax+3)
	headings = append(headings, types.WorkbenchHeadingRef{ID: " ", Text: "无 ID"})
	longTitle := strings.Repeat("题", types.WorkbenchHeadingTitleMaxRunes+10)
	headings = append(headings, types.WorkbenchHeadingRef{ID: "h-1", Text: "  " + longTitle + "  "})
	for i := 0; i < types.WorkbenchHeadingIndexMax+2; i++ {
		headings = append(headings, types.WorkbenchHeadingRef{ID: "h" + strings.Repeat("a", i+1), Text: "t"})
	}
	svc.syncHeadingIndex(newTestContext(), 1, "user-a", "item-1", headings)

	var got []types.WorkbenchHeadingRef
	require.NoError(t, json.Unmarshal([]byte(repo.headingIndex), &got))
	require.Len(t, got, types.WorkbenchHeadingIndexMax)
	assert.Equal(t, "h-1", got[0].ID)
	require.Len(t, []rune(got[0].Text), types.WorkbenchHeadingTitleMaxRunes)
}

func TestResolveLinks_ItemsAnchorsAndHeadings(t *testing.T) {
	repo := newStubRepo()
	repo.activeItems = []*types.WorkbenchItem{
		{ID: "item-a", Title: "设备规范", Kind: types.WorkbenchKindCanvas},
		{ID: "item-b", Title: "拓扑图", Kind: types.WorkbenchKindCanvas},
	}
	repo.headingIndexes = map[string]string{
		"item-b": `[{"id":"h-1","text":"告警阈值"},{"id":"h-2","text":"总则"}]`,
	}
	svc := NewService(repo)

	res, err := svc.ResolveLinks(newTestContext(), types.ResolveWorkbenchLinksRequest{
		ItemIDs: []string{"item-a", "item-b", "missing"},
		Anchors: []types.WorkbenchAnchorRef{
			{ItemID: "item-b", AnchorID: "h-1"},
			{ItemID: "item-b", AnchorID: "nope"},
			{ItemID: "missing", AnchorID: "h-1"},
		},
		IncludeHeadingsFor: []string{"item-b", "item-a"},
	})
	require.NoError(t, err)
	require.Len(t, res.Items, 3)
	assert.True(t, res.Items[0].Exists)
	assert.Equal(t, "设备规范", res.Items[0].Title)
	assert.Empty(t, res.Items[0].Headings)
	assert.True(t, res.Items[1].Exists)
	require.Len(t, res.Items[1].Headings, 2)
	assert.Equal(t, "告警阈值", res.Items[1].Headings[0].Text)
	assert.False(t, res.Items[2].Exists, "不存在的目标逐项返回 exists=false")
	assert.Empty(t, res.Items[2].Title, "不存在的目标不得泄露标题")

	require.Len(t, res.Anchors, 3)
	assert.True(t, res.Anchors[0].Exists)
	assert.Equal(t, "告警阈值", res.Anchors[0].Title)
	assert.False(t, res.Anchors[1].Exists, "标题块不存在")
	assert.False(t, res.Anchors[2].Exists, "目标条目不存在")
}

func TestResolveLinks_TruncatesDedupeAndToleratesBadIndex(t *testing.T) {
	repo := newStubRepo()
	svc := NewService(repo)
	ids := make([]string, 0, types.WorkbenchLinkResolveMax+5)
	for i := 0; i < types.WorkbenchLinkResolveMax+5; i++ {
		ids = append(ids, "item-"+strings.Repeat("a", i+1))
	}
	// 把第一个 ID 重复塞入也不应放大结果
	ids = append(ids, ids[0])
	res, err := svc.ResolveLinks(newTestContext(), types.ResolveWorkbenchLinksRequest{ItemIDs: ids})
	require.NoError(t, err)
	assert.Len(t, res.Items, types.WorkbenchLinkResolveMax)
	for _, item := range res.Items {
		assert.False(t, item.Exists)
	}

	// include_headings_for 上限 10
	repo2 := newStubRepo()
	repo2.headingIndexes = map[string]string{}
	headingsFor := make([]string, 0, types.WorkbenchResolveIncludeHeadingsMax+2)
	for i := 0; i < types.WorkbenchResolveIncludeHeadingsMax+2; i++ {
		id := "h-item-" + strings.Repeat("b", i+1)
		headingsFor = append(headingsFor, id)
		repo2.activeItems = append(repo2.activeItems, &types.WorkbenchItem{ID: id, Title: id, Kind: types.WorkbenchKindCanvas})
		repo2.headingIndexes[id] = `[{"id":"h1","text":"小节"}]`
	}
	repo2.activeItems = append(repo2.activeItems, &types.WorkbenchItem{ID: "broken", Title: "坏索引", Kind: types.WorkbenchKindCanvas})
	repo2.headingIndexes["broken"] = `{not-json`
	svc2 := NewService(repo2)
	res2, err := svc2.ResolveLinks(newTestContext(), types.ResolveWorkbenchLinksRequest{
		ItemIDs:            []string{"broken"},
		Anchors:            []types.WorkbenchAnchorRef{{ItemID: "broken", AnchorID: "h1"}},
		IncludeHeadingsFor: headingsFor,
	})
	require.NoError(t, err)
	withHeadings := 0
	for _, item := range res2.Items {
		if item.Headings != nil {
			withHeadings++
		}
	}
	assert.Equal(t, types.WorkbenchResolveIncludeHeadingsMax, withHeadings)
	require.Len(t, res2.Anchors, 1)
	assert.False(t, res2.Anchors[0].Exists, "损坏的 heading_index 按空索引处理")

	// 空请求
	empty, err := svc.ResolveLinks(newTestContext(), types.ResolveWorkbenchLinksRequest{})
	require.NoError(t, err)
	assert.Empty(t, empty.Items)
	assert.Empty(t, empty.Anchors)
}

func TestResolveLinks_RequiresCaller(t *testing.T) {
	svc := NewService(newStubRepo())
	_, err := svc.ResolveLinks(context.Background(), types.ResolveWorkbenchLinksRequest{ItemIDs: []string{"a"}})
	require.Error(t, err)
}

// 保存链路整体接线：SaveContent 会把 Links/Headings 传给派生同步，且派生失败不影响保存成功。
func TestWorkbenchSaveContent_SyncsLinksAndHeadings(t *testing.T) {
	repo := newStubRepo()
	svc := NewService(repo)
	req := validSaveRequest(1)
	req.TextContent = "正文提到别的条目"
	req.Links = []types.WorkbenchExplicitLink{explicitLink("b1", "t1", types.WorkbenchAnchorItem, "", "上下文")}
	req.Headings = []types.WorkbenchHeadingRef{{ID: "h-1", Text: "总则"}}

	res, err := svc.SaveContent(newTestContext(), "item-1", req)
	require.NoError(t, err)
	assert.Equal(t, 2, res.SnapshotVersion)
	require.Len(t, callsOfKind(repo, types.WorkbenchLinkKindExplicit), 1)
	require.Equal(t, 1, repo.headingUpdateCount)
	assert.JSONEq(t, `[{"id":"h-1","text":"总则"}]`, repo.headingIndex)
}
