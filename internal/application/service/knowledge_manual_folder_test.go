package service

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/types"
)

// 手工知识创建支持把文档放入知识库子文件夹，并沿用上传路径的规范化/校验口径。
func TestCreateKnowledgeFromManualSetsFolderPath(t *testing.T) {
	repo := &createKnowledgeFileRepoStub{}
	svc := &knowledgeService{
		repo:      repo,
		kbService: &createKnowledgeFileKBServiceStub{kb: &types.KnowledgeBase{ID: "kb-1"}},
		fileSvc:   &createKnowledgeFileServiceStub{},
		task:      &createKnowledgeTaskEnqueuerStub{},
	}
	ctx := newCreateKnowledgeFileContext()

	_, err := svc.CreateKnowledgeFromManual(ctx, "kb-1", &types.ManualKnowledgePayload{
		Title:      "评审报告",
		Content:    "# 正文",
		Status:     "draft",
		FolderPath: " /PJ2-3 知识库笔记 2026-12-27/ ",
	}, "sop")
	require.NoError(t, err)
	require.NotNil(t, repo.createdKnowledge)
	require.Equal(t, "PJ2-3 知识库笔记 2026-12-27", repo.createdKnowledge.FolderPath)

	// 缺省为空 → 留在知识库根目录。
	repo.createdKnowledge = nil
	_, err = svc.CreateKnowledgeFromManual(ctx, "kb-1", &types.ManualKnowledgePayload{
		Title: "评审报告", Content: "# 正文", Status: "draft",
	}, "sop")
	require.NoError(t, err)
	require.Empty(t, repo.createdKnowledge.FolderPath)

	// 文件夹路径含控制字符：直接拒绝。
	_, err = svc.CreateKnowledgeFromManual(ctx, "kb-1", &types.ManualKnowledgePayload{
		Title: "评审报告", Content: "# 正文", Status: "draft", FolderPath: "bad\x01",
	}, "sop")
	require.Error(t, err)
	require.Contains(t, err.Error(), "文件夹路径包含非法字符")
}
