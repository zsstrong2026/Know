package sop

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
)

// stubKnowledge 捕获入库调用。
type stubKnowledge struct {
	payloads []*types.ManualKnowledgePayload
	kbIDs    []string
	channels []string
	err      error
}

func (s *stubKnowledge) CreateKnowledgeFromManual(
	_ context.Context, kbID string, p *types.ManualKnowledgePayload, channel string,
) (*types.Knowledge, error) {
	if s.err != nil {
		return nil, s.err
	}
	s.payloads = append(s.payloads, p)
	s.kbIDs = append(s.kbIDs, kbID)
	s.channels = append(s.channels, channel)
	return &types.Knowledge{ID: fmt.Sprintf("kn-%d", len(s.payloads))}, nil
}

func TestBuildArchiveMarkdownFrontmatter(t *testing.T) {
	art := &types.SopArtifact{Name: "分析报告", Path: "out/report.md", SHA256: "abc123"}
	md, err := BuildArchiveMarkdown(art, "需求分析", "run-1", []byte("# 正文\n内容"))
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(md, "---\n"), "必须以 frontmatter 开头")
	require.Contains(t, md, `title: "分析报告"`)
	require.Contains(t, md, `source_node: "需求分析"`)
	require.Contains(t, md, "run: run-1")
	require.Contains(t, md, "sha256: abc123")
	require.Contains(t, md, "# 正文")

	// 已有 frontmatter 原样保留（不重复加）
	original := "---\ntitle: 原有\n---\n\n正文"
	md2, err := BuildArchiveMarkdown(art, "n", "r", []byte(original))
	require.NoError(t, err)
	require.Equal(t, original, md2)

	// 纯文本包裹为代码块
	logArt := &types.SopArtifact{Name: "日志", Path: "out/test.log", SHA256: "s"}
	md3, err := BuildArchiveMarkdown(logArt, "测试", "r", []byte("line1\nline2"))
	require.NoError(t, err)
	require.Contains(t, md3, "```log\nline1\nline2\n```")

	// 二进制拒绝
	_, err = BuildArchiveMarkdown(&types.SopArtifact{Path: "out/a.zip"}, "n", "r", []byte{0, 1})
	require.Error(t, err)
	require.Contains(t, err.Error(), "暂不支持")
}

// HTML 交付物转 Markdown 入库：去掉脚本/样式，保留标题与表格正文。
func TestBuildArchiveMarkdownHTML(t *testing.T) {
	art := &types.SopArtifact{Name: "分析报告", Path: "out/report.html", SHA256: "h1"}
	raw := `<html><head><style>.a{color:red}</style><script>var x=1</script></head>
	<body><h1>结论</h1><p>正文 <b>加粗</b></p><table><tr><th>项</th><th>值</th></tr><tr><td>a</td><td>1</td></tr></table></body></html>`
	md, err := BuildArchiveMarkdown(art, "分析", "run-2", []byte(raw))
	require.NoError(t, err)
	require.Contains(t, md, "# 结论")
	require.Contains(t, md, "正文 **加粗**")
	require.Contains(t, md, "| 项 | 值 |")
	require.NotContains(t, md, "var x=1", "脚本不得入库")
	require.NotContains(t, md, "color:red", "样式不得入库")
	require.NotContains(t, md, "该产物类型暂不支持", "HTML 交付物不应再被拒")

	// 空正文的 HTML 仍按「不支持」处理（给出可读文案）
	_, err = BuildArchiveMarkdown(
		&types.SopArtifact{Path: "out/empty.html"}, "n", "r", []byte("<html><body><script>1</script></body></html>"),
	)
	require.ErrorIs(t, err, ErrSopArchiveUnsupported)
}

// newArchiveTestService 建 sqlite 库 + 项目（KBID=kb-p）+ 运行 + 产物文件。
func newArchiveIngestTestService(t *testing.T) (*ArchiveService, *gorm.DB, *stubKnowledge, *types.SopRun, *types.SopArtifact) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(
		&types.SopProject{}, &types.SopItem{}, &types.SopRun{}, &types.SopNodeRun{},
		&types.SopArtifact{},
	))
	require.NoError(t, db.Exec(
		"CREATE UNIQUE INDEX IF NOT EXISTS ux_sop_node_runs_run_node ON sop_node_runs(run_id, node_id)",
	).Error)

	ctx := context.Background()
	proj := &types.SopProject{TenantID: 1, Name: "P", Code: "TP", KBID: "kb-p"}
	require.NoError(t, repository.NewSopProjectRepo(db).Create(ctx, proj))

	ws := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(ws, "out"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(ws, "out", "report.md"), []byte("# 报告"), 0o644))

	run := &types.SopRun{
		TenantID: 1, ProjectID: proj.ID, Status: types.SopRunSucceeded, WorkspaceDir: ws,
		WorkflowSnapshot: types.SopDefinition{Nodes: []types.SopNode{{ID: "n1", Name: "分析"}}},
	}
	require.NoError(t, repository.NewSopRunRepo(db).CreateRun(ctx, run))
	art := &types.SopArtifact{
		TenantID: 1, RunID: run.ID, NodeID: "n1", Name: "分析报告",
		Path: "out/report.md", MediaType: "text/markdown", SHA256: "abc",
	}
	require.NoError(t, repository.NewSopRunRepo(db).CreateArtifact(ctx, art))

	stub := &stubKnowledge{}
	svc := NewArchiveService(ArchiveDeps{
		Runs:      repository.NewSopRunRepo(db),
		Items:     repository.NewSopItemRepo(db),
		Projects:  repository.NewSopProjectRepo(db),
		Knowledge: stub,
	})
	return svc, db, stub, run, art
}

