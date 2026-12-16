package repository

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/Tencent/WeKnora/internal/types"
)

// newSopKBRefTestDB 建独立 SQLite 内存库并 AutoMigrate 项目 / 事项 / 产物三张表。
func newSopKBRefTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := fmt.Sprintf("file:sopkbreftest_%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })

	require.NoError(t, db.AutoMigrate(
		&types.SopProject{}, &types.SopItem{}, &types.SopArtifact{},
	))
	return db
}

// 删库后只清理指向该库的行：项目解绑、简报水位归零、产物退回未入库；
// 别的库上的绑定必须原样保留。
func TestDetachKBClearsOnlyMatchingRefs(t *testing.T) {
	db := newSopKBRefTestDB(t)
	ctx := context.Background()
	at := time.Now()

	require.NoError(t, db.Create(&types.SopProject{
		ID: "p1", TenantID: 1, Name: "命中", Code: "HIT",
		KBID: "kb-1", KBOwner: "project", BriefKnowledgeID: "k-1", BriefRenderedSeq: 7,
	}).Error)
	require.NoError(t, db.Create(&types.SopProject{
		ID: "p2", TenantID: 1, Name: "无关", Code: "MISS",
		KBID: "kb-2", KBOwner: "linked", BriefKnowledgeID: "k-2", BriefRenderedSeq: 3,
	}).Error)
	require.NoError(t, db.Create(&types.SopItem{
		ID: "it1", TenantID: 1, ProjectID: "p1", No: "HIT-1", Title: "命中", KBID: "kb-1",
	}).Error)
	require.NoError(t, db.Create(&types.SopItem{
		ID: "it2", TenantID: 1, ProjectID: "p2", No: "MISS-1", Title: "无关", KBID: "kb-2",
	}).Error)
	require.NoError(t, db.Create(&types.SopArtifact{
		ID: "a1", TenantID: 1, RunID: "r1", Name: "a.md", Path: "out/a.md",
		KBID: "kb-1", KnowledgeID: "k-1", IngestedAt: &at,
	}).Error)
	require.NoError(t, db.Create(&types.SopArtifact{
		ID: "a2", TenantID: 1, RunID: "r2", Name: "b.md", Path: "out/b.md",
		KBID: "kb-2", KnowledgeID: "k-2", IngestedAt: &at,
	}).Error)

	require.NoError(t, NewSopKBRefRepo(db).DetachKB(ctx, "kb-1"))

	var hit types.SopProject
	require.NoError(t, db.First(&hit, "id = ?", "p1").Error)
	require.Empty(t, hit.KBID)
	require.Empty(t, hit.KBOwner, "解绑后回到未绑定态，kb_owner 不再指向任何来源")
	require.Empty(t, hit.BriefKnowledgeID)
	require.Zero(t, hit.BriefRenderedSeq, "水位归零，重新绑库后会重渲染简报")

	var miss types.SopProject
	require.NoError(t, db.First(&miss, "id = ?", "p2").Error)
	require.Equal(t, "kb-2", miss.KBID, "别的项目的绑定不得被清")

	var item types.SopItem
	require.NoError(t, db.First(&item, "id = ?", "it1").Error)
	require.Empty(t, item.KBID)

	var otherItem types.SopItem
	require.NoError(t, db.First(&otherItem, "id = ?", "it2").Error)
	require.Equal(t, "kb-2", otherItem.KBID)

	var art types.SopArtifact
	require.NoError(t, db.First(&art, "id = ?", "a1").Error)
	require.Empty(t, art.KBID)
	require.Empty(t, art.KnowledgeID)
	require.Nil(t, art.IngestedAt, "文档随库删除，产物必须退回未入库")

	var otherArt types.SopArtifact
	require.NoError(t, db.First(&otherArt, "id = ?", "a2").Error)
	require.Equal(t, "kb-2", otherArt.KBID)
}

// 空 kbID 是非法入参：直接 no-op，不能把全表绑定清空。
func TestDetachKBEmptyIDIsNoop(t *testing.T) {
	db := newSopKBRefTestDB(t)
	require.NoError(t, db.Create(&types.SopProject{
		ID: "p1", TenantID: 1, Name: "P", Code: "P1", KBID: "kb-1",
	}).Error)

	require.NoError(t, NewSopKBRefRepo(db).DetachKB(context.Background(), ""))

	var p types.SopProject
	require.NoError(t, db.First(&p, "id = ?", "p1").Error)
	require.Equal(t, "kb-1", p.KBID)
}
