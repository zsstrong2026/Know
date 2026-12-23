//go:build !anydoc || !cgo

package compile

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

// TestParseCompileFilesDocumentsUnavailable 未链接 anydoc 时 DOCX / PDF 逐文件降级报错，
// 且不影响同批次其他文本文件解析。
func TestParseCompileFilesDocumentsUnavailable(t *testing.T) {
	svc := &Service{}
	ctx := p2cCtx()
	docx, err := os.ReadFile(filepath.Join("testdata", "compile_manual.docx"))
	require.NoError(t, err)
	pdf, err := os.ReadFile(filepath.Join("testdata", "compile_material.pdf"))
	require.NoError(t, err)

	resp, err := svc.ParseCompileFiles(ctx, []*types.CompileUploadFile{
		{Name: "compile_manual.docx", Content: docx},
		{Name: "compile_material.pdf", Content: pdf},
		{Name: "notes.md", Content: []byte("# 补充说明")},
	})
	require.NoError(t, err)
	require.Len(t, resp.Files, 3)
	require.NotEmpty(t, resp.Files[0].Error)
	require.NotEmpty(t, resp.Files[1].Error)
	require.Empty(t, resp.Files[2].Error)
	require.Contains(t, resp.Files[2].Text, "补充说明")
}