func TestIngestArtifactBackfillsAndIdempotent(t *testing.T) {
	svc, db, stub, run, art := newArchiveIngestTestService(t)
	ctx := context.Background()

	got, err := svc.IngestArtifact(ctx, 1, "u1", run.ID, art.ID, "")
	require.NoError(t, err)
	require.Equal(t, "kn-1", got.KnowledgeID)
	require.Equal(t, "kb-p", got.KBID, "项目绑定兜底")
	require.NotNil(t, got.IngestedAt)
	require.Len(t, stub.payloads, 1)
	require.Equal(t, "sop", stub.channels[0])
	require.Contains(t, stub.payloads[0].Content, "sha256:")
	require.Equal(t, "publish", stub.payloads[0].Status)
	require.Empty(t, stub.payloads[0].FolderPath, "非事项运行落在知识库根目录")

	// 幂等：二次调用不再入库
	_, err = svc.IngestArtifact(ctx, 1, "u1", run.ID, art.ID, "")
	require.NoError(t, err)
	require.Len(t, stub.payloads, 1, "已归档的产物不得重复入库")

	// 库内状态持久（重开弹窗状态保持）
	reloaded, err := repository.NewSopRunRepo(db).GetArtifact(ctx, 1, art.ID)
	require.NoError(t, err)
	require.Equal(t, "kn-1", reloaded.KnowledgeID)
	require.Equal(t, "kb-p", reloaded.KBID)
}

// 事项运行的产物归档进「事项编号 标题 运行日期」子文件夹；非事项运行保持根目录。
func TestIngestArtifactUsesItemRunFolder(t *testing.T) {
	svc, db, stub, run, art := newArchiveIngestTestService(t)
	ctx := context.Background()
	item := &types.SopItem{TenantID: 1, ProjectID: run.ProjectID, No: "TP-1", Title: "知识库笔记"}
	require.NoError(t, repository.NewSopItemRepo(db).Create(ctx, item))
	fixed := time.Date(2026, 12, 27, 9, 0, 0, 0, time.Local)
	require.NoError(t, db.Model(&types.SopRun{}).Where("id = ?", run.ID).Updates(map[string]any{
		"item_id": item.ID, "created_at": fixed,
	}).Error)

	_, err := svc.IngestArtifact(ctx, 1, "u1", run.ID, art.ID, "")
	require.NoError(t, err)
	require.Len(t, stub.payloads, 1)
	require.Equal(t, "TP-1 知识库笔记 2026-12-27", stub.payloads[0].FolderPath)
}

// 显式指定 kb_id 优先于绑定链。
func TestIngestArtifactExplicitKB(t *testing.T) {
	svc, _, stub, run, art := newArchiveIngestTestService(t)
	_, err := svc.IngestArtifact(context.Background(), 1, "u1", run.ID, art.ID, "kb-explicit")
	require.NoError(t, err)
	require.Equal(t, []string{"kb-explicit"}, stub.kbIDs)
}

// 没有绑定知识库：白话错误。
func TestIngestRequiresKBBinding(t *testing.T) {
	svc, db, _, run, art := newArchiveIngestTestService(t)
	ctx := context.Background()
	proj, err := repository.NewSopProjectRepo(db).GetByID(ctx, 1, run.ProjectID)
	require.NoError(t, err)
	proj.KBID = ""
	require.NoError(t, repository.NewSopProjectRepo(db).Update(ctx, proj))

	_, err = svc.IngestArtifact(ctx, 1, "u1", run.ID, art.ID, "")
	require.Error(t, err)
	require.Contains(t, err.Error(), "绑定知识库")
}

// 跨运行取产物：按「不存在」处理（不泄露别的运行有没有这个 id）。
func TestIngestArtifactRejectsForeignRun(t *testing.T) {
	svc, db, _, run, art := newArchiveIngestTestService(t)
	ctx := context.Background()
	other := &types.SopRun{TenantID: 1, ProjectID: run.ProjectID, Status: types.SopRunSucceeded}
	require.NoError(t, repository.NewSopRunRepo(db).CreateRun(ctx, other))
	_, err := svc.IngestArtifact(ctx, 1, "u1", other.ID, art.ID, "")
	require.Error(t, err)
}

// 自动归档钩子：逐个归档，单个失败只记日志（返回不 panic）。
func TestIngestNodeArtifactsContinuesOnFailure(t *testing.T) {
	svc, _, stub, run, art := newArchiveIngestTestService(t)
	ctx := context.Background()
	stub.err = fmt.Errorf("kb down")
	svc.IngestNodeArtifacts(ctx, run, &types.SopNode{ID: "n1", AutoIngest: true}, []*types.SopArtifact{art})
	require.Len(t, stub.payloads, 0, "失败时没有入库调用落地")
}
