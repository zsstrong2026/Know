package repository

import (
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// 反向链接（P4-2「页内提及」）的仓储层用例。
//
// 提及匹配是「正文 LIKE 标题」，最容易被误报击穿的就是单字标题——
// 「日」「周」这类字几乎必然出现在正文里，所以表结构约定单字不参与匹配。
const workbenchLinkDDL = `
CREATE TABLE IF NOT EXISTS workbench_item_links (
    id VARCHAR(36) PRIMARY KEY,
    tenant_id INTEGER NOT NULL,
    owner_id VARCHAR(36) NOT NULL,
    source_item_id VARCHAR(36) NOT NULL,
    target_type VARCHAR(16) NOT NULL,
    target_id VARCHAR(36) NOT NULL,
    source_block_id VARCHAR(64),
    link_kind VARCHAR(16) NOT NULL DEFAULT 'mention',
    anchor_type VARCHAR(16),
    anchor_id VARCHAR(64),
    context_snippet VARCHAR(512),
    created_at DATETIME NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_wil_source
    ON workbench_item_links (tenant_id, source_item_id);
CREATE INDEX IF NOT EXISTS idx_wil_target
    ON workbench_item_links (tenant_id, target_type, target_id);
`

// newTestItemTitled 建一个指定标题的条目（提及匹配要靠标题区分）。
func newTestItemTitled(t *testing.T, db *gorm.DB, tenantID uint64, ownerID, title string) *types.WorkbenchItem {
	t.Helper()
	now := time.Now().UTC()
	item := &types.WorkbenchItem{
		ID:                  uuid.NewString(),
		TenantID:            tenantID,
		OwnerID:             ownerID,
		Kind:                types.WorkbenchKindCanvas,
		Title:               title,
		SnapshotVersion:     types.WorkbenchSnapshotVersionInitial,
		EditorSchemaVersion: types.SupportedEditorSchemaVersion,
		Visibility:          types.WorkbenchVisibilityPrivate,
		CreatedAt:           now,
		UpdatedAt:           now,
	}
	require.NoError(t, (&workbenchRepository{db: db}).CreateItem(t.Context(), tenantID, ownerID, item))
	return item
}

func setupWorkbenchLinkDB(t *testing.T) (*gorm.DB, *workbenchRepository) {
	t.Helper()
	db := setupWorkbenchTestDB(t)
	require.NoError(t, db.Exec(workbenchLinkDDL).Error)
	return db, &workbenchRepository{db: db}
}

func TestWorkbenchLink_MentionScanExcludesSingleCharAndSelf(t *testing.T) {
	db, repo := setupWorkbenchLinkDB(t)
	const tenant uint64 = 7

	plan := newTestItemTitled(t, db, tenant, "owner-a", "项目计划")
	weekly := newTestItemTitled(t, db, tenant, "owner-a", "周报")
	single := newTestItemTitled(t, db, tenant, "owner-a", "日")
	self := newTestItemTitled(t, db, tenant, "owner-a", "项目")

	// 正文里出现「项目计划」和「日」，没提「周报」；自己标题「项目」也命中但不该算
	text := "本周项目计划已更新，今天开始执行。"

	ids, err := repo.ListItemIDsMentioning(t.Context(), tenant, "owner-a", self.ID, text, 50)
	require.NoError(t, err)
	assert.Contains(t, ids, plan.ID, "完整标题命中")
	assert.NotContains(t, ids, weekly.ID, "没出现的标题不该命中")
	assert.NotContains(t, ids, single.ID, "单字标题不参与匹配（误报太多）")
	assert.NotContains(t, ids, self.ID, "自己提自己不算反向链接")
}

// 同名文档（通常来自同一模板自动命名）被标题命中时无法判断指向哪一篇，
// 不能算作提及；不同标题的提及仍然保留。
func TestWorkbenchLink_MentionScanExcludesSameTitle(t *testing.T) {
	db, repo := setupWorkbenchLinkDB(t)
	const tenant uint64 = 7

	source := newTestItemTitled(t, db, tenant, "owner-a", "会议纪要")
	twin := newTestItemTitled(t, db, tenant, "owner-a", "会议纪要")
	other := newTestItemTitled(t, db, tenant, "owner-a", "行动项清单")

	text := "会议纪要：负责人：戴格明（2026-11-16）。行动项清单见附件。"
	ids, err := repo.ListItemIDsMentioning(t.Context(), tenant, "owner-a", source.ID, text, 50)
	require.NoError(t, err)
	assert.NotContains(t, ids, twin.ID, "同名文档不算提及")
	assert.Contains(t, ids, other.ID, "不同标题的提及仍然保留")
}

func TestWorkbenchLink_ReplaceIsCoverAndScoped(t *testing.T) {
	db, repo := setupWorkbenchLinkDB(t)
	const tenant uint64 = 7

	source := newTestItem(t, db, tenant, "owner-a")
	first := newTestItem(t, db, tenant, "owner-a")
	second := newTestItem(t, db, tenant, "owner-a")

	itemTarget := func(id string) []types.WorkbenchLinkTarget {
		return []types.WorkbenchLinkTarget{{TargetType: types.WorkbenchLinkTargetItem, TargetID: id}}
	}

	require.NoError(t, repo.ReplaceItemLinks(t.Context(), tenant, "owner-a", source.ID, itemTarget(first.ID)))
	require.NoError(t, repo.ReplaceItemLinks(t.Context(), tenant, "owner-a", source.ID, itemTarget(second.ID)))

	links, err := repo.ListBacklinks(t.Context(), tenant, "owner-a", second.ID, 0)
	require.NoError(t, err)
	require.Len(t, links, 1)
	assert.Equal(t, source.ID, links[0].ID)

	// 第一次写的 target 不残留
	links, err = repo.ListBacklinks(t.Context(), tenant, "owner-a", first.ID, 0)
	require.NoError(t, err)
	assert.Empty(t, links)
}

func TestWorkbenchLink_DeletedSourceDisappears(t *testing.T) {
	db, repo := setupWorkbenchLinkDB(t)
	const tenant uint64 = 7

	source := newTestItem(t, db, tenant, "owner-a")
	target := newTestItem(t, db, tenant, "owner-a")
	require.NoError(t, repo.ReplaceItemLinks(t.Context(), tenant, "owner-a", source.ID,
		[]types.WorkbenchLinkTarget{{TargetType: types.WorkbenchLinkTargetItem, TargetID: target.ID}}))

	// 引用方被删（软删）后，反向链接里不再出现
	require.NoError(t, repo.TrashItem(t.Context(), tenant, "owner-a", source.ID))

	links, err := repo.ListBacklinks(t.Context(), tenant, "owner-a", target.ID, 0)
	require.NoError(t, err)
	assert.Empty(t, links, "幽灵引用不能出现")
}

func TestWorkbenchLink_OwnerIsolation(t *testing.T) {
	db, repo := setupWorkbenchLinkDB(t)
	const tenant uint64 = 7

	source := newTestItem(t, db, tenant, "owner-a")
	target := newTestItem(t, db, tenant, "owner-a")
	require.NoError(t, repo.ReplaceItemLinks(t.Context(), tenant, "owner-a", source.ID,
		[]types.WorkbenchLinkTarget{{TargetType: types.WorkbenchLinkTargetItem, TargetID: target.ID}}))

	// owner-b 查不到 owner-a 的反向链接
	links, err := repo.ListBacklinks(t.Context(), tenant, "owner-b", target.ID, 0)
	require.NoError(t, err)
	assert.Empty(t, links)

	// owner-b 的提及扫描也扫不到 owner-a 的条目
	ids, err := repo.ListItemIDsMentioning(t.Context(), tenant, "owner-b", source.ID, "项目计划", 50)
	require.NoError(t, err)
	assert.Empty(t, ids)

	// 跨租户同样为空
	links, err = repo.ListBacklinks(t.Context(), 8, "owner-a", target.ID, 0)
	require.NoError(t, err)
	assert.Empty(t, links)
}

func TestWorkbenchLink_ExplicitAndMentionPersistAndOrder(t *testing.T) {
	db, repo := setupWorkbenchLinkDB(t)
	const tenant uint64 = 7

	source := newTestItemTitled(t, db, tenant, "owner-a", "来源文档")
	target := newTestItemTitled(t, db, tenant, "owner-a", "目标文档")

	// 先写显式（标题锚点 + 上下文），再写提及；同一目标两类并存时显式在前
	require.NoError(t, repo.ReplaceLinksByKind(t.Context(), tenant, "owner-a", source.ID,
		types.WorkbenchLinkKindExplicit, []types.WorkbenchLinkTarget{{
			TargetType:     types.WorkbenchLinkTargetItem,
			TargetID:       target.ID,
			SourceBlockID:  "blk-1",
			AnchorType:     types.WorkbenchAnchorHeading,
			AnchorID:       "h-1",
			ContextSnippet: "详见设备规范",
		}}))
	require.NoError(t, repo.ReplaceLinksByKind(t.Context(), tenant, "owner-a", source.ID,
		types.WorkbenchLinkKindMention, []types.WorkbenchLinkTarget{{
			TargetType: types.WorkbenchLinkTargetItem,
			TargetID:   target.ID,
		}}))

	links, err := repo.ListBacklinks(t.Context(), tenant, "owner-a", target.ID, 0)
	require.NoError(t, err)
	require.Len(t, links, 2)
	assert.Equal(t, types.WorkbenchLinkKindExplicit, links[0].LinkKind, "显式链接必须排在提及前")
	assert.Equal(t, "blk-1", links[0].SourceBlockID)
	assert.Equal(t, types.WorkbenchAnchorHeading, links[0].AnchorType)
	assert.Equal(t, "h-1", links[0].AnchorID)
	assert.Equal(t, "详见设备规范", links[0].ContextSnippet)
	assert.Equal(t, types.WorkbenchLinkKindMention, links[1].LinkKind)
	assert.Empty(t, links[1].SourceBlockID)
	assert.Empty(t, links[1].ContextSnippet)
}

func TestWorkbenchLink_ReplaceByKindPreservesOtherKind(t *testing.T) {
	db, repo := setupWorkbenchLinkDB(t)
	const tenant uint64 = 7

	source := newTestItem(t, db, tenant, "owner-a")
	first := newTestItem(t, db, tenant, "owner-a")
	second := newTestItem(t, db, tenant, "owner-a")

	explicit := func(id string) []types.WorkbenchLinkTarget {
		return []types.WorkbenchLinkTarget{{
			TargetType: types.WorkbenchLinkTargetItem, TargetID: id,
			SourceBlockID: "blk-1", AnchorType: types.WorkbenchAnchorItem,
		}}
	}
	mention := func(id string) []types.WorkbenchLinkTarget {
		return []types.WorkbenchLinkTarget{{TargetType: types.WorkbenchLinkTargetItem, TargetID: id}}
	}

	require.NoError(t, repo.ReplaceLinksByKind(t.Context(), tenant, "owner-a", source.ID,
		types.WorkbenchLinkKindExplicit, explicit(first.ID)))
	require.NoError(t, repo.ReplaceLinksByKind(t.Context(), tenant, "owner-a", source.ID,
		types.WorkbenchLinkKindMention, mention(first.ID)))

	// 只重写提及（不传 links 的旧客户端保存）：显式行必须保留
	require.NoError(t, repo.ReplaceLinksByKind(t.Context(), tenant, "owner-a", source.ID,
		types.WorkbenchLinkKindMention, mention(second.ID)))
	links, err := repo.ListBacklinks(t.Context(), tenant, "owner-a", first.ID, 0)
	require.NoError(t, err)
	require.Len(t, links, 1)
	assert.Equal(t, types.WorkbenchLinkKindExplicit, links[0].LinkKind, "重算提及不能清掉显式链接")

	links, err = repo.ListBacklinks(t.Context(), tenant, "owner-a", second.ID, 0)
	require.NoError(t, err)
	require.Len(t, links, 1)
	assert.Equal(t, types.WorkbenchLinkKindMention, links[0].LinkKind)

	// 清空显式只影响显式
	require.NoError(t, repo.ReplaceLinksByKind(t.Context(), tenant, "owner-a", source.ID,
		types.WorkbenchLinkKindExplicit, nil))
	links, err = repo.ListBacklinks(t.Context(), tenant, "owner-a", first.ID, 0)
	require.NoError(t, err)
	assert.Empty(t, links)
	links, err = repo.ListBacklinks(t.Context(), tenant, "owner-a", second.ID, 0)
	require.NoError(t, err)
	require.Len(t, links, 1)

	// 非法 kind 报错
	require.Error(t, repo.ReplaceLinksByKind(t.Context(), tenant, "owner-a", source.ID, "other", nil))
}

func TestWorkbenchLink_ActiveTargetValidation(t *testing.T) {
	db, repo := setupWorkbenchLinkDB(t)
	const tenant uint64 = 7

	active := newTestItemTitled(t, db, tenant, "owner-a", "有效条目")
	trashed := newTestItemTitled(t, db, tenant, "owner-a", "已删条目")
	otherOwner := newTestItemTitled(t, db, tenant, "owner-b", "别人的条目")
	require.NoError(t, repo.TrashItem(t.Context(), tenant, "owner-a", trashed.ID))

	ids, err := repo.ListActiveItemIDs(t.Context(), tenant, "owner-a",
		[]string{active.ID, trashed.ID, otherOwner.ID, "missing-id"})
	require.NoError(t, err)
	assert.Equal(t, []string{active.ID}, ids)

	summaries, err := repo.ListActiveItemSummaries(t.Context(), tenant, "owner-a",
		[]string{active.ID, trashed.ID, otherOwner.ID, "missing-id"})
	require.NoError(t, err)
	require.Len(t, summaries, 1)
	assert.Equal(t, active.ID, summaries[0].ID)
	assert.Equal(t, "有效条目", summaries[0].Title)
	assert.Equal(t, types.WorkbenchKindCanvas, summaries[0].Kind)

	empty, err := repo.ListActiveItemIDs(t.Context(), tenant, "owner-a", nil)
	require.NoError(t, err)
	assert.Empty(t, empty)
}

func TestWorkbenchLink_HeadingIndexRoundTrip(t *testing.T) {
	db, repo := setupWorkbenchLinkDB(t)
	const tenant uint64 = 7

	item := newTestItem(t, db, tenant, "owner-a")
	other := newTestItem(t, db, tenant, "owner-a")

	require.NoError(t, repo.UpdateItemHeadingIndex(t.Context(), tenant, "owner-a", item.ID,
		`[{"id":"h-1","text":"总则"}]`))
	require.NoError(t, repo.UpdateItemHeadingIndex(t.Context(), tenant, "owner-a", other.ID, ""))

	got, err := repo.ListItemHeadingIndexes(t.Context(), tenant, "owner-a", []string{item.ID, other.ID})
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, `[{"id":"h-1","text":"总则"}]`, got[item.ID])

	// 跨 owner / 跨租户读不到
	got, err = repo.ListItemHeadingIndexes(t.Context(), tenant, "owner-b", []string{item.ID})
	require.NoError(t, err)
	assert.Empty(t, got)
	got, err = repo.ListItemHeadingIndexes(t.Context(), 8, "owner-a", []string{item.ID})
	require.NoError(t, err)
	assert.Empty(t, got)

	// 空输入不报错
	got, err = repo.ListItemHeadingIndexes(t.Context(), tenant, "owner-a", nil)
	require.NoError(t, err)
	assert.Empty(t, got)
}
